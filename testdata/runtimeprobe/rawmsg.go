// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

// rawmsg.go holds rawMmsghdr.

package main

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

// The checks here issue sendmsg, recvmsg, sendmmsg and recvmmsg themselves,
// with a Linux address and Linux control records in the header.

// rawMmsghdr is one entry of the vector sendmmsg and recvmmsg take.
type rawMmsghdr struct {
	Hdr syscall.Msghdr
	Len uint32
	_   [4]byte
}

const rawMsgWaitForOne = 0x10000 // MSG_WAITFORONE

// rawSendmmsg is the number of sendmmsg, which package syscall does not name on amd64.
func rawSendmmsg() uintptr {
	if runtime.GOARCH == "amd64" {
		return 307
	}
	return 269
}

func rawMsg(trap uintptr, fd int, msg unsafe.Pointer, a3, a4 uintptr) (int, error) {
	count, _, errno := syscall.Syscall6(trap, uintptr(fd), uintptr(msg), a3, a4, 0, 0)
	if errno != 0 {
		return 0, errno
	}
	return int(count), nil
}

// rawReadable waits until a socket has a datagram to read.
func rawReadable(s *softStep, what string, fd int) bool {
	fds := []linuxPollFd{{Fd: int32(fd), Events: linuxPollIn}}
	found, err := linuxPoll(fds, 5000)
	if !s.do("ppoll before "+what, err) {
		return false
	}
	if found != 1 {
		s.do(what, fmt.Errorf("no datagram arrived"))
		return false
	}
	return true
}

func checkRawMsg() {
	s := &softStep{name: "rawmsg", soft: cosmoHostOS() == "windows"}
	checkRawDatagrams(s)
	checkRawRights(s)
	s.finish("sendmsg, recvmsg, sendmmsg and recvmmsg take a Linux address and Linux control records")
}

// checkRawDatagrams sends datagrams to a Linux sockaddr_in and reads the
// sender's address back as one.
func checkRawDatagrams(s *softStep) {
	loopback := [4]byte{127, 0, 0, 1}
	receiver, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM, 0)
	if !s.do("socket", err) {
		return
	}
	defer syscall.Close(receiver)
	if !s.do("bind", syscall.Bind(receiver, &syscall.SockaddrInet4{Addr: loopback})) {
		return
	}
	bound, err := syscall.Getsockname(receiver)
	if !s.do("getsockname", err) {
		return
	}
	port := bound.(*syscall.SockaddrInet4).Port
	sender, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM, 0)
	if !s.do("socket", err) {
		return
	}
	defer syscall.Close(sender)

	// A Linux sockaddr_in: the family in a couple of bytes, then the port in network order.
	to := syscall.RawSockaddrInet4{Family: syscall.AF_INET, Addr: loopback}
	wire := (*[2]byte)(unsafe.Pointer(&to.Port))
	wire[0], wire[1] = byte(port>>8), byte(port)
	name, nameLen := (*byte)(unsafe.Pointer(&to)), uint32(syscall.SizeofSockaddrInet4)

	payload := []byte("raw-one")
	out := syscall.Iovec{Base: &payload[0]}
	out.SetLen(len(payload))
	msg := syscall.Msghdr{Name: name, Namelen: nameLen, Iov: &out, Iovlen: 1}
	sent, err := rawMsg(syscall.SYS_SENDMSG, sender, unsafe.Pointer(&msg), syscall.MSG_NOSIGNAL|syscall.MSG_DONTWAIT, 0)
	if s.do("sendmsg to an address", err) && sent != len(payload) {
		s.do("sendmsg to an address", fmt.Errorf("sent %d bytes, want %d", sent, len(payload)))
	}
	if rawReadable(s, "recvmsg", receiver) {
		var from syscall.RawSockaddrInet4
		buf := make([]byte, 64)
		in := syscall.Iovec{Base: &buf[0]}
		in.SetLen(len(buf))
		got := syscall.Msghdr{Name: (*byte)(unsafe.Pointer(&from)), Namelen: nameLen, Iov: &in, Iovlen: 1}
		count, err := rawMsg(syscall.SYS_RECVMSG, receiver, unsafe.Pointer(&got), 0, 0)
		if s.do("recvmsg", err) && (string(buf[:count]) != "raw-one" || from.Family != syscall.AF_INET || from.Addr != loopback) {
			s.do("recvmsg", fmt.Errorf("read %q from family %d address %v, want %q from family %d address %v",
				buf[:count], from.Family, from.Addr, "raw-one", syscall.AF_INET, loopback))
		}
	}

	texts := []string{"batch-a", "batch-bb", "batch-ccc"}
	var outgoing [3]rawMmsghdr
	var outIov [3]syscall.Iovec
	payloads := make([][]byte, len(texts))
	for idx, text := range texts {
		payloads[idx] = []byte(text)
		outIov[idx].Base = &payloads[idx][0]
		outIov[idx].SetLen(len(text))
		outgoing[idx].Hdr = syscall.Msghdr{Name: name, Namelen: nameLen, Iov: &outIov[idx], Iovlen: 1}
	}
	count, err := rawMsg(rawSendmmsg(), sender, unsafe.Pointer(&outgoing[0]), uintptr(len(outgoing)), 0)
	if !s.do("sendmmsg", err) {
		return
	}
	if count != len(texts) {
		s.do("sendmmsg", fmt.Errorf("sent %d messages, want %d", count, len(texts)))
		return
	}
	for idx, text := range texts {
		if int(outgoing[idx].Len) != len(text) {
			s.do("sendmmsg", fmt.Errorf("message %d reports %d bytes, want %d", idx, outgoing[idx].Len, len(text)))
		}
	}
	var incoming [4]rawMmsghdr
	var inIov [4]syscall.Iovec
	var bufs [4][64]byte
	var froms [4]syscall.RawSockaddrInet4
	for idx := range incoming {
		inIov[idx].Base = &bufs[idx][0]
		inIov[idx].SetLen(len(bufs[idx]))
		incoming[idx].Hdr = syscall.Msghdr{Name: (*byte)(unsafe.Pointer(&froms[idx])), Namelen: nameLen, Iov: &inIov[idx], Iovlen: 1}
	}
	// The vector has one more entry than there are datagrams, so
	// MSG_WAITFORONE must stop at the last one. A host can hand the
	// datagrams over one at a time, so a call can return a part of them.
	for read := 0; read < len(texts); read += count {
		if !rawReadable(s, "recvmmsg", receiver) {
			return
		}
		count, err = rawMsg(syscall.SYS_RECVMMSG, receiver, unsafe.Pointer(&incoming[read]), uintptr(len(incoming)-read), rawMsgWaitForOne)
		if !s.do("recvmmsg", err) {
			return
		}
		if count < 1 || count > len(texts)-read {
			s.do("recvmmsg", fmt.Errorf("read %d messages with %d sent and not read", count, len(texts)-read))
			return
		}
	}
	for idx, text := range texts {
		if got := string(bufs[idx][:incoming[idx].Len]); got != text || froms[idx].Family != syscall.AF_INET {
			s.do("recvmmsg", fmt.Errorf("message %d is %q from family %d, want %q from family %d",
				idx, got, froms[idx].Family, text, syscall.AF_INET))
		}
	}
	// Nothing is left: a receive that must not wait says so, and does not refuse its flag.
	if _, err := rawMsg(syscall.SYS_RECVMSG, receiver, unsafe.Pointer(&incoming[0]), syscall.MSG_DONTWAIT, 0); err != syscall.EAGAIN {
		s.do("recvmsg with MSG_DONTWAIT and no datagram", fmt.Errorf("%v, want EAGAIN", err))
	}
}

