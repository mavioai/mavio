//go:build !windows

package main

import (
	"unsafe"

	"github.com/ebitengine/purego"
)

func openSharedLib(path string) (uintptr, error) {
	return purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
}

func ortPathArg(path string) (uintptr, any) {
	b := append([]byte(path), 0)
	return uintptr(unsafe.Pointer(&b[0])), b
}
