//go:build !ios

package mobileios

import "net"

// dialDirect 在非 iOS 平台(本地调试用)直接拨号,不做源端口绑定。
func dialDirect(dst string) (net.Conn, error) {
	return net.DialTimeout("tcp", dst, socksDialTimeout)
}
