// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

package cosmo_test

import (
	"internal/runtime/syscall/cosmo"
	"testing"
	"unsafe"
)

func TestDarwinWaitidOptions(t *testing.T) {
	cases := []struct {
		name  string
		linux uintptr
		apple uintptr
		ok    bool
	}{
		{"WEXITED", 0x4, 0x4, true},
		{"WEXITED|WNOHANG", 0x5, 0x5, true},
		{"WEXITED|WNOWAIT", 0x01000004, 0x24, true},
		{"WSTOPPED", 0x2, 0x8, true},
		{"WCONTINUED", 0x8, 0x10, true},
		{"every option", 0x0100000f, 0x3d, true},
		{"__WALL", 0x40000004, 0, false},
		{"__WCLONE", 0x80000004, 0, false},
	}
	for _, c := range cases {
		apple, ok := cosmo.DarwinWaitidOptions(c.linux)
		if apple != c.apple || ok != c.ok {
			t.Errorf("%s: DarwinWaitidOptions(%#x) = %#x, %v, want %#x, %v", c.name, c.linux, apple, ok, c.apple, c.ok)
		}
	}
}

func TestDarwinChildInfoToLinux(t *testing.T) {
	if size := unsafe.Sizeof(cosmo.AppleChildInfo{}); size != 104 {
		t.Fatalf("AppleChildInfo is %d bytes, and Apple's siginfo_t is 104", size)
	}
	if offset := unsafe.Offsetof(cosmo.LinuxChildInfo{}.Pid); offset != 16 {
		t.Fatalf("LinuxChildInfo.Pid is at %d, and Linux has si_pid at 16", offset)
	}
	cases := []struct {
		name string
		in   cosmo.AppleChildInfo
		want cosmo.LinuxChildInfo
	}{
		{"exited", cosmo.AppleChildInfo{Signo: 20, Code: 1, Pid: 42, Uid: 501, Status: 7},
			cosmo.LinuxChildInfo{Signo: 17, Code: 1, Pid: 42, Uid: 501, Status: 7}},
		{"an exit status that is also a signal number", cosmo.AppleChildInfo{Signo: 20, Code: 1, Pid: 42, Status: 30},
			cosmo.LinuxChildInfo{Signo: 17, Code: 1, Pid: 42, Status: 30}},
		{"killed by SIGUSR1", cosmo.AppleChildInfo{Signo: 20, Code: 2, Pid: 42, Status: 30},
			cosmo.LinuxChildInfo{Signo: 17, Code: 2, Pid: 42, Status: 10}},
		{"killed by SIGTERM", cosmo.AppleChildInfo{Signo: 20, Code: 2, Pid: 42, Status: 15},
			cosmo.LinuxChildInfo{Signo: 17, Code: 2, Pid: 42, Status: 15}},
		{"stopped by SIGSTOP", cosmo.AppleChildInfo{Signo: 20, Code: 5, Pid: 42, Status: 17},
			cosmo.LinuxChildInfo{Signo: 17, Code: 5, Pid: 42, Status: 19}},
		{"no child after WNOHANG", cosmo.AppleChildInfo{}, cosmo.LinuxChildInfo{}},
	}
	for _, c := range cases {
		got := cosmo.LinuxChildInfo{Signo: 99, Pid: 99, Status: 99}
		cosmo.DarwinChildInfoToLinux(&got, &c.in)
		if got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}
