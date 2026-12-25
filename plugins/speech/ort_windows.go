//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

func openSharedLib(path string) (uintptr, error) {
	h, err := syscall.LoadLibrary(path)
	return uintptr(h), err
}

func ortPathArg(path string) (uintptr, any) {
	u, _ := syscall.UTF16FromString(path)
	if len(u) == 0 {
		u = []uint16{0}
	}
	return uintptr(unsafe.Pointer(&u[0])), u
}
