//go:build !windows

package main

import "fmt"

// autoStart 在非 Windows 平台不支持，直接返回错误。
func autoStart() (string, string, error) {
	return "", "", fmt.Errorf("自动启动模式仅支持 Windows，请使用 -iface 或 -pcap 参数")
}
