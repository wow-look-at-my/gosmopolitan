// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// hostlib_cosmo.go holds CosmoDarwinLibrary.

package runtime

// CosmoDarwinLibrary loads a library or a framework of macOS by its path, and
// returns its handle.
func CosmoDarwinLibrary(path string) uintptr {
	if __hostos != _HOSTXNU {
		return 0
	}
	return cosmoDarwinLibrary(path)
}

// CosmoDarwinSymbol returns the address of a symbol of a loaded library, or
// zero when the library has none of that name.
func CosmoDarwinSymbol(library uintptr, name string) uintptr {
	if library == 0 {
		return 0
	}
	return cosmoDarwinSymbol(library, name)
}

// CosmoDarwinCall calls a C function of a loaded library. Each argument and
// the result is an integer or a pointer. The function must not call back into
// Go.
//
//go:uintptrescapes
func CosmoDarwinCall(fn uintptr, args ...uintptr) uintptr {
	if fn == 0 || len(args) > cosmoCallArgs {
		panic("runtime: a call to macOS with no function or too many arguments")
	}
	return cosmoDarwinCall(fn, args)
}
