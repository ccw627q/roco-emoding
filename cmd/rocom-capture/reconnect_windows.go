//go:build windows

package main

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 断网重连:通过 SetTcpEntry 删除到游戏服务器的 8195 TCP 连接(发 RST),
// 游戏客户端会立即重连,新连接的 0x1002 ACK 带新的 AES key。
// 需要管理员权限(SetTcpEntry 对非管理员返回失败)。

const (
	gameServerPort    = 8195
	mibTcpStateEstab  = 5
	mibTcpStateDelete = 12
)

type mibTcpRow struct {
	State      uint32
	LocalAddr  uint32
	LocalPort  uint32
	RemoteAddr uint32
	RemotePort uint32
}

var (
	iphlpapi     = syscall.NewLazyDLL("iphlpapi.dll")
	pGetTcpTable = iphlpapi.NewProc("GetTcpTable")
	pSetTcpEntry = iphlpapi.NewProc("SetTcpEntry")
)

// resetGameConnections 删除所有 ESTABLISHED 且远端端口为 8195 的 IPv4 TCP 连接。
func resetGameConnections() (int, error) {
	var size uint32
	pGetTcpTable.Call(0, uintptr(unsafe.Pointer(&size)), 0)
	if size == 0 {
		return 0, fmt.Errorf("无法读取 TCP 连接表")
	}
	buf := make([]byte, size)
	r, _, _ := pGetTcpTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0)
	if r != 0 {
		return 0, fmt.Errorf("读取 TCP 连接表失败: %v", syscall.Errno(r))
	}
	n := *(*uint32)(unsafe.Pointer(&buf[0]))
	rowSize := unsafe.Sizeof(mibTcpRow{})
	closed, failed := 0, 0
	denied := false
	var lastErr error
	for i := uint32(0); i < n; i++ {
		off := unsafe.Sizeof(uint32(0)) + uintptr(i)*rowSize
		if off+rowSize > uintptr(len(buf)) {
			break
		}
		row := (*mibTcpRow)(unsafe.Pointer(&buf[off]))
		if row.State != mibTcpStateEstab || ntohs(uint16(row.RemotePort)) != gameServerPort {
			continue
		}
		row.State = mibTcpStateDelete
		if rc, _, _ := pSetTcpEntry.Call(uintptr(unsafe.Pointer(row))); rc == 0 {
			closed++
		} else {
			failed++
			if rc == 5 {
				denied = true
			}
			lastErr = fmt.Errorf("SetTcpEntry rc=%d (%v)", rc, syscall.Errno(rc))
		}
	}
	if closed == 0 && failed > 0 {
		if denied {
			return 0, fmt.Errorf("需要管理员权限(请右键以管理员身份运行)")
		}
		return 0, fmt.Errorf("删除连接失败: %v", lastErr)
	}
	return closed, nil
}

func ntohs(v uint16) uint16 {
	return v<<8 | v>>8
}

func isElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}
