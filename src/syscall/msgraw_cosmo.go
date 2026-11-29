// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// msgraw_cosmo.go holds mmsghdr.

package syscall

import (
	"internal/runtime/syscall/cosmo"
	"unsafe"
)

// A program written for Linux can issue sendmsg, recvmsg, sendmmsg and
// recvmmsg itself, as golang.org/x/sys/unix and golang.org/x/net do.

// mmsghdr is one entry of the vector sendmmsg and recvmmsg take.
type mmsghdr struct {
	Hdr Msghdr
	Len uint32
	_   [4]byte
}

const (
	// msgMaxVector is the longest vector Linux takes in one call.
	msgMaxVector = 1024
	// msgMaxControl bounds the control data of one raw send.
	msgMaxControl = 64 << 10

	linuxMSG_WAITFORONE = 0x10000
)

// darwinMsgTrap reports whether trap is a message call this file serves,
// which it does only on a macOS host.
//
//go:nosplit
func darwinMsgTrap(trap uintptr) bool {
	switch trap {
	case SYS_SENDMSG, SYS_RECVMSG, sysSendmmsg, SYS_RECVMMSG:
		return cosmo.Darwin()
	}
	return false
}

// darwinMsgSyscall serves a trapped call. The header may be on the caller's
// stack, and the work below can grow that stack.
//
//go:nosplit
func darwinMsgSyscall(trap, fd, msg, a3, a4 uintptr) (r1, r2 uintptr, err Errno) {
	return darwinMsgRaw(trap, int(fd), unsafe.Pointer(msg), a3, a4)
}

func darwinMsgRaw(trap uintptr, fd int, msg unsafe.Pointer, a3, a4 uintptr) (r1, r2 uintptr, err Errno) {
	if msg == nil {
		return ^uintptr(0), 0, EFAULT
	}
	var count int
	switch trap {
	case SYS_SENDMSG:
		count, err = darwinRawSendmsg(fd, (*Msghdr)(msg), int(a3))
	case SYS_RECVMSG:
		count, err = darwinRawRecvmsg(fd, (*Msghdr)(msg), int(a3))
	default:
		if a3 > msgMaxVector {
			a3 = msgMaxVector
		}
		vector := unsafe.Slice((*mmsghdr)(msg), int(a3))
		if trap == sysSendmmsg {
			count, err = darwinRawSendmmsg(fd, vector, int(a4))
		} else {
			count, err = darwinRawRecvmmsg(fd, vector, int(a4))
		}
	}
	if err != 0 {
		return ^uintptr(0), 0, err
	}
	return uintptr(count), 0, 0
}

// hostSendmsg sends a header that already has Apple's shape.
func hostSendmsg(fd int, msg *Msghdr, flags int) (int, Errno) {
	sent, _, failure := hostSyscall6(SYS_SENDMSG, uintptr(fd), uintptr(unsafe.Pointer(msg)), uintptr(flags), 0, 0, 0)
	if failure != 0 {
		return 0, failure
	}
	return int(sent), 0
}

// hostRecvmsg receives into a header and leaves Apple's shape in its buffers.
func hostRecvmsg(fd int, msg *Msghdr, flags int) (int, Errno) {
	received, _, failure := hostSyscall6(SYS_RECVMSG, uintptr(fd), uintptr(unsafe.Pointer(msg)), uintptr(flags), 0, 0, 0)
	if failure != 0 {
		return 0, failure
	}
	return int(received), 0
}

// darwinRawSendmsg sends a header in the Linux shape. The caller's header
// and buffers stay as they are: the translation goes into copies.
func darwinRawSendmsg(fd int, msg *Msghdr, flags int) (int, Errno) {
	host := *msg
	var name [SizeofSockaddrAny]byte
	length, err := darwinSockaddrToApple(&name, unsafe.Pointer(msg.Name), int(msg.Namelen))
	if err != nil {
		return 0, err.(Errno)
	}
	host.Name, host.Namelen = nil, 0
	if length > 0 {
		host.Name, host.Namelen = &name[0], uint32(length)
	}
	host.Control = nil
	host.SetControllen(0)
	if msg.Control != nil && msg.Controllen > 0 {
		if msg.Controllen > msgMaxControl {
			return 0, ENOBUFS
		}
		control := make([]byte, msg.Controllen)
		used, errno := cosmo.CmsgToApple(uintptr(unsafe.Pointer(msg.Control)), uintptr(msg.Controllen),
			uintptr(unsafe.Pointer(&control[0])), uintptr(len(control)))
		if errno != 0 {
			return 0, Errno(errno)
		}
		if used > 0 {
			host.Control = &control[0]
			host.SetControllen(int(used))
		}
	}
	return hostSendmsg(fd, &host, flags)
}

// darwinRawRecvmsg receives into a header in the Linux shape. The host
// writes an Apple address and Apple control records into the caller's own
// buffers, and both are put into the Linux shape in place.
func darwinRawRecvmsg(fd int, msg *Msghdr, flags int) (int, Errno) {
	cloexec := flags&MSG_CMSG_CLOEXEC != 0
	flags &^= MSG_CMSG_CLOEXEC
	capacity := msg.Controllen
	received, failure := hostRecvmsg(fd, msg, flags)
	if failure != 0 {
		return 0, failure
	}
	if msg.Name != nil {
		darwinFixRecvSockaddr((*RawSockaddrAny)(unsafe.Pointer(msg.Name)), msg.Namelen)
	}
	if msg.Control != nil && msg.Controllen > 0 {
		var apply func(int32)
		if cloexec {
			apply = func(passed int32) { fcntl(int(passed), F_SETFD, FD_CLOEXEC) }
		}
		used, truncated := cosmo.CmsgToLinux(uintptr(unsafe.Pointer(msg.Control)), uintptr(msg.Controllen),
			uintptr(capacity), apply, func(passed int32) { Close(int(passed)) })
		msg.SetControllen(int(used))
		if truncated {
			msg.Flags |= MSG_CTRUNC
		}
	}
	return received, 0
}

// darwinRawSendmmsg sends each message of the vector in turn. Like Linux,
// it reports the count sent when a later message fails, and the failure
// only when the first one does.
func darwinRawSendmmsg(fd int, vector []mmsghdr, flags int) (int, Errno) {
	for idx := range vector {
		sent, failure := darwinRawSendmsg(fd, &vector[idx].Hdr, flags)
		if failure != 0 {
			if idx == 0 {
				return 0, failure
			}
			return idx, 0
		}
		vector[idx].Len = uint32(sent)
	}
	return len(vector), 0
}

// darwinRawRecvmmsg receives into each message of the vector in turn. With
// MSG_WAITFORONE only the first receive waits.
func darwinRawRecvmmsg(fd int, vector []mmsghdr, flags int) (int, Errno) {
	waitForOne := flags&linuxMSG_WAITFORONE != 0
	flags &^= linuxMSG_WAITFORONE
	for idx := range vector {
		each := flags
		if idx > 0 && waitForOne {
			each |= MSG_DONTWAIT
		}
		received, failure := darwinRawRecvmsg(fd, &vector[idx].Hdr, each)
		if failure != 0 {
			if idx == 0 {
				return 0, failure
			}
			return idx, 0
		}
		vector[idx].Len = uint32(received)
	}
	return len(vector), 0
}
