// Command emoding-tiny 是精简版解析端:不开 VPN、不抓网卡,只提供 Web 界面和 SOCKS5 入口。
//
// 用途:放进 iSH 这类用户态 Linux 里跑,让 iPhone 上的 Quantumult X 把游戏流量
// 转到 127.0.0.1:1080 解析,不需要开发者账号和签名。
package main

import (
	"encoding/binary"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/whoisnian/rocom-capture/internal/capture"
	"github.com/whoisnian/rocom-capture/internal/gamedata"
	"github.com/whoisnian/rocom-capture/internal/gcp"
	"github.com/whoisnian/rocom-capture/internal/pipeline"
	"github.com/whoisnian/rocom-capture/internal/server"
	"github.com/whoisnian/rocom-capture/internal/store"
)

const (
	socksHandshakeTimeout = 15 * time.Second
	socksDialTimeout      = 10 * time.Second
)

func main() {
	httpAddr := flag.String("http", "127.0.0.1:4939", "Web 界面监听地址")
	socksAddr := flag.String("socks", "127.0.0.1:1080", "SOCKS5 入口监听地址")
	dbPath := flag.String("db", "emoding.db", "SQLite 数据库路径")
	port := flag.Int("port", 8195, "要解析的游戏端口")
	flag.Parse()

	gd, err := gamedata.Load()
	if err != nil {
		log.Fatalf("加载名称库失败: %v", err)
	}
	st, err := store.New(*dbPath, gd)
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	srv := server.New(st, server.NewHub(), gd)
	eng := capture.NewEngine(*port)
	eng.Keys = st // 会话密钥持久化:重启后继续解密仍存活的连接
	pl := pipeline.New(st, gd, srv)
	go pl.Run(eng)

	ln, err := listenRaw(*httpAddr)
	if err != nil {
		log.Fatalf("监听 Web 界面 %s 失败: %v", *httpAddr, err)
	}
	go func() {
		if err := http.Serve(ln, srv.Handler()); err != nil {
			log.Printf("HTTP 服务异常: %v", err)
		}
	}()
	log.Printf("Web 界面: http://%s", *httpAddr)

	sln, err := listenRaw(*socksAddr)
	if err != nil {
		log.Fatalf("监听 SOCKS5 %s 失败: %v", *socksAddr, err)
	}
	log.Printf("SOCKS5 入口: %s(只解析 %d 端口)", *socksAddr, *port)
	for {
		c, err := sln.Accept()
		if err != nil {
			log.Fatalf("SOCKS5 监听结束: %v", err)
		}
		go serveSocks5(c, eng, *port)
	}
}

// rawListener 用老式 accept(2) 接收连接,不用 accept4(2)。
//
// iSH 这类精简的 Linux 模拟环境没有实现 accept4,而 Go 的 net 包默认走 accept4,
// 结果就是端口能监听但一有连接就退出。这里自己拿 fd 调 accept,再用 net.FileConn 包装。
type rawListener struct {
	fd     int
	addr   net.Addr
	once   sync.Once
	closed chan struct{}
}

func (l *rawListener) Accept() (net.Conn, error) {
	for {
		select {
		case <-l.closed:
			return nil, net.ErrClosed
		default:
		}
		nfd, err := acceptConn(l.fd)
		if err != nil {
			if errors.Is(err, syscall.EINTR) {
				continue
			}
			return nil, err
		}
		f := os.NewFile(uintptr(nfd), "conn")
		c, err := net.FileConn(f)
		f.Close()
		if err != nil {
			continue
		}
		return c, nil
	}
}

func (l *rawListener) Close() error {
	l.once.Do(func() {
		close(l.closed)
		_ = syscall.Close(l.fd)
	})
	return nil
}

func (l *rawListener) Addr() net.Addr { return l.addr }

// listenRaw 创建只走 accept 的监听器,仅支持 IPv4 字面量地址(如 127.0.0.1:1081)。
func listenRaw(addr string) (net.Listener, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ip4 := net.ParseIP(host).To4()
	if ip4 == nil {
		return nil, errors.New("只支持 IPv4 地址: " + addr)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, err
	}

	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	if err != nil {
		return nil, err
	}
	sa := &syscall.SockaddrInet4{Port: port}
	copy(sa.Addr[:], ip4)
	if err := syscall.Bind(fd, sa); err != nil {
		_ = syscall.Close(fd)
		return nil, err
	}
	if err := syscall.Listen(fd, 128); err != nil {
		_ = syscall.Close(fd)
		return nil, err
	}
	return &rawListener{
		fd:     fd,
		addr:   &net.TCPAddr{IP: ip4, Port: port},
		closed: make(chan struct{}),
	}, nil
}

