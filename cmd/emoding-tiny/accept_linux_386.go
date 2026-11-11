//go:build linux && 386

package main

import (
	"syscall"
	"unsafe"
)

// i386 没有独立的 accept 系统调用,所有 socket 操作都通过 socketcall(2) 分发。
// Go 的 syscall.Accept 用的是子调用 18(accept4),而 iSH 这类精简环境只实现了
// 子调用 5(accept),所以这里自己发 socketcall。
const (
	_socketcallAccept = 5
)

func acceptConn(fd int) (int, error) {
	var args [3]uintptr
	args[0] = uintptr(fd)
	args[1] = 0 // 不需要对端地址
	args[2] = 0
	r, _, e := syscall.Syscall(syscall.SYS_SOCKETCALL, _socketcallAccept, uintptr(unsafe.Pointer(&args[0])), 0)
	if e != 0 {
		return -1, e
	}
	return int(r), nil
}
