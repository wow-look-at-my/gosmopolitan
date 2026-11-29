// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// xsyshost_cosmo.go checks statx and sysinfo as golang.org/x/sys/unix issues them.

package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// probeStatx is the start of Linux's struct statx, and room for the rest.
type probeStatx struct {
	Mask       uint32
	Blksize    uint32
	Attributes uint64
	Nlink      uint32
	Uid        uint32
	Gid        uint32
	Mode       uint16
	_          uint16
	Ino        uint64
	Size       uint64
	_          [208]byte
}

// probeSysinfo is Linux's struct sysinfo.
type probeSysinfo struct {
	Uptime    int64
	Loads     [3]uint64
	Totalram  uint64
	Freeram   uint64
	Sharedram uint64
	Bufferram uint64
	Totalswap uint64
	Freeswap  uint64
	Procs     uint16
	_         [6]byte
	Totalhigh uint64
	Freehigh  uint64
	Unit      uint32
	_         [4]byte
}

func xsysHost(s *softStep) {
	const basic = 0x7ff
	cwd := -100
	exe, err := os.Executable()
	if s.do("os.Executable", err) {
		want, err := os.Stat(exe)
		name, _ := syscall.BytePtrFromString(exe)
		var got probeStatx
		_, _, errno := syscall.Syscall6(xsysStatx, uintptr(cwd), uintptr(unsafe.Pointer(name)), 0, basic, uintptr(unsafe.Pointer(&got)), 0)
		if s.do("stat", err) && s.do("statx", errnoError(errno)) {
			if got.Mask&basic != basic || int64(got.Size) != want.Size() || os.FileMode(got.Mode&0o777) != want.Mode().Perm() || got.Nlink == 0 || got.Ino == 0 {
				s.do("statx", fmt.Errorf("mask %#x, size %d, mode %#o, links %d, inode %d, and stat has size %d, mode %#o",
					got.Mask, got.Size, got.Mode, got.Nlink, got.Ino, want.Size(), want.Mode().Perm()))
			}
		}
	}

	var info probeSysinfo
	_, _, errno := syscall.RawSyscall(xsysSysinfo, uintptr(unsafe.Pointer(&info)), 0, 0)
	if s.do("sysinfo", errnoError(errno)) {
		if info.Uptime <= 0 || info.Totalram == 0 || info.Freeram > info.Totalram || info.Freeswap > info.Totalswap || info.Procs == 0 || info.Unit == 0 {
			s.do("sysinfo", fmt.Errorf("the host reads as %+v", info))
		}
	}
}
