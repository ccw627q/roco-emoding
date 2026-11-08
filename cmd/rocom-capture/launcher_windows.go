//go:build windows

package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"github.com/google/gopacket/pcap"
	"github.com/whoisnian/rocom-capture/internal/build"
)

var (
	shell32              = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteW    = shell32.NewProc("ShellExecuteW")
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procSetConsoleTitleW = kernel32.NewProc("SetConsoleTitleW")
)

// autoStart Windows 双击启动模式:
// 1. 检查管理员权限，不是则自提权
// 2. 显示网卡选择菜单
// 返回 (网卡描述, 网卡名, error)
func autoStart() (string, string, error) {
	setConsoleTitle("恶魔叮 v" + build.Version)

	// 检查管理员权限
	if !isAdmin() {
		fmt.Println("========================================")
		fmt.Println("  恶魔叮 v" + build.Version)
		fmt.Println("========================================")
		fmt.Println()
		fmt.Println("请求管理员权限...")
		exe, err := os.Executable()
		if err != nil {
			return "", "", fmt.Errorf("获取程序路径失败: %v", err)
		}
		verbPtr, _ := syscall.UTF16PtrFromString("runas")
		exePtr, _ := syscall.UTF16PtrFromString(exe)
		paramsPtr, _ := syscall.UTF16PtrFromString("")
		dirPtr, _ := syscall.UTF16PtrFromString(filepath.Dir(exe))

		ret, _, _ := procShellExecuteW.Call(
			0,
			uintptr(unsafe.Pointer(verbPtr)),
			uintptr(unsafe.Pointer(exePtr)),
			uintptr(unsafe.Pointer(paramsPtr)),
			uintptr(unsafe.Pointer(dirPtr)),
			1, // SW_SHOWNORMAL
		)
		if ret <= 32 {
			fmt.Println("请求管理员权限失败，请右键以管理员身份运行")
			fmt.Println("按回车键退出...")
			bufio.NewReader(os.Stdin).ReadLine()
			os.Exit(1)
		}
		os.Exit(0)
	}

	// 列出所有 pcap 网卡
	devs, err := pcap.FindAllDevs()
	if err != nil {
		return "", "", fmt.Errorf("获取网卡列表失败: %v (请确认已安装 Npcap)", err)
	}
	if len(devs) == 0 {
		return "", "", fmt.Errorf("未找到任何网卡，请确认已安装 Npcap 并勾选 WinPcap 兼容模式")
	}

	// 默认选中系统当前正在出网的网卡(出口探测);探测不到再退回“第一个非虚拟物理网卡”。
	defaultIdx := activeInterfaceIdx(devs)
	if defaultIdx < 0 {
		for i, d := range devs {
			desc := strings.ToLower(d.Description)
			if strings.Contains(desc, "loopback") || strings.Contains(desc, "adapter for loopback") {
				continue
			}
			if strings.Contains(desc, "virtual") || strings.Contains(desc, "hyper-v") ||
				strings.Contains(desc, "vmware") || strings.Contains(desc, "virtualbox") ||
				strings.Contains(desc, "miniport") || strings.Contains(desc, "wi-fi direct") {
				continue
			}
			if len(d.Addresses) > 0 {
				defaultIdx = i
				break
			}
		}
	}
	if defaultIdx < 0 && len(devs) > 0 {
		defaultIdx = 0
	}

	for {
		// 显示菜单
		fmt.Println("========================================")
		fmt.Println("  恶魔叮 v" + build.Version)
		fmt.Println("========================================")
		fmt.Println()
		fmt.Println("请选择网卡:")
		fmt.Println()
		for i, d := range devs {
			marker := "  "
			if i == defaultIdx {
				marker = "* "
			}
			desc := d.Description
			if desc == "" {
				desc = "(no description)"
			}
			ip := ""
			for _, a := range d.Addresses {
				if a.IP.To4() != nil && !a.IP.IsLoopback() {
					ip = "  [" + a.IP.String() + "]"
					break
				}
			}
			fmt.Printf("%s[%d] %s%s\n", marker, i+1, desc, ip)
		}
		fmt.Println()
		fmt.Printf("  [0] 退出\n")
		fmt.Println()
		fmt.Printf("输入编号 (默认 %d): ", defaultIdx+1)

		reader := bufio.NewReader(os.Stdin)
		line, _ := reader.ReadString('\n')
		line = strings.TrimSpace(line)

		if line == "" {
			// 回车用默认选项
			d := devs[defaultIdx]
			desc := d.Description
			return desc, desc, nil
		}

		num, err := strconv.Atoi(line)
		if err != nil || num < 0 || num > len(devs) {
			fmt.Println()
			fmt.Println("无效输入，请重新选择")
			continue
		}

		if num == 0 {
			os.Exit(0)
		}

		d := devs[num-1]
		desc := d.Description
		if desc == "" {
			desc = d.Name
		}
		return desc, desc, nil
	}
}

// isAdmin 检查当前是否以管理员权限运行。
func isAdmin() bool {
	f, err := os.Open("\\\\.\\PHYSICALDRIVE0")
	if err != nil {
		return false
	}
	f.Close()
	return true
}

// setConsoleTitle 设置控制台窗口标题。
func setConsoleTitle(title string) {
	ptr, _ := syscall.UTF16PtrFromString(title)
	procSetConsoleTitleW.Call(uintptr(unsafe.Pointer(ptr)))
}
