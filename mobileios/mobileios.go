// Package mobileios 是 iOS 端入口(gomobile 绑定):内嵌 Web 界面 + SOCKS5 解析入口。
//
// 单机方案里没有 VpnService / NetworkExtension:VPN 由 Surge 之类已经装好的工具提供,
// 它把游戏流量(8195)转到本进程的 SOCKS5 监听;本进程再连真实服务器并解析双向字节,
// Web 界面用 WKWebView 打开 127.0.0.1:4939 查看。
//
// 关键点:本进程的出站连接也会被 Surge 的 TUN 抓到,所以出站必须绑定固定源端口段
// (见 dialOut),再用 Surge 的 SRC-PORT 规则直连,否则会「自己喂自己」无限循环。
package mobileios

import (
	"encoding/binary"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/whoisnian/rocom-capture/internal/build"
	"github.com/whoisnian/rocom-capture/internal/capture"
	"github.com/whoisnian/rocom-capture/internal/gamedata"
	"github.com/whoisnian/rocom-capture/internal/gcp"
	"github.com/whoisnian/rocom-capture/internal/pipeline"
	"github.com/whoisnian/rocom-capture/internal/server"
	"github.com/whoisnian/rocom-capture/internal/store"
)

const (
	gamePort = 8195

	// 出站源端口段。要与 Surge 配置里的 SRC-PORT 规则保持一致:
	// SRC-PORT,2000-2010,DIRECT
	srcPortMin = 2000
	srcPortMax = 2010

	socksHandshakeTimeout = 15 * time.Second
	socksDialTimeout      = 10 * time.Second
)

var (
	mu         sync.Mutex
	running    bool
	httpServer *http.Server
	listener   net.Listener
	socksLn    net.Listener
	engine     *capture.Engine
	db         *store.Store

	// allowLAN 控制 Web 界面是否放行局域网访问(默认只允许本机 WebView)。
	allowLAN atomic.Bool

	// 最近若干行日志的内存副本,Safari 打开 /api/log 就能看,
	// 不用把手机连电脑捞 Documents 里的文件。
	logMu   sync.Mutex
	logRing []byte
)

// logKeep 是保留的日志字节数。
const logKeep = 64 * 1024

// ringWriter 把日志同时留一份在内存里。
type ringWriter struct{}

func (ringWriter) Write(p []byte) (int, error) {
	logMu.Lock()
	logRing = append(logRing, p...)
	if len(logRing) > logKeep {
		logRing = logRing[len(logRing)-logKeep:]
	}
	logMu.Unlock()
	return len(p), nil
}

// handleLog 输出最近的日志(纯文本),用于排查「游戏连不上」这类问题。
func handleLog(w http.ResponseWriter, _ *http.Request) {
	logMu.Lock()
	buf := append([]byte(nil), logRing...)
	logMu.Unlock()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf)
}

// SetAllowLAN 开关局域网访问。默认关闭,只允许回环来源访问页面。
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

// Start 启动 Web 服务、SQLite 与解析引擎,并监听 SOCKS5 入口。
//
// httpAddr 形如 "127.0.0.1:4939",socksAddr 形如 "127.0.0.1:1080";
// dbPath / logPath 放在 App 沙盒目录里(由 Swift 侧传入)。
// 可重复调用:已在运行时直接返回错误。
func Start(httpAddr, socksAddr, dbPath, logPath string) error {
	mu.Lock()
	defer mu.Unlock()
	if running {
		return errors.New("已在运行")
	}
	out := []io.Writer{os.Stderr, ringWriter{}}
	if logPath != "" {
		if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			out = append(out, f)
		}
	}
	log.SetOutput(io.MultiWriter(out...))
	log.Printf("恶魔叮 iOS 启动: 版本 %s", build.Version)

	gd, err := gamedata.Load()
	if err != nil {
		return err
	}
	log.Printf("EMD2: gamedata ok")
	st, err := store.New(dbPath, gd)
	if err != nil {
		return err
	}
	log.Printf("EMD2: store ok")
	srv := server.New(st, server.NewHub(), gd)
	eng := capture.NewEngine(gamePort)
	srv.SetStatusFn(func() bool { return eng.ActiveConns() > 0 }) // 页面上的连接指示灯
	eng.Keys = st
	pl := pipeline.New(st, gd, srv)
	go pl.Run(eng)

	ln, err := net.Listen("tcp", httpAddr)
	if err != nil {
		st.Close()
		return err
	}
	log.Printf("EMD2: http listen ok")
	// /api/log 挂在最外层,局域网闸门对其它页面照常生效。
	root := http.NewServeMux()
	root.HandleFunc("GET /api/log", handleLog)
	root.Handle("/", srv.Handler())
	hs := &http.Server{Handler: guardLAN(root)}
	go func() {
		if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("HTTP 服务异常: %v", err)
		}
	}()

	sln, err := net.Listen("tcp", socksAddr)
	if err != nil {
		_ = hs.Close()
		_ = ln.Close()
		st.Close()
		return err
	}
	log.Printf("EMD2: socks listen ok")
	go acceptSocks(sln, eng)

	httpServer, listener, socksLn, engine, db = hs, ln, sln, eng, st
	running = true
	log.Printf("Web 界面: http://%s", httpAddr)
	log.Printf("SOCKS5 入口: %s(只解析 %d 端口, 出站源端口 %d-%d)", socksAddr, gamePort, srcPortMin, srcPortMax)
	return nil
}

// Stop 停止 SOCKS5、Web 服务、解析引擎与数据库。可重复调用。
func Stop() {
	mu.Lock()
	defer mu.Unlock()
	if !running {
		return
	}
	running = false
	if socksLn != nil {
		_ = socksLn.Close()
	}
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
	httpServer, listener, socksLn, engine, db = nil, nil, nil, nil, nil
	log.Printf("恶魔叮 iOS 已停止")
}

// Running 报告核心是否在运行。
func Running() bool {
	mu.Lock()
	defer mu.Unlock()
	return running
}

// Version 返回发布版本号。
func Version() string { return build.Version }

// acceptSocks 循环接收 SOCKS5 连接。
func acceptSocks(ln net.Listener, eng *capture.Engine) {
	for {
		c, err := ln.Accept()
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				log.Printf("SOCKS5 监听结束: %v", err)
			}
			return
		}
		go serveSocks5(c, eng, gamePort)
	}
}

// serveSocks5 完成握手后把连接代理到真实服务器;目标端口等于游戏端口时把双向字节喂给解析引擎。
func serveSocks5(c net.Conn, eng *capture.Engine, port int) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(socksHandshakeTimeout))
	host, dstPort, err := socks5Handshake(c)
	if err != nil {
		return
	}
	_ = c.SetDeadline(time.Time{})

	dst := net.JoinHostPort(host, strconv.Itoa(dstPort))
	log.Printf("SOCKS5 请求: %s -> %s", c.RemoteAddr().String(), dst)
	up, err := dialOut(dst)
	if err != nil {
		log.Printf("SOCKS5 出口失败: %s (%v)", dst, err)
		_, _ = c.Write(socks5Reply(0x05)) // 连接被拒绝
		return
	}
	log.Printf("出口建立: %s (本地 %s)", dst, up.LocalAddr().String())
	defer up.Close()
	if _, err := c.Write(socks5Reply(0x00)); err != nil {
		return
	}

	var tee *capture.Engine
	if dstPort == port {
		tee = eng
	}
	// connID 与其它模式保持一致:"server:port|client:port"。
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
