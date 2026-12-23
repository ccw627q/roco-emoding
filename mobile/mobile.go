//go:build android

// Package mobile 是 Android 端入口:Web 服务、抓包解析与 VPN 转发打进一个 AAR。
//
// 数据面走 VpnService:Android 把整机流量送进 TUN,VPN 里用 gVisor netstack 复位成
// TCP/UDP 连接,再由本包代理到真实服务器;其中目标端口为 8195 的连接会把双向字节
// 额外喂给 capture.Engine 解密。Web UI 仍是 internal/server 内嵌的那套页面。
//
// 核心(Start)与 VPN(StartVPN/StopVPN)分开:页面上可以随时关掉抓包,Web 界面照常可用。
package mobile

import (
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/fdbased"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
	"gvisor.dev/gvisor/pkg/waiter"

	"golang.org/x/sys/unix"

	"github.com/whoisnian/rocom-capture/internal/build"
	"github.com/whoisnian/rocom-capture/internal/capture"
	"github.com/whoisnian/rocom-capture/internal/gamedata"
	"github.com/whoisnian/rocom-capture/internal/gcp"
	"github.com/whoisnian/rocom-capture/internal/pipeline"
	"github.com/whoisnian/rocom-capture/internal/server"
	"github.com/whoisnian/rocom-capture/internal/store"
)

const (
	gamePort       = 8195
	udpIdleTimeout = 60 * time.Second
)

var (
	tcpBufPool = sync.Pool{New: func() any { b := make([]byte, 32*1024); return &b }}
	udpBufPool = sync.Pool{New: func() any { b := make([]byte, 64*1024); return &b }}
)

var (
	mu      sync.Mutex
	running bool

	httpServer *http.Server
	listener   net.Listener
	engine     *capture.Engine
	db         *store.Store

	vpnMu  sync.Mutex
	vpnOn  bool
	vpnStk *stack.Stack
	vpnLnk stack.LinkEndpoint
	vpnFD  = -1
)

// allowLAN 控制 Web 界面是否放行局域网访问(B 设备热点里的 iPhone 打开页面看数据)。
// 监听固定在 0.0.0.0,这里按来源地址做闸门:切换开关不用重建监听,已打开的页面也不会断。
var allowLAN atomic.Bool

// SetAllowLAN 开关局域网访问。默认关闭,只允许本机(WebView)访问。
func SetAllowLAN(on bool) { allowLAN.Store(on) }

// guardLAN 在关闭局域网访问时只放行回环来源。
func guardLAN(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowLAN.Load() {
			host, _, err := net.SplitHostPort(r.RemoteAddr)
			ip := net.ParseIP(host)
			if err != nil || ip == nil || !ip.IsLoopback() {
				http.Error(w, "局域网访问未开启", http.StatusForbidden)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}

// Start 只启动 Web 服务、数据库与解析引擎(核心常驻)。
//
// 抓包转发由 StartVPN 单独开关:关掉 VPN 时 Web 界面与已抓数据仍然可用。
// httpAddr 形如 "127.0.0.1:4939";dbPath 与 logPath 放在应用私有目录。
func Start(httpAddr, dbPath, logPath string) error {
	mu.Lock()
	defer mu.Unlock()
	if running {
		return errors.New("已在运行")
	}
	if logPath != "" {
		if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			log.SetOutput(io.MultiWriter(os.Stderr, f))
		}
	}
	log.Printf("恶魔叮 Android 启动: 版本 %s", build.Version)

	gd, err := gamedata.Load()
	if err != nil {
		return err
	}
	st, err := store.New(dbPath, gd)
	if err != nil {
		return err
	}
	srv := server.New(st, server.NewHub(), gd)

	ln, err := net.Listen("tcp", httpAddr)
	if err != nil {
		st.Close()
		return err
	}
	hs := &http.Server{Handler: guardLAN(srv.Handler())}
	go func() {
		if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("HTTP 服务异常: %v", err)
		}
	}()

	eng := capture.NewEngine(gamePort)
	srv.SetStatusFn(func() bool { return eng.ActiveConns() > 0 }) // 页面上的连接指示灯
	eng.Keys = st
	pl := pipeline.New(st, gd, srv)
	go pl.Run(eng)

	httpServer, listener, engine, db = hs, ln, eng, st
	running = true
	log.Printf("Web 界面: http://%s", httpAddr)
	return nil
}

