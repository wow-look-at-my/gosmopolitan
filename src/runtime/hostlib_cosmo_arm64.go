// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// hostlib_cosmo_arm64.go holds cosmoLongCall.

package runtime

import (
	"internal/abi"
	"unsafe"
)

const cosmoCallArgs = 16

// A cosmoLongCall is one call into C. The offsets are known to cosmo_longcall_trampoline.
type cosmoLongCall struct {
	fn   uintptr
	args [cosmoCallArgs]uintptr
	ret  uintptr
}

func cosmo_longcall_trampoline()

//go:nosplit
func cosmoLongC(call *cosmoLongCall) {
	entersyscall()
	asmcgocall(unsafe.Pointer(abi.FuncPCABI0(cosmo_longcall_trampoline)), unsafe.Pointer(call))
	exitsyscall()
}

func cosmoDarwinLibrary(path string) uintptr {
	lib := __syslib
	if lib == nil || lib.version < 6 || lib.dlopen == 0 || lib.dlsym == 0 {
		return 0
	}
	name := append([]byte(path), 0)
	return CosmoDarwinCall(lib.dlopen, uintptr(unsafe.Pointer(&name[0])), _RTLD_NOW)
}

func cosmoDarwinSymbol(library uintptr, name string) uintptr {
	text := append([]byte(name), 0)
	return CosmoDarwinCall(__syslib.dlsym, library, uintptr(unsafe.Pointer(&text[0])))
}

func cosmoDarwinCall(fn uintptr, args []uintptr) uintptr {
	call := cosmoLongCall{fn: fn}
	copy(call.args[:], args)
	cosmoLongC(&call)
	return call.ret
}
