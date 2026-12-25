// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo && !arm64

package runtime

const cosmoCallArgs = 16

func cosmoDarwinLibrary(path string) uintptr { return 0 }

func cosmoDarwinSymbol(library uintptr, name string) uintptr { return 0 }

func cosmoDarwinCall(fn uintptr, args []uintptr) uintptr {
	panic("runtime: no library of macOS is loaded here")
}