// StartVPN 把 VpnService.establish() 得到的 TUN fd 交给 netstack,开始全量转发。
//
// tunFD 由 Java 侧的 ParcelFileDescriptor 持有,这里只 dup 一份自己用;mtu 通常 1500。
// 可重复调用,已在转发时直接返回。
func StartVPN(tunFD int, mtu int) error {
	vpnMu.Lock()
	defer vpnMu.Unlock()
	if vpnOn {
		return nil
	}
	if mtu <= 0 {
		mtu = 1500
	}
	mu.Lock()
	eng, up := engine, running
	mu.Unlock()
	if !up || eng == nil {
		return errors.New("核心未启动")
	}

	stk, link, nfd, err := startVPN(uint32(mtu), tunFD, eng)
	if err != nil {
		return err
	}
	vpnStk, vpnLnk, vpnFD, vpnOn = stk, link, nfd, true
	log.Printf("VPN 转发已开启: tun=%d fd=%d mtu=%d", tunFD, nfd, mtu)
	return nil
}

// StopVPN 关闭 TUN 与 netstack,保留 Web 与数据库。可重复调用。
func StopVPN() {
	vpnMu.Lock()
	defer vpnMu.Unlock()
	closeVPNLocked()
}

func closeVPNLocked() {
	if !vpnOn {
		return
	}
	vpnOn = false
	if vpnLnk != nil {
		vpnLnk.Close()
	}
	if vpnStk != nil {
		vpnStk.Close()
	}
	closeTunFD(vpnFD)
	vpnStk, vpnLnk, vpnFD = nil, nil, -1
	log.Printf("VPN 转发已关闭")
}

// IsVPNOn 报告 VPN 转发是否在运行。
func IsVPNOn() bool {
	vpnMu.Lock()
	defer vpnMu.Unlock()
	return vpnOn
}

// Stop 停止转发、Web 服务与数据库。可重复调用。
func Stop() {
	StopVPN()
	StopSocks5()
	mu.Lock()
	defer mu.Unlock()
	if !running {
		return
	}
	running = false
	if engine != nil {
		engine.Stop()
	}
	if httpServer != nil {
		_ = httpServer.Close()
	}
	if listener != nil {
		_ = listener.Close()
	}
	if db != nil {
		db.Close()
	}
	log.Printf("恶魔叮 Android 已停止")
}

// Running 报告核心是否在运行。
func Running() bool {
	mu.Lock()
	defer mu.Unlock()
	return running
}

// Version 返回发布版本号。
func Version() string { return build.Version }

// startVPN 建立 netstack,把 TUN fd 收到的连接代理到真实网络。
// fd 是 Java 侧 ParcelFileDescriptor 持有的描述符,这里先 dup 一份自己用:
// 关闭 netstack 时只关副本,原 PFD 仍在 Java 手里。
// 返回的 int 是本函数持有的副本,调用方停止后要用 closeTunFD 显式关闭。
func startVPN(mtu uint32, fd int, eng *capture.Engine) (*stack.Stack, stack.LinkEndpoint, int, error) {
	nfd, err := syscall.Dup(fd)
	if err != nil {
		return nil, nil, -1, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = syscall.Close(nfd)
		}
	}()

	link, err := fdbased.New(&fdbased.Options{
		FDs:            []int{nfd},
		MTU:            mtu,
		EthernetHeader: false, // TUN 是三层设备,没有以太网头
	})
	if err != nil {
		return nil, nil, -1, err
	}

	stk := stack.New(stack.Options{
		NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol, ipv6.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol},
	})
	nic := stk.NextNICID()
	if e := stk.CreateNIC(nic, link); e != nil {
		return nil, nil, -1, errors.New(e.String())
	}
	// 不占具体地址:所有目的地址都由 VPN 路由进来,靠混杂+欺骗模式接管。
	_ = stk.SetPromiscuousMode(nic, true)
	_ = stk.SetSpoofing(nic, true)
	stk.SetRouteTable([]tcpip.Route{
		{Destination: header.IPv4EmptySubnet, NIC: nic},
		{Destination: header.IPv6EmptySubnet, NIC: nic},
	})

	// TCP:先完成三次握手,再把连接代理到真实服务器;8195 的双向字节同时喂给解析引擎。
	tf := tcp.NewForwarder(stk, 0, 4096, func(r *tcp.ForwarderRequest) {
		id := r.ID()
		var wq waiter.Queue
		ep, e := r.CreateEndpoint(&wq)
		if e != nil {
			r.Complete(true) // RST,避免半开连接堆积
			return
		}
		r.Complete(false)

		// id.LocalAddress 是数据包的目的地址(真实服务器),Remote 是设备侧。
		dst := hostPort(id.LocalAddress, id.LocalPort)
		connID := dst + "|" + hostPort(id.RemoteAddress, id.RemotePort)
		var tee *capture.Engine
		if int(id.LocalPort) == gamePort {
			tee = eng
		}
		go func() {
			dev := gonet.NewTCPConn(&wq, ep)
			up, err := net.DialTimeout("tcp", dst, 10*time.Second)
			if err != nil {
				dev.Close()
				return
			}
			relayTCP(dev, up, tee, connID)
		}()
	})
	stk.SetTransportProtocolHandler(tcp.ProtocolNumber, tf.HandlePacket)

	// UDP:DNS 等短报文直接双向拷贝,不做解析。
	uf := udp.NewForwarder(stk, func(r *udp.ForwarderRequest) bool {
		id := r.ID()
		var wq waiter.Queue
		ep, e := r.CreateEndpoint(&wq)
		if e != nil {
			return false
		}
		go relayUDP(gonet.NewUDPConn(&wq, ep), hostPort(id.LocalAddress, id.LocalPort))
		return true
	})
	stk.SetTransportProtocolHandler(udp.ProtocolNumber, uf.HandlePacket)
	ok = true // 由 closeTunFD 关闭 nfd
	return stk, link, nfd, nil
}

