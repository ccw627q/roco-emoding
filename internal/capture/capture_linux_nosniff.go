//go:build linux && !android && nosniff

package capture

import "errors"

// RunLive 在精简构建(-tags nosniff)下不可用:该构建只走 SOCKS5 入口,不做网卡抓包。
func (e *Engine) RunLive(iface string) error {
	return errors.New("此构建未包含实时抓包(用 SOCKS5 入口)")
}
