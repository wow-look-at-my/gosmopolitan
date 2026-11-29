// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

package syscall_test

import (
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

// Each test runs against the memfd_create the host gives and against this package's emulation.

const mfdCloexec = 0x1

type memfdMaker struct {
	name string
	make func(name string, flags int) (int, error)
}

func memfdHost(name string, flags int) (int, error) {
	text, err := syscall.BytePtrFromString(name)
	if err != nil {
		return -1, err
	}
	fd, _, errno := syscall.Syscall(syscall.MemfdCreateForTest,uintptr(unsafe.Pointer(text)), uintptr(flags), 0)
	if errno != 0 {
		return -1, errno
	}
	return int(fd), nil
}

func memfdMakers(t *testing.T) []memfdMaker {
	if runtime.CosmoHostOS() == "windows" {
		t.Skip("a Windows host has no memfd_create: docs/STUBS-INVENTORY.md")
	}
	return []memfdMaker{{"host", memfdHost}, {"emulation", syscall.MemfdEmulatedForTest}}
}

func TestMemfdIsAFileWithNoName(t *testing.T) {
	for _, maker := range memfdMakers(t) {
		t.Run(maker.name, func(t *testing.T) {
			fd, err := maker.make("probe", mfdCloexec)
			if err != nil {
				t.Fatalf("memfd_create: %v", err)
			}
			defer syscall.Close(fd)
			text := []byte("what a memfd holds")
			if n, err := syscall.Write(fd, text); err != nil || n != len(text) {
				t.Fatalf("write: %d, %v", n, err)
			}
			got := make([]byte, len(text))
			if n, err := syscall.Pread(fd, got, 0); err != nil || string(got[:n]) != string(text) {
				t.Fatalf("pread: %q, %v, want %q", got[:n], err, text)
			}
			const size = 1 << 16
			if err := syscall.Ftruncate(fd, size); err != nil {
				t.Fatalf("ftruncate: %v", err)
			}
			var st syscall.Stat_t
			if err := syscall.Fstat(fd, &st); err != nil {
				t.Fatalf("fstat: %v", err)
			}
			if st.Mode&syscall.S_IFMT != syscall.S_IFREG || st.Size != size {
				t.Errorf("the file has mode %#o and %d bytes, want a regular file of %d", st.Mode, st.Size, size)
			}
			mapped, err := syscall.Mmap(fd, 0, size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
			if err != nil {
				t.Fatalf("mmap: %v", err)
			}
			defer syscall.Munmap(mapped)
			if string(mapped[:len(text)]) != string(text) {
				t.Errorf("the mapping starts with %q, want %q", mapped[:len(text)], text)
			}
			flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0)
			if errno != 0 || flags&syscall.FD_CLOEXEC == 0 {
				t.Errorf("the descriptor flags are %#x, %v, want close-on-exec", flags, errno)
			}
		})
	}
}

func TestMemfdRefusesWhatLinuxRefuses(t *testing.T) {
	for _, maker := range memfdMakers(t) {
		t.Run(maker.name, func(t *testing.T) {
			if fd, err := maker.make("probe", 0x4000); err != syscall.EINVAL {
				syscall.Close(fd)
				t.Errorf("a flag no system has: %v, want EINVAL", err)
			}
			if fd, err := maker.make(strings.Repeat("n", 250), 0); err != syscall.EINVAL {
				syscall.Close(fd)
				t.Errorf("a name that is too long: %v, want EINVAL", err)
			}
			fd, err := maker.make("", 0)
			if err != nil {
				t.Fatalf("memfd_create with no flag: %v", err)
			}
			defer syscall.Close(fd)
			flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0)
			if errno != 0 || flags&syscall.FD_CLOEXEC != 0 {
				t.Errorf("the descriptor flags are %#x, %v, want no close-on-exec", flags, errno)
			}
		})
	}
}
