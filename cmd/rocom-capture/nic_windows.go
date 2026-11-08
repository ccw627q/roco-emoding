//go:build windows

package main

import (
	"net"

	"github.com/google/gopacket/pcap"
)

// probeTargets 是用来问路由表「你走哪个源地址」的目的地。UDP 假拨号不会真的发包,
// 只让 Windows 完成一次路由选择,因此拿到的是当前系统真正在用的出口地址。
var probeTargets = []string{"223.5.5.5:53", "8.8.8.8:53", "114.114.114.114:53"}

// activeSourceIP 返回系统当前出网使用的本地 IPv4;探测失败返回 nil。
func activeSourceIP() net.IP {
	for _, target := range probeTargets {
		conn, err := net.Dial("udp", target)
		if err != nil {
			continue
		}
		ip := localIP(conn.LocalAddr())
		conn.Close()
		if ip != nil && !ip.IsUnspecified() {
			return ip
		}
	}
	return nil
}

func localIP(addr net.Addr) net.IP {
	switch a := addr.(type) {
	case *net.UDPAddr:
		return a.IP
	case *net.TCPAddr:
		return a.IP
	}
	return nil
}

// matchInterfaceByIP 在 pcap 设备里找持有该 IPv4 的那一张,返回下标;找不到 -1。
func matchInterfaceByIP(devs []pcap.Interface, ip net.IP) int {
	if ip == nil {
		return -1
	}
	for i, d := range devs {
		for _, a := range d.Addresses {
			if a.IP.Equal(ip) {
				return i
			}
		}
	}
	return -1
}

// activeInterfaceIdx 选出「当前正在使用」的网卡下标:出口源地址探测 + 设备地址匹配。
// 探测不到(离线、无路由)返回 -1,由调用方回退到旧的“第一个物理网卡”启发式。
func activeInterfaceIdx(devs []pcap.Interface) int {
	return matchInterfaceByIP(devs, activeSourceIP())
}
