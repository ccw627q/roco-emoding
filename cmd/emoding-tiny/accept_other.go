//go:build !(linux && 386)

package main

import "syscall"

func acceptConn(fd int) (int, error) {
	nfd, _, err := syscall.Accept(fd)
	return nfd, err
}
