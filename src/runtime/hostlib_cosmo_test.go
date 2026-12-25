// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

package runtime_test

import (
	"runtime"
	"testing"
	"unsafe"
)

func TestCosmoDarwinLibraryIsOnlyOnMacOS(t *testing.T) {
	library := runtime.CosmoDarwinLibrary("/usr/lib/libSystem.B.dylib")
	if want := runtime.CosmoHostOS() == "darwin"; (library != 0) != want {
		t.Fatalf("libSystem is loaded: %v, want %v", library != 0, want)
	}
	if runtime.CosmoDarwinLibrary("/usr/lib/none-such.dylib") != 0 {
		t.Error("a library that is not there is loaded")
	}
	if runtime.CosmoDarwinSymbol(library, "none_such_symbol") != 0 {
		t.Error("a symbol that is not there has an address")
	}
}

// snprintf takes what follows its format from the stack on a Mac, so it reads the arguments past the eighth.
func TestCosmoDarwinCallPassesArgumentsOnTheStack(t *testing.T) {
	if runtime.CosmoHostOS() != "darwin" {
		t.Skip("only macOS has its libraries")
	}
	library := runtime.CosmoDarwinLibrary("/usr/lib/libSystem.B.dylib")
	print := runtime.CosmoDarwinSymbol(library, "snprintf")
	if print == 0 {
		t.Fatal("libSystem has no snprintf")
	}
	format := []byte("%ld %ld %ld %ld %ld %ld %ld %ld\x00")
	out := make([]byte, 64)
	n := runtime.CosmoDarwinCall(print, uintptr(unsafe.Pointer(&out[0])), uintptr(len(out)), uintptr(unsafe.Pointer(&format[0])),
		0, 0, 0, 0, 0, 9, 10, 11, 12, 13, 14, 15, 16)
	if got, want := string(out[:n]), "9 10 11 12 13 14 15 16"; got != want {
		t.Errorf("snprintf wrote %q, want %q", got, want)
	}
}

type gssBuffer struct {
	length uintptr
	value  unsafe.Pointer
}

type gssOID struct {
	length   uint32
	elements unsafe.Pointer
}

// gssWords is a package variable because C gets the address of its fields, and a stack moves.
var gssWords struct {
	nameType, mech gssOID
	text, token    gssBuffer
	name, context  uintptr
	minor, flags   uint32
}

// The Kerberos library starts a context with multiple arguments. A machine with no tickets gets an error that has a text.
func TestCosmoDarwinCallReachesAFramework(t *testing.T) {
	if runtime.CosmoHostOS() != "darwin" {
		t.Skip("only macOS has its libraries")
	}
	library := runtime.CosmoDarwinLibrary("/System/Library/Frameworks/GSS.framework/GSS")
	call := func(name string, args ...uintptr) uint32 {
		fn := runtime.CosmoDarwinSymbol(library, name)
		if fn == 0 {
			t.Fatalf("GSS has no %s", name)
		}
		return uint32(runtime.CosmoDarwinCall(fn, args...))
	}
	hostBased := []byte("\x2a\x86\x48\x86\xf7\x12\x01\x02\x01\x04")
	kerberos := []byte("\x2a\x86\x48\x86\xf7\x12\x01\x02\x02")
	host := []byte("host@none-such.invalid")
	words := &gssWords
	words.nameType = gssOID{uint32(len(hostBased)), unsafe.Pointer(&hostBased[0])}
	words.mech = gssOID{uint32(len(kerberos)), unsafe.Pointer(&kerberos[0])}
	words.text = gssBuffer{uintptr(len(host)), unsafe.Pointer(&host[0])}
	at := func(p unsafe.Pointer) uintptr { return uintptr(p) }
	minor := at(unsafe.Pointer(&words.minor))
	if major := call("gss_import_name", minor, at(unsafe.Pointer(&words.text)), at(unsafe.Pointer(&words.nameType)),
		at(unsafe.Pointer(&words.name))); major != 0 || words.name == 0 {
		t.Fatalf("gss_import_name: %#x, %d", major, words.minor)
	}
	const mutualAndIntegrity = 2 | 32
	major := call("gss_init_sec_context", minor, 0, at(unsafe.Pointer(&words.context)), words.name, at(unsafe.Pointer(&words.mech)),
		mutualAndIntegrity, 0, 0, 0, 0, at(unsafe.Pointer(&words.token)), at(unsafe.Pointer(&words.flags)), 0)
	if major>>16 == 0 {
		t.Errorf("a context with no tickets: %#x, want an error", major)
	}
	if major := call("gss_release_name", minor, at(unsafe.Pointer(&words.name))); major != 0 || words.name != 0 {
		t.Errorf("gss_release_name: %#x", major)
	}
	runtime.KeepAlive(words)
	runtime.KeepAlive(host)
	runtime.KeepAlive(hostBased)
	runtime.KeepAlive(kerberos)
}