// serveSocks5 完成握手后把连接代理到真实服务器;目标端口等于游戏端口时把双向字节喂给解析引擎。
func serveSocks5(c net.Conn, eng *capture.Engine, gamePort int) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(socksHandshakeTimeout))
	host, port, err := socks5Handshake(c)
	if err != nil {
		return
	}
	_ = c.SetDeadline(time.Time{})

	dst := net.JoinHostPort(host, strconv.Itoa(port))
	log.Printf("SOCKS5 请求: %s -> %s", c.RemoteAddr().String(), dst)
	up, err := net.DialTimeout("tcp", dst, socksDialTimeout)
	if err != nil {
		log.Printf("SOCKS5 出口失败: %s (%v)", dst, err)
		_, _ = c.Write(socks5Reply(0x05)) // 连接被拒绝
		return
	}
	defer up.Close()
	if _, err := c.Write(socks5Reply(0x00)); err != nil {
		return
	}

	var tee *capture.Engine
	if port == gamePort {
		tee = eng
	}
	// connID 与 VPN 模式保持一致:"server:port|client:port"。
	relayTCP(c, up, tee, dst+"|"+c.RemoteAddr().String())
}

// relayTCP 双向搬运字节,tee 非空时按方向喂给解析引擎。
func relayTCP(dev, up net.Conn, tee *capture.Engine, connID string) {
	var done = make(chan struct{}, 2)
	pipe := func(dst io.Writer, src io.Reader, dir gcp.Direction) {
		defer func() { done <- struct{}{} }()
		buf := make([]byte, 32*1024)
		for {
			n, err := src.Read(buf)
			if n > 0 {
				if tee != nil {
					tee.Consume(connID, dir, buf[:n], time.Now())
				}
				if _, werr := dst.Write(buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}
	go pipe(up, dev, gcp.C2S)
	go pipe(dev, up, gcp.S2C)
	<-done
	<-done
	_ = dev.Close()
	_ = up.Close()
	if tee != nil {
		tee.CloseConn(connID)
	}
}

// socks5Handshake 处理无认证的 CONNECT 请求,返回目标 host 和 port。
func socks5Handshake(c net.Conn) (string, int, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(c, hdr[:]); err != nil {
		return "", 0, err
	}
	if hdr[0] != 5 {
		return "", 0, errors.New("不支持的 SOCKS 版本")
	}
	if hdr[1] == 0 {
		return "", 0, errors.New("客户端未提供认证方式")
	}
	methods := make([]byte, int(hdr[1]))
	if _, err := io.ReadFull(c, methods); err != nil {
		return "", 0, err
	}
	noAuth := false
	for _, m := range methods {
		if m == 0 {
			noAuth = true
			break
		}
	}
	if !noAuth {
		_, _ = c.Write([]byte{5, 0xff})
		return "", 0, errors.New("只支持无认证")
	}
	if _, err := c.Write([]byte{5, 0}); err != nil {
		return "", 0, err
	}

	var req [4]byte
	if _, err := io.ReadFull(c, req[:]); err != nil {
		return "", 0, err
	}
	if req[0] != 5 {
		return "", 0, errors.New("请求版本错误")
	}
	if req[1] != 1 { // 只做 CONNECT
		_, _ = c.Write(socks5Reply(0x07))
		return "", 0, errors.New("只支持 CONNECT")
	}
	host, err := socks5Addr(c, req[3])
	if err != nil {
		return "", 0, err
	}
	var pb [2]byte
	if _, err := io.ReadFull(c, pb[:]); err != nil {
		return "", 0, err
	}
	return host, int(binary.BigEndian.Uint16(pb[:])), nil
}

// socks5Addr 按 ATYP 读取目标地址。
func socks5Addr(c net.Conn, atyp byte) (string, error) {
	switch atyp {
	case 0x01:
		var b [4]byte
		if _, err := io.ReadFull(c, b[:]); err != nil {
			return "", err
		}
		return net.IP(b[:]).String(), nil
	case 0x04:
		var b [16]byte
		if _, err := io.ReadFull(c, b[:]); err != nil {
			return "", err
		}
		return net.IP(b[:]).String(), nil
	case 0x03:
		var l [1]byte
		if _, err := io.ReadFull(c, l[:]); err != nil {
			return "", err
		}
		b := make([]byte, int(l[0]))
		if _, err := io.ReadFull(c, b); err != nil {
			return "", err
		}
		return string(b), nil
	}
	return "", errors.New("不支持的地址类型")
}

// socks5Reply 构造 CONNECT 应答,code 为 0 表示成功。
func socks5Reply(code byte) []byte {
	return []byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0}
}