// closeTunFD 关闭 netstack 持有的 TUN 副本。
// gVisor 的 link.Close 不保证关掉 fd,而系统要等所有 tun fd 都关掉才拆 VPN,
// 所以这里先探测描述符是否还有效,有效才关,避免误关已被复用的 fd。
func closeTunFD(fd int) {
	if fd < 0 {
		return
	}
	if _, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); err == nil {
		_ = syscall.Close(fd)
		log.Printf("已关闭 TUN fd=%d", fd)
	}
}

type closeWriter interface {
	CloseWrite() error
}

// relayTCP 在设备侧 conn 与真实服务器 up 之间双向搬运,tee 非空时按方向喂给解析引擎。
func relayTCP(dev, up net.Conn, tee *capture.Engine, connID string) {
	var wg sync.WaitGroup
	wg.Add(2)
	pipe := func(dst, src net.Conn, dir gcp.Direction) {
		defer wg.Done()
		bp := tcpBufPool.Get().(*[]byte)
		defer tcpBufPool.Put(bp)
		buf := *bp
		for {
			n, err := src.Read(buf)
			if n > 0 {
				if tee != nil {
					tee.Consume(connID, dir, buf[:n], time.Now())
				}
				if _, werr := dst.Write(buf[:n]); werr != nil {
					_ = dst.Close()
					_ = src.Close()
					return
				}
			}
			if err != nil {
				if err == io.EOF {
					if cw, ok := dst.(closeWriter); ok {
						_ = cw.CloseWrite()
						return
					}
				}
				_ = dst.Close()
				return
			}
		}
	}
	go pipe(up, dev, gcp.C2S)
	go pipe(dev, up, gcp.S2C)
	wg.Wait()
	_ = dev.Close()
	_ = up.Close()
	if tee != nil {
		tee.CloseConn(connID)
	}
}

// relayUDP 把 UDP 报文双向转发到真实服务器,带空闲超时避免 goroutine 和 socket 长期堆积。
func relayUDP(dev net.Conn, dst string) {
	defer dev.Close()
	addr, err := net.ResolveUDPAddr("udp", dst)
	if err != nil {
		return
	}
	up, err := net.DialUDP("udp", nil, addr)
	if err != nil {
		return
	}
	defer up.Close()

	refresh := func() {
		dl := time.Now().Add(udpIdleTimeout)
		_ = dev.SetDeadline(dl)
		_ = up.SetDeadline(dl)
	}
	refresh()

	var wg sync.WaitGroup
	wg.Add(2)
	pump := func(dstConn, srcConn net.Conn) {
		defer wg.Done()
		bp := udpBufPool.Get().(*[]byte)
		defer udpBufPool.Put(bp)
		buf := *bp
		for {
			n, rerr := srcConn.Read(buf)
			if n > 0 {
				refresh()
				if _, werr := dstConn.Write(buf[:n]); werr != nil {
					break
				}
			}
			if rerr != nil {
				break
			}
		}
		// 任一方向超时或报错,立刻唤醒另一方向退出,避免 goroutine 泄漏。
		_ = dev.Close()
		_ = up.Close()
	}
	go pump(up, dev)
	go pump(dev, up)
	wg.Wait()
}

// hostPort 把 netstack 的地址+端口拼成 "ip:port"(IPv6 会自动加方括号)。
func hostPort(a tcpip.Address, p uint16) string {
	return net.JoinHostPort(a.String(), strconv.Itoa(int(p)))
}
