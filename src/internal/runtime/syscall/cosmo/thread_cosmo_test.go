// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

package cosmo_test

import (
	"bytes"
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

func TestDarwinCPUMask(t *testing.T) {
	cases := []struct {
		name string
		room int
		cpus int
		want []byte
		ok   bool
	}{
		{"one CPU", 8, 1, []byte{1, 0, 0, 0, 0, 0, 0, 0}, true},
		{"ten CPUs", 128, 10, []byte{0xff, 0x03, 0, 0, 0, 0, 0, 0}, true},
		{"a full word", 8, 64, bytes.Repeat([]byte{0xff}, 8), true},
		{"one more than a word", 16, 65, append(bytes.Repeat([]byte{0xff}, 8), 1, 0, 0, 0, 0, 0, 0, 0), true},
		{"a buffer too small", 8, 65, nil, false},
		{"a buffer of no whole word", 12, 4, nil, false},
		{"no buffer", 0, 4, nil, false},
		{"no CPU", 8, 0, nil, false},
	}
	for _, c := range cases {
		mask := bytes.Repeat([]byte{0xaa}, c.room)
		size, ok := cosmo.DarwinCPUMask(mask, c.cpus)
		if ok != c.ok || size != len(c.want) {
			t.Errorf("%s: DarwinCPUMask = %d, %v, want %d, %v", c.name, size, ok, len(c.want), c.ok)
			continue
		}
		if !bytes.Equal(mask[:size], c.want) {
			t.Errorf("%s: the mask is %x, want %x", c.name, mask[:size], c.want)
		}
		// Linux writes the mask and no byte after it.
		for at := size; ok && at < len(mask); at++ {
			if mask[at] != 0xaa {
				t.Errorf("%s: byte %d after the mask changed", c.name, at)
			}
		}
	}
}
