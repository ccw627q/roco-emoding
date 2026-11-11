//go:build ios

package mobileios

import (
	"errors"
	"net"
	"syscall"
)

// dialDirect 连到真实服务器,并把本地源端口限制在 srcPortMin..srcPortMax。
//
// 单机方案里 Surge 的 TUN 会接管整机流量,本进程出去的连接同样会被抓到。
// 只有固定源端口段 + `SRC-PORT, 2000-2010, DIRECT` 规则才能打断环回;
// iOS 上这条路并不总能走通(实测 no route to host),所以它只是 dialOut 的兜底。
//
// 源端口先到先用:失败就换下一个,全部占用时直接报错(绝不退回不绑端口,
// 那样会重新掉进死循环)。
func dialDirect(dst string) (net.Conn, error) {
	var lastErr error
	for p := srcPortMin; p <= srcPortMax; p++ {
		conn, err := dialFromPort(dst, p)
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("没有可用的源端口")
	}
	return nil, lastErr
}

// dialFromPort 以指定源端口拨号。SO_REUSEADDR 让刚断开(TIME_WAIT)的端口能立刻复用。
func dialFromPort(dst string, port int) (net.Conn, error) {
	d := &net.Dialer{
		Timeout:   socksDialTimeout,
		LocalAddr: &net.TCPAddr{Port: port},
		Control: func(_, _ string, c syscall.RawConn) error {
			var serr error
			if err := c.Control(func(fd uintptr) {
				serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
			}); err != nil {
				return err
			}
			return serr
		},
	}
	return d.Dial("tcp", dst)
}
