//go:build windows

package main

import (
	"net"
	"testing"

	"github.com/google/gopacket/pcap"
)

func TestMatchInterfaceByIP(t *testing.T) {
	devs := []pcap.Interface{
		{Name: "\\Device\\NPF_LOOP", Description: "Packet Capture", Addresses: []pcap.InterfaceAddress{{IP: net.ParseIP("127.0.0.1")}}},
		{Name: "\\Device\\NPF_ETH", Description: "Realtek Gaming GbE", Addresses: []pcap.InterfaceAddress{{IP: net.ParseIP("192.168.1.5")}}},
		{Name: "\\Device\\NPF_WIFI", Description: "Intel(R) Wi-Fi 6E AX211", Addresses: []pcap.InterfaceAddress{{IP: net.ParseIP("192.168.31.205")}}},
	}
	if got := matchInterfaceByIP(devs, net.ParseIP("192.168.31.205")); got != 2 {
		t.Fatalf("按出口地址匹配 = %d, want 2(Wi-Fi)", got)
	}
	if got := matchInterfaceByIP(devs, net.ParseIP("192.168.1.5")); got != 1 {
		t.Fatalf("按出口地址匹配 = %d, want 1(有线)", got)
	}
	if got := matchInterfaceByIP(devs, nil); got != -1 {
		t.Fatalf("探测失败应返回 -1, got %d", got)
	}
	if got := matchInterfaceByIP(devs, net.ParseIP("10.99.99.99")); got != -1 {
		t.Fatalf("地址不属于任何网卡时应返回 -1, got %d", got)
	}
}

// 本机有网时出口探测应能拿到一个非空 IPv4(离线环境跳过,不算失败)。
func TestActiveSourceIPLocal(t *testing.T) {
	ip := activeSourceIP()
	if ip == nil {
		t.Skip("本机当前无法出网,跳过出口探测断言")
	}
	if ip.To4() == nil {
		t.Fatalf("出口地址应为 IPv4, got %v", ip)
	}
	if idx := activeInterfaceIdx([]pcap.Interface{}); idx != -1 {
		t.Fatalf("空网卡列表应返回 -1, got %d", idx)
	}
}
