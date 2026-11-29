// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

package syscall_test

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

// Each test runs against the splice the host gives and against this package's emulation.

const spliceNonblock = 0x2

type spliceMaker struct {
	name     string
	splice   func(from int, fromAt *int64, to int, toAt *int64, length int, flags int) (int, error)
	vmsplice func(fd int, vectors []syscall.Iovec, flags int) (int, error)
}

func spliceHost(from int, fromAt *int64, to int, toAt *int64, length int, flags int) (int, error) {
	moved, _, errno := syscall.Syscall6(syscall.SYS_SPLICE, uintptr(from), uintptr(unsafe.Pointer(fromAt)), uintptr(to), uintptr(unsafe.Pointer(toAt)), uintptr(length), uintptr(flags))
	if errno != 0 {
		return 0, errno
	}
	return int(moved), nil
}

func vmspliceHost(fd int, vectors []syscall.Iovec, flags int) (int, error) {
	wrote, _, errno := syscall.Syscall6(syscall.SYS_VMSPLICE, uintptr(fd), uintptr(unsafe.Pointer(&vectors[0])), uintptr(len(vectors)), uintptr(flags), 0, 0)
	if errno != 0 {
		return 0, errno
	}
	return int(wrote), nil
}

func spliceMakers(t *testing.T) []spliceMaker {
	if runtime.CosmoHostOS() == "windows" {
		t.Skip("a Windows host has no splice: docs/STUBS-INVENTORY.md")
	}
	return []spliceMaker{
		{"host", spliceHost, vmspliceHost},
		{"emulation", syscall.SpliceEmulatedForTest, syscall.VmspliceEmulatedForTest},
	}
}

func splicePipe(t *testing.T) (read, write int) {
	t.Helper()
	var pipe [2]int
	if err := syscall.Pipe2(pipe[:], syscall.O_CLOEXEC); err != nil {
		t.Fatalf("pipe2: %v", err)
	}
	t.Cleanup(func() {
		syscall.Close(pipe[0])
		syscall.Close(pipe[1])
	})
	return pipe[0], pipe[1]
}

func TestSpliceMovesBetweenAPipeAndAFile(t *testing.T) {
	for _, maker := range spliceMakers(t) {
		t.Run(maker.name, func(t *testing.T) {
			read, write := splicePipe(t)
			path := filepath.Join(t.TempDir(), "file")
			if err := os.WriteFile(path, []byte("0123456789"), 0o600); err != nil {
				t.Fatal(err)
			}
			file, err := syscall.Open(path, syscall.O_RDWR, 0)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			defer syscall.Close(file)

			at := int64(3)
			moved, err := maker.splice(file, &at, write, nil, 4, 0)
			if err != nil || moved != 4 || at != 7 {
				t.Fatalf("a splice of the file to the pipe moved %d, %v, and the offset is %d, want 4 and 7", moved, err, at)
			}
			got := make([]byte, 16)
			if n, err := syscall.Read(read, got); err != nil || string(got[:n]) != "3456" {
				t.Fatalf("the pipe then holds %q, %v, want 3456", got[:n], err)
			}

			if n, err := syscall.Write(write, []byte("ab")); err != nil || n != 2 {
				t.Fatalf("write: %d, %v", n, err)
			}
			at = 1
			moved, err = maker.splice(read, nil, file, &at, 16, 0)
			if err != nil || moved != 2 || at != 3 {
				t.Fatalf("a splice of the pipe to the file moved %d, %v, and the offset is %d, want 2 and 3", moved, err, at)
			}
			if text, err := os.ReadFile(path); err != nil || string(text) != "0ab3456789" {
				t.Errorf("the file then holds %q, %v, want 0ab3456789", text, err)
			}
		})
	}
}

func TestSpliceRefusesWhatLinuxRefuses(t *testing.T) {
	for _, maker := range spliceMakers(t) {
		t.Run(maker.name, func(t *testing.T) {
			read, write := splicePipe(t)
			dir := t.TempDir()
			open := func(name string) int {
				fd, err := syscall.Open(filepath.Join(dir, name), syscall.O_RDWR|syscall.O_CREAT, 0o600)
				if err != nil {
					t.Fatalf("open: %v", err)
				}
				t.Cleanup(func() { syscall.Close(fd) })
				return fd
			}
			first, second := open("first"), open("second")
			if _, err := maker.splice(first, nil, second, nil, 4, 0); err != syscall.EINVAL {
				t.Errorf("a splice between two files: %v, want EINVAL", err)
			}
			at := int64(0)
			if _, err := maker.splice(read, &at, first, nil, 4, 0); err != syscall.ESPIPE {
				t.Errorf("a splice with an offset for the pipe: %v, want ESPIPE", err)
			}
			if _, err := maker.splice(read, nil, first, nil, 4, spliceNonblock); err != syscall.EAGAIN {
				t.Errorf("a splice of an empty pipe that must not wait: %v, want EAGAIN", err)
			}
			if _, err := maker.splice(first, nil, write, nil, 4, 0x40); err != syscall.EINVAL {
				t.Errorf("a splice with a flag no system has: %v, want EINVAL", err)
			}
		})
	}
}

func TestVmspliceWritesMemoryToAPipe(t *testing.T) {
	for _, maker := range spliceMakers(t) {
		t.Run(maker.name, func(t *testing.T) {
			read, write := splicePipe(t)
			parts := [][]byte{[]byte("one "), []byte("two")}
			vectors := make([]syscall.Iovec, len(parts))
			for i, part := range parts {
				vectors[i].Base = &part[0]
				vectors[i].SetLen(len(part))
			}
			wrote, err := maker.vmsplice(write, vectors, 0)
			if err != nil || wrote != 7 {
				t.Fatalf("vmsplice: %d, %v, want 7", wrote, err)
			}
			got := make([]byte, 16)
			if n, err := syscall.Read(read, got); err != nil || string(got[:n]) != "one two" {
				t.Errorf("the pipe then holds %q, %v", got[:n], err)
			}
			file, err := syscall.Open(filepath.Join(t.TempDir(), "file"), syscall.O_RDWR|syscall.O_CREAT, 0o600)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			defer syscall.Close(file)
			if _, err := maker.vmsplice(file, vectors, 0); err != syscall.EBADF {
				t.Errorf("vmsplice to a file: %v, want EBADF", err)
			}
		})
	}
}
