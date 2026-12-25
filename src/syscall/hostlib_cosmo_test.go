// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package syscall_test

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

// hostlibWords is a package variable because the call takes addresses of the heap.
var hostlibWords struct {
	path, missing, name, unknown, text []byte
	args                               [17]uintptr
}

func TestHostlibCallsALibraryOfMacOS(t *testing.T) {
	w := &hostlibWords
	w.path, w.missing = []byte("/usr/lib/libSystem.B.dylib\x00"), []byte("/usr/lib/none-such.dylib\x00")
	w.name, w.unknown, w.text = []byte("strnlen\x00"), []byte("none_such_symbol\x00"), []byte("a text\x00")
	call := func(operation, a, b, c uintptr) (uintptr, syscall.Errno) {
		r, _, err := syscall.Syscall6(syscall.SYS_COSMO_HOSTLIB, operation, a, b, c, 0, 0)
		return r, err
	}
	at := func(text []byte) uintptr { return uintptr(unsafe.Pointer(&text[0])) }

	library, err := call(syscall.COSMO_HOSTLIB_OPEN, at(w.path), 0, 0)
	if runtime.CosmoHostOS() != "darwin" || runtime.GOARCH != "arm64" {
		if err != syscall.ENOSYS {
			t.Fatalf("a host with no such library: %v, want ENOSYS", err)
		}
		return
	}
	if err != 0 || library == 0 {
		t.Fatalf("open: %#x, %v", library, err)
	}
	function, err := call(syscall.COSMO_HOSTLIB_SYMBOL, library, at(w.name), 0)
	if err != 0 || function == 0 {
		t.Fatalf("symbol: %#x, %v", function, err)
	}
	w.args[0], w.args[1] = at(w.text), 100
	args := uintptr(unsafe.Pointer(&w.args[0]))
	if length, err := call(syscall.COSMO_HOSTLIB_CALL, function, args, 2); err != 0 || length != 6 {
		t.Errorf("strnlen: %d, %v, want 6", length, err)
	}

	for name, c := range map[string]struct {
		operation, a, b, c uintptr
		want               syscall.Errno
	}{
		"a missing library":  {syscall.COSMO_HOSTLIB_OPEN, at(w.missing), 0, 0, syscall.ENOENT},
		"no path":            {syscall.COSMO_HOSTLIB_OPEN, 0, 0, 0, syscall.EFAULT},
		"a missing symbol":   {syscall.COSMO_HOSTLIB_SYMBOL, library, at(w.unknown), 0, syscall.ENOENT},
		"no name":            {syscall.COSMO_HOSTLIB_SYMBOL, library, 0, 0, syscall.EFAULT},
		"no function":        {syscall.COSMO_HOSTLIB_CALL, 0, args, 1, syscall.EINVAL},
		"too many arguments": {syscall.COSMO_HOSTLIB_CALL, function, args, 17, syscall.EINVAL},
		"no arguments":       {syscall.COSMO_HOSTLIB_CALL, function, 0, 1, syscall.EINVAL},
		"another operation":  {9, 0, 0, 0, syscall.EINVAL},
	} {
		if _, err := call(c.operation, c.a, c.b, c.c); err != c.want {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	runtime.KeepAlive(w)
}
