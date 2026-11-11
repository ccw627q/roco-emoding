//go:build android

package mobile

import (
	"encoding/binary"
	"errors"
	"io"
	"log"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/whoisnian/rocom-capture/internal/capture"
)

// SOCKS5 入口:B 设备(iPhone 上的 Quantumult X 等)把游戏流量转到本机,
// 8195 的连接复用 capture.Engine 的流式解析,和本机抓包完全同一条链路。
//
// 只用于同一局域网(手机热点),监听地址由调用方决定;不做认证。
var (
	socksMu   sync.Mutex
	socksLn   net.Listener
	socksShow string
)

const (
	socksHandshakeTimeout = 15 * time.Second
	socksDialTimeout      = 10 * time.Second
)

// StartSocks5 在 addr(如 "0.0.0.0:1080")上启动 SOCKS5 入口,返回给 B 端填写的地址。
// 可重复调用,已启动时直接返回原地址。
func StartSocks5(addr string) (string, error) {
	socksMu.Lock()
	defer socksMu.Unlock()
	if socksLn != nil {
		return socksShow, nil
	}
	if !Running() {
		return "", errors.New("核心未启动")
	}
	mu.Lock()
	eng := engine
	mu.Unlock()

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return "", err
	}
	socksLn = ln
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		// 监听在 0.0.0.0 上时,给 B 端填写的是本机局域网地址(热点的网关 IP)。
		if ip := lanIPv4(); ip != "" {
			socksShow = net.JoinHostPort(ip, strconv.Itoa(tcpAddr.Port))
		} else {
			socksShow = ln.Addr().String()
		}
	} else {
		socksShow = ln.Addr().String()
	}

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serveSocks5(c, eng)
		}
	}()
	log.Printf("SOCKS5 入口已开启: %s", socksShow)
	return socksShow, nil
}

// StopSocks5 关闭 SOCKS5 入口,已在监听中的连接不受影响。
func StopSocks5() {
	socksMu.Lock()
	defer socksMu.Unlock()
	if socksLn != nil {
		_ = socksLn.Close()
		socksLn = nil
	}
}

// Socks5Addr 返回给 B 端填写的地址;未启动时为空。
func Socks5Addr() string {
	socksMu.Lock()
	defer socksMu.Unlock()
	return socksShow
}

// serveSocks5 完成握手后把连接代理到真实服务器;8195 的双向字节额外喂给解析引擎。
func serveSocks5(c net.Conn, eng *capture.Engine) {
	_ = c.SetDeadline(time.Now().Add(socksHandshakeTimeout))
	host, port, err := socks5Handshake(c)
	if err != nil {
		_ = c.Close()
		return
	}
	_ = c.SetDeadline(time.Time{})

	dst := net.JoinHostPort(host, strconv.Itoa(port))
	// 打出来方便验证:能说明 B 设备确实连上来了、请求的目标是不是 8195。
	log.Printf("SOCKS5 请求: %s -> %s", c.RemoteAddr().String(), dst)
	up, err := net.DialTimeout("tcp", dst, socksDialTimeout)
	if err != nil {
		log.Printf("SOCKS5 出口失败: %s (%v)", dst, err)
		_, _ = c.Write(socks5Reply(0x05)) // 连接被拒绝
		_ = c.Close()
		return
	}
	if _, err := c.Write(socks5Reply(0x00)); err != nil {
		_ = up.Close()
		_ = c.Close()
		return
	}

	var tee *capture.Engine
	if port == gamePort {
		tee = eng
	}
	// connID 统一为 "server:port|client:port",client 是 B 设备的连接来源。
	relayTCP(c, up, tee, dst+"|"+c.RemoteAddr().String())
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

// lanIPv4 找本机一个私有 IPv4,热点网关优先(192.168.x.x)。
func lanIPv4() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	fallback := ""
	for _, ifi := range ifaces {
		if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := ifi.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			ip4 := ip.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			if ip4[0] == 192 && ip4[1] == 168 {
				return ip4.String()
			}
			if fallback == "" {
				fallback = ip4.String()
			}
		}
	}
	return fallback
}
