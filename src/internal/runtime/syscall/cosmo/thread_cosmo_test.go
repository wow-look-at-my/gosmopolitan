// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

package cosmo_test

import (
	"internal/runtime/syscall/cosmo"
	"testing"
	"unsafe"
)

func TestDarwinAccessFlags(t *testing.T) {
	cases := []struct {
		name  string
		linux uintptr
		apple uintptr
		ok    bool
	}{
		{"no flag", 0, 0, true},
		{"AT_EACCESS", 0x200, 0x10, true},
		{"AT_SYMLINK_NOFOLLOW", 0x100, 0x20, true},
		{"both", 0x300, 0x30, true},
		{"AT_EMPTY_PATH", 0x1000, 0, false},
		{"AT_SYMLINK_FOLLOW", 0x400, 0, false},
	}
	for _, c := range cases {
		apple, ok := cosmo.DarwinAccessFlags(c.linux)
		if apple != c.apple || ok != c.ok {
			t.Errorf("%s: DarwinAccessFlags(%#x) = %#x, %v, want %#x, %v", c.name, c.linux, apple, ok, c.apple, c.ok)
		}
	}
}

func TestAppleProcessInfoLayout(t *testing.T) {
	var info cosmo.AppleProcessInfo
	if size := unsafe.Sizeof(info); size != 136 {
		t.Fatalf("AppleProcessInfo is %d bytes, and Apple's proc_bsdinfo is 136", size)
	}
	offsets := []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"User", unsafe.Offsetof(info.User), 20},
		{"Group", unsafe.Offsetof(info.Group), 24},
		{"RealUser", unsafe.Offsetof(info.RealUser), 28},
		{"RealGroup", unsafe.Offsetof(info.RealGroup), 32},
		{"SavedUser", unsafe.Offsetof(info.SavedUser), 36},
		{"SavedGroup", unsafe.Offsetof(info.SavedGroup), 40},
		{"Command", unsafe.Offsetof(info.Command), 48},
		{"StartSec", unsafe.Offsetof(info.StartSec), 120},
	}
	for _, offset := range offsets {
		if offset.got != offset.want {
			t.Errorf("%s is at %d, and Apple has it at %d", offset.name, offset.got, offset.want)
		}
	}
}
