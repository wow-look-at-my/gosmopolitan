// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

// eventfd.go checks the calls a program written for Linux issues itself: eventfd2 and uname.

package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

const (
	probeEfdNonblock = 0x800
	probeEfdCloexec  = 0x80000
)

func eventfdValue(fd int) (uint64, error) {
	var value uint64
	n, err := syscall.Read(fd, (*[8]byte)(unsafe.Pointer(&value))[:])
	if err == nil && n != 8 {
		err = fmt.Errorf("read %d bytes, want 8", n)
	}
	return value, err
}

func eventfdAdd(fd int, value uint64) error {
	n, err := syscall.Write(fd, (*[8]byte)(unsafe.Pointer(&value))[:])
	if err == nil && n != 8 {
		err = fmt.Errorf("wrote %d bytes, want 8", n)
	}
	return err
}

// checkEventfd makes an eventfd the way golang.org/x/sys/unix does, and
// waits on it with ppoll and with epoll.
func checkEventfd() {
	s := &softStep{name: "eventfd", soft: cosmoHostOS() == "windows"}
	made, _, errno := syscall.Syscall(syscall.SYS_EVENTFD2, 0, probeEfdNonblock|probeEfdCloexec, 0)
	var err error
	if errno != 0 {
		err = errno
	}
	if !s.do("eventfd2", err) {
		s.finish("")
		return
	}
	fd := int(made)
	defer syscall.Close(fd)

	if _, err := eventfdValue(fd); err != syscall.EAGAIN {
		s.do("read of a zero count", fmt.Errorf("%v, want EAGAIN", err))
	}
	fds := []linuxPollFd{{Fd: int32(fd), Events: linuxPollIn}}
	if found, err := linuxPoll(fds, 0); s.do("ppoll of a zero count", err) && found != 0 {
		s.do("ppoll of a zero count", fmt.Errorf("it is readable"))
	}

	epfd, err := syscall.EpollCreate1(syscall.EPOLL_CLOEXEC)
	if !s.do("epoll_create1", err) {
		s.finish("")
		return
	}
	defer syscall.Close(epfd)
	event := syscall.EpollEvent{Events: syscall.EPOLLIN, Fd: int32(fd)}
	if !s.do("epoll_ctl", syscall.EpollCtl(epfd, syscall.EPOLL_CTL_ADD, fd, &event)) {
		s.finish("")
		return
	}
	var ready [2]syscall.EpollEvent
	if found, err := syscall.EpollWait(epfd, ready[:], 0); s.do("epoll_wait of a zero count", err) && found != 0 {
		s.do("epoll_wait of a zero count", fmt.Errorf("it reports %d events", found))
	}

	if s.do("write", eventfdAdd(fd, 3)) && s.do("write", eventfdAdd(fd, 4)) {
		if found, err := linuxPoll(fds, 5000); s.do("ppoll of a count", err) && (found != 1 || fds[0].Revents&linuxPollIn == 0) {
			s.do("ppoll of a count", fmt.Errorf("found %d, events %#x", found, fds[0].Revents))
		}
		if found, err := syscall.EpollWait(epfd, ready[:], 5000); s.do("epoll_wait of a count", err) && (found != 1 || ready[0].Fd != int32(fd)) {
			s.do("epoll_wait of a count", fmt.Errorf("it reports %d events", found))
		}
		if value, err := eventfdValue(fd); s.do("read", err) && value != 7 {
			s.do("read", fmt.Errorf("the count is %d, want 7", value))
		}
		if _, err := eventfdValue(fd); err != syscall.EAGAIN {
			s.do("read after the count went to zero", fmt.Errorf("%v, want EAGAIN", err))
		}
	}
	s.finish("eventfd2 counts, and ppoll and epoll see the count")
}

func utsField[T int8 | uint8](field *[65]T) string {
	out := make([]byte, 0, len(field))
	for _, c := range field {
		if c == 0 {
			break
		}
		out = append(out, byte(c))
	}
	return string(out)
}

// checkRawUname issues uname as golang.org/x/sys/unix does, with a Linux
// utsname and RawSyscall, and compares the answer with package syscall's.
func checkRawUname() {
	s := &softStep{name: "rawuname", soft: cosmoHostOS() == "windows"}
	var raw, std syscall.Utsname
	_, _, errno := syscall.RawSyscall(syscall.SYS_UNAME, uintptr(unsafe.Pointer(&raw)), 0, 0)
	var err error
	if errno != 0 {
		err = errno
	}
	if s.do("uname through RawSyscall", err) && s.do("syscall.Uname", syscall.Uname(&std)) {
		pairs := []struct {
			name      string
			raw, want string
		}{
			{"sysname", utsField(&raw.Sysname), utsField(&std.Sysname)},
			{"nodename", utsField(&raw.Nodename), utsField(&std.Nodename)},
			{"release", utsField(&raw.Release), utsField(&std.Release)},
			{"version", utsField(&raw.Version), utsField(&std.Version)},
			{"machine", utsField(&raw.Machine), utsField(&std.Machine)},
		}
		for _, pair := range pairs {
			if pair.raw == "" || pair.raw != pair.want {
				s.do("uname through RawSyscall", fmt.Errorf("%s is %q, and syscall.Uname has %q", pair.name, pair.raw, pair.want))
			}
		}
	}
	s.finish("a Linux utsname gets the fields syscall.Uname has")
}
