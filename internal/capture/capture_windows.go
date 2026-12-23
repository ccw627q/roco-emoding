//go:build windows

package capture

import (
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/google/gopacket"
	"github.com/google/gopacket/pcap"
)

// errDeviceNotFound 表示未找到匹配的 pcap 设备。
type errDeviceNotFound struct {
	name    string
	devices []pcap.Interface
}

func (e *errDeviceNotFound) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "未找到网卡 %q，可用设备:\n", e.name)
	for _, d := range e.devices {
		desc := d.Description
		if desc == "" {
			desc = "(无描述)"
		}
		fmt.Fprintf(&b, "  %s  %s\n", d.Name, desc)
	}
	return b.String()
}

// RunLive 在指定网卡上用 pcap(WinPcap/Npcap) 被动抓包。阻塞运行。
// iface 可以是 pcap 设备名(如 \Device\NPF_{...})，也可以是设备描述的子串(如 "WLAN")。
func (e *Engine) RunLive(iface string) error {
	// 注意：Windows 版不做单臂网关去重(ignoreSelfIPs)。
	// 原因:PC 版游戏运行在同一台机器上时,源/目的 IP 都是本机 IP,
	// 加了 skipIP 会把所有流量都过滤掉,导致抓不到任何数据。
	// 手机连电脑热点的场景,由于 Windows 移动热点走的是虚拟网卡
	// (Wi-Fi Direct),流量不会被 SNAT 成主机 IP 后从同一网卡再发一遍,
	// 因此也不需要去重。

	defer close(e.Out)

	handle, err := openPcapHandle(iface, e.Port)
	if err != nil {
		return err
	}
	e.setStopFn(handle.Close)
	defer func() {
		handle.Close()
		e.clearStopFn()
	}()

	src := gopacket.NewPacketSource(handle, handle.LinkType())
	src.NoCopy = true
	e.process(src)
	return nil
}

// openPcapHandle 查找匹配的 pcap 设备并打开，设置 BPF 过滤只抓目标端口 TCP 流量。
func openPcapHandle(iface string, port int) (*pcap.Handle, error) {
	devs, err := pcap.FindAllDevs()
	if err != nil {
		return nil, fmt.Errorf("枚举网卡失败: %w", err)
	}
	if len(devs) == 0 {
		return nil, errors.New("未找到任何 pcap 网卡，请确认已安装 Npcap 或 WinPcap")
	}

	// 1. 精确匹配设备 Name
	for _, d := range devs {
		if d.Name == iface {
			return openLive(d, port)
		}
	}

	// 2. 模糊匹配设备 Description（不区分大小写的子串匹配）
	lower := strings.ToLower(iface)
	for _, d := range devs {
		if strings.Contains(strings.ToLower(d.Description), lower) {
			log.Printf("网卡匹配: %q → %s (%s)", iface, d.Name, d.Description)
			return openLive(d, port)
		}
	}

	return nil, &errDeviceNotFound{name: iface, devices: devs}
}

func openLive(dev pcap.Interface, port int) (*pcap.Handle, error) {
	// 使用 InactiveHandle 配置 ImmediateMode + 50ms 超时，避免低频单包在内核缓冲里等满 1 秒才上报。
	ih, err := pcap.NewInactiveHandle(dev.Name)
	if err != nil {
		return nil, fmt.Errorf("准备网卡 %s 失败: %w", dev.Name, err)
	}
	defer ih.CleanUp()

	if err := ih.SetSnapLen(65535); err != nil {
		return nil, fmt.Errorf("设置 SnapLen 失败: %w", err)
	}
	if err := ih.SetPromisc(true); err != nil {
		return nil, fmt.Errorf("设置混杂模式失败: %w", err)
	}
	if err := ih.SetTimeout(50 * time.Millisecond); err != nil {
		return nil, fmt.Errorf("设置抓包超时失败: %w", err)
	}
	if err := ih.SetImmediateMode(true); err != nil {
		// 旧版 WinPcap 可能不支持 ImmediateMode，回退到 50ms 超时继续运行。
		log.Printf("网卡 %s 不支持 ImmediateMode，使用 50ms 超时: %v", dev.Name, err)
	}

	handle, err := ih.Activate()
	if err != nil {
		return nil, fmt.Errorf("打开网卡 %s 失败: %w", dev.Name, err)
	}
	filter := fmt.Sprintf("tcp and (dst port %d or src port %d)", port, port)
	if err := handle.SetBPFFilter(filter); err != nil {
		handle.Close()
		return nil, fmt.Errorf("设置 BPF 过滤失败: %w", err)
	}
	return handle, nil
}

// ignoreSelfIPs 把本机所有网卡的单播 IP 登记进忽略集(单臂 NAT 去重,见 RunLive)。
// Windows 上遍历全部接口，找到与 iface 名称/描述匹配的那个来读取 IP。
func ignoreSelfIPs(e *Engine, iface string) {
	ifis, err := net.Interfaces()
	if err != nil {
		return
	}

	lowerIface := strings.ToLower(iface)
	var matched *net.Interface
	for i := range ifis {
		ifi := &ifis[i]
		// 精确匹配名称
		if ifi.Name == iface {
			matched = ifi
			break
		}
		// 模糊匹配名称（Windows 上网卡名可能是 "WLAN"、"以太网" 等）
		if strings.Contains(strings.ToLower(ifi.Name), lowerIface) {
			matched = ifi
			break
		}
	}

	if matched == nil {
		// 没找到匹配的网卡，退化为忽略所有非回环网卡的 IP
		// 这在 Windows 上更保守，但可以确保去重有效
		var allIPs []netip.Addr
		for _, ifi := range ifis {
			if ifi.Flags&net.FlagLoopback != 0 {
				continue
			}
			ips := ifaceIPs(&ifi)
			allIPs = append(allIPs, ips...)
			for _, ip := range ips {
				e.AddSkipIP(ip)
			}
		}
		if len(allIPs) > 0 {
			log.Printf("单臂网关去重: 未精确匹配网卡 %q，忽略所有非回环 IP %v", iface, allIPs)
		}
		return
	}

	ips := ifaceIPs(matched)
	for _, ip := range ips {
		e.AddSkipIP(ip)
	}
	if len(ips) > 0 {
		log.Printf("单臂网关去重: 忽略网卡 %s 的 IP %v", matched.Name, ips)
	}
}

func ifaceIPs(ifi *net.Interface) []netip.Addr {
	addrs, err := ifi.Addrs()
	if err != nil {
		return nil
	}
	var ips []netip.Addr
	for _, a := range addrs {
		var raw net.IP
		switch v := a.(type) {
		case *net.IPNet:
			raw = v.IP
		case *net.IPAddr:
			raw = v.IP
		}
		if ip, ok := netip.AddrFromSlice(raw); ok && !ip.IsLoopback() {
			ip = ip.Unmap()
			ips = append(ips, ip)
		}
	}
	return ips
}
