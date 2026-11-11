package mobileios

import (
	"encoding/binary"
	"errors"
	"io"
	"log"
	"net"
	"strconv"
	"time"
)

// localProxyAddr 是 sing-box / Clash 这类工具在本机开的代理入口(mixed/socks)。
//
// 为什么绕这一道:单机方案里本 App 出去连接同样会被 VPN 抓进 TUN。
// 直接出站要靠「固定源端口 + SRC-PORT 直连」打断环回,实测在 iOS 上会
// `no route to host`(整段源端口都失败)。改成先连这个本地入口做 SOCKS5 握手,
// 由工具自己发起真实连接——它自己的流量不会进自己的 TUN,环回问题从根上消失。
const localProxyAddr = "127.0.0.1:7890"

// dialOut 优先走本地代理入口,连不上再退回直连(部分工具用源端口规则即可)。
func dialOut(dst string) (net.Conn, error) {
	if c, err := dialViaProxy(localProxyAddr, dst); err == nil {
		return c, nil
	} else {
		log.Printf("本地代理 %s 不可用(%v),改用直连", localProxyAddr, err)
	}
	return dialDirect(dst)
}

// dialViaProxy 通过本地 SOCKS5 入口连到 dst。
func dialViaProxy(proxy, dst string) (net.Conn, error) {
	host, portStr, err := net.SplitHostPort(dst)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, err
	}

	c, err := net.DialTimeout("tcp", proxy, 2*time.Second)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = c.Close()
		}
	}()

	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write([]byte{5, 1, 0}); err != nil {
		return nil, err
	}
	var resp [2]byte
	if _, err := io.ReadFull(c, resp[:]); err != nil {
		return nil, err
	}
	if resp[0] != 5 || resp[1] != 0 {
		return nil, errors.New("代理不支持无认证 SOCKS5")
	}

	req := []byte{5, 1, 0}
	ip := net.ParseIP(host)
	switch {
	case ip != nil && ip.To4() != nil:
		req = append(req, 1)
		req = append(req, ip.To4()...)
	case ip != nil:
		req = append(req, 4)
		req = append(req, ip.To16()...)
	default:
		if len(host) > 255 {
			return nil, errors.New("域名过长")
		}
		req = append(req, 3, byte(len(host)))
		req = append(req, host...)
	}
	var pb [2]byte
	binary.BigEndian.PutUint16(pb[:], uint16(port))
	req = append(req, pb[:]...)
	if _, err := c.Write(req); err != nil {
		return nil, err
	}

	var head [4]byte
	if _, err := io.ReadFull(c, head[:]); err != nil {
		return nil, err
	}
	if head[0] != 5 {
		return nil, errors.New("代理应答版本错误")
	}
	if head[1] != 0 {
		return nil, errors.New("代理拒绝连接")
	}
	switch head[3] {
	case 1:
		var b [6]byte
		if _, err := io.ReadFull(c, b[:]); err != nil {
			return nil, err
		}
	case 4:
		var b [18]byte
		if _, err := io.ReadFull(c, b[:]); err != nil {
			return nil, err
		}
	case 3:
		var l [1]byte
		if _, err := io.ReadFull(c, l[:]); err != nil {
			return nil, err
		}
		b := make([]byte, int(l[0])+2)
		if _, err := io.ReadFull(c, b); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("代理应答地址类型错误")
	}
	_ = c.SetDeadline(time.Time{})
	ok = true
	return c, nil
}
