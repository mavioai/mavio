//go:build !windows

package main

import (
	"fmt"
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

func lookupCoreMLEP(handle uintptr) (func(opts uintptr, flags uint32) uintptr, error) {
	sym, err := purego.Dlsym(handle, "OrtSessionOptionsAppendExecutionProvider_CoreML")
	if err != nil {
		return nil, fmt.Errorf("CoreML EP unavailable: %w", err)
	}
	var fn func(opts uintptr, flags uint32) uintptr
	purego.RegisterFunc(&fn, sym)
	return fn, nil
}
