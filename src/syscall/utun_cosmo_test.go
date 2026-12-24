// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

package syscall_test

import (
	"encoding/binary"
	"os"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

// TestAUtunInterfaceOfAMac opens the control socket of a utun interface with the numbers of Apple. Any user can ask for
// the number of the control. Only root can connect, and that makes the interface.
func TestAUtunInterfaceOfAMac(t *testing.T) {
	if runtime.CosmoHostOS() != "darwin" {
		t.Skip("only macOS has utun interfaces")
	}
	const (
		afSystem     = 32
		control      = 2
		ctlInfo      = 0xc0644e03
		nameOfDevice = 2
	)
	fd, err := syscall.Socket(afSystem, syscall.SOCK_DGRAM, control)
	if err != nil {
		t.Fatalf("a control socket: %v", err)
	}
	defer syscall.Close(fd)
	var info struct {
		id   uint32
		name [96]byte
	}
	copy(info.name[:], "com.apple.net.utun_control")
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), ctlInfo, uintptr(unsafe.Pointer(&info))); errno != 0 {
		t.Fatalf("CTLIOCGINFO: %v", errno)
	}
	if info.id == 0 {
		t.Fatal("the utun control has no number")
	}

	// This is a struct sockaddr_ctl after a family as Linux writes one. A unit of zero is any.
	var address [32]byte
	binary.NativeEndian.PutUint16(address[0:], afSystem)
	binary.NativeEndian.PutUint16(address[2:], control)
	binary.NativeEndian.PutUint32(address[4:], info.id)
	_, _, errno := syscall.Syscall(syscall.SYS_CONNECT, uintptr(fd), uintptr(unsafe.Pointer(&address)), unsafe.Sizeof(address))
	if os.Getuid() != 0 {
		if errno != syscall.EPERM {
			t.Fatalf("connect as a user: %v, want EPERM", errno)
		}
		return
	}
	if errno != 0 {
		t.Fatalf("connect: %v", errno)
	}
	var name [16]byte
	size := uint32(len(name))
	if _, _, errno := syscall.Syscall6(syscall.SYS_GETSOCKOPT, uintptr(fd), control, nameOfDevice,
		uintptr(unsafe.Pointer(&name)), uintptr(unsafe.Pointer(&size)), 0); errno != 0 {
		t.Fatalf("the name of the interface: %v", errno)
	}
	if got := string(name[:]); !strings.HasPrefix(got, "utun") {
		t.Fatalf("the interface is %q", got)
	}
}
