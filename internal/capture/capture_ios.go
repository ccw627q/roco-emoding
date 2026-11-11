//go:build ios

package capture

import "errors"

// RunLive 在 iOS 上不可用:iOS 不允许原始套接字抓包,解析只走 SOCKS5 入口
// (Surge/Quantumult X 把游戏流量转到本机的 SOCKS5 监听)。
func (e *Engine) RunLive(iface string) error {
	return errors.New("iOS 版本不支持网卡抓包(用 SOCKS5 入口)")
}