// checkRawRights passes a descriptor over a unix socket in a Linux
// SCM_RIGHTS record and reads it back as one.
func checkRawRights(s *softStep) {
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if !s.do("socketpair", err) {
		return
	}
	defer syscall.Close(pair[0])
	defer syscall.Close(pair[1])
	null, err := os.Open(os.DevNull)
	if !s.do("open the null device", err) {
		return
	}
	defer null.Close()

	rights := syscall.UnixRights(int(null.Fd()))
	one := []byte("f")
	out := syscall.Iovec{Base: &one[0]}
	out.SetLen(1)
	msg := syscall.Msghdr{Iov: &out, Iovlen: 1, Control: &rights[0]}
	msg.SetControllen(len(rights))
	if _, err := rawMsg(syscall.SYS_SENDMSG, pair[0], unsafe.Pointer(&msg), 0, 0); !s.do("sendmsg with a descriptor", err) {
		return
	}

	var byteIn [1]byte
	in := syscall.Iovec{Base: &byteIn[0]}
	in.SetLen(1)
	control := make([]byte, syscall.CmsgSpace(4))
	got := syscall.Msghdr{Iov: &in, Iovlen: 1, Control: &control[0]}
	got.SetControllen(len(control))
	if _, err := rawMsg(syscall.SYS_RECVMSG, pair[1], unsafe.Pointer(&got), 0, 0); !s.do("recvmsg with a descriptor", err) {
		return
	}
	records, err := syscall.ParseSocketControlMessage(control[:got.Controllen])
	if !s.do("parse the control records", err) {
		return
	}
	if len(records) != 1 {
		s.do("recvmsg with a descriptor", fmt.Errorf("got %d control records, want 1", len(records)))
		return
	}
	passed, err := syscall.ParseUnixRights(&records[0])
	if !s.do("parse the SCM_RIGHTS record", err) {
		return
	}
	if len(passed) != 1 {
		s.do("recvmsg with a descriptor", fmt.Errorf("got %d descriptors, want 1", len(passed)))
		return
	}
	defer syscall.Close(passed[0])
	var want, have syscall.Stat_t
	if s.do("fstat the null device", syscall.Fstat(int(null.Fd()), &want)) && s.do("fstat the passed descriptor", syscall.Fstat(passed[0], &have)) &&
		want.Rdev != have.Rdev {
		s.do("recvmsg with a descriptor", fmt.Errorf("the passed descriptor is device %#x, want %#x", have.Rdev, want.Rdev))
	}
}
