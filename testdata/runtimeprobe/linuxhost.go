// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// The checks here read the host the way a program written for Linux does: a
// pty by its number under /dev/pts.

const (
	linuxTIOCGPTN   = 0x80045430
	linuxTIOCSPTLCK = 0x40045431
	linuxTIOCSWINSZ = 0x5414

	linuxPollIn   = 0x1
	linuxPollNval = 0x20
)

type linuxWinsize struct {
	Row, Col, Xpixel, Ypixel uint16
}

type linuxPollFd struct {
	Fd      int32
	Events  int16
	Revents int16
}

// openLinuxPty opens a pty the Linux way: unlock the master with
// TIOCSPTLCK, ask TIOCGPTN for its number, and open /dev/pts/<number>.
func openLinuxPty(s *softStep) (master, slave *os.File, ok bool) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if !s.do("open /dev/ptmx", err) {
		return nil, nil, false
	}
	unlock := int32(0)
	if !s.do("TIOCSPTLCK", syscall.Ioctl(int(master.Fd()), linuxTIOCSPTLCK, uintptr(unsafe.Pointer(&unlock)))) {
		master.Close()
		return nil, nil, false
	}
	var number uint32
	if !s.do("TIOCGPTN", syscall.Ioctl(int(master.Fd()), linuxTIOCGPTN, uintptr(unsafe.Pointer(&number)))) {
		master.Close()
		return nil, nil, false
	}
	name := "/dev/pts/" + strconv.Itoa(int(number))
	info, err := os.Stat(name)
	if !s.do("stat "+name, err) {
		master.Close()
		return nil, nil, false
	}
	if info.Mode()&os.ModeCharDevice == 0 {
		s.do("stat "+name, fmt.Errorf("mode %v is not a character device", info.Mode()))
	}
	slave, err = os.OpenFile(name, os.O_RDWR|syscall.O_NOCTTY, 0)
	if !s.do("open "+name, err) {
		master.Close()
		return nil, nil, false
	}
	return master, slave, true
}

// checkPtsLinux opens a pty by its Linux name and proves both ends are one
// terminal. A size set on the master reads back on the slave, and bytes
// written to the slave arrive at the master.
func checkPtsLinux() {
	s := &softStep{name: "ptslinux", soft: cosmoHostOS() == "windows"}
	master, slave, ok := openLinuxPty(s)
	if !ok {
		s.finish("")
		return
	}
	defer master.Close()
	defer slave.Close()

	want := linuxWinsize{Row: 17, Col: 91}
	if s.do("TIOCSWINSZ on the master", syscall.Ioctl(int(master.Fd()), linuxTIOCSWINSZ, uintptr(unsafe.Pointer(&want)))) {
		var got linuxWinsize
		if s.do("TIOCGWINSZ on the slave", syscall.Ioctl(int(slave.Fd()), linuxTIOCGWINSZ, uintptr(unsafe.Pointer(&got)))) && got != want {
			s.do("window size", fmt.Errorf("the slave reads %+v after the master set %+v", got, want))
		}
	}

	if _, err := slave.Write([]byte("ping\n")); !s.do("write to the slave", err) {
		s.finish("")
		return
	}
	buf := make([]byte, 64)
	count, err := syscall.Read(int(master.Fd()), buf)
	if s.do("read from the master", err) && !bytes.Contains(buf[:max(count, 0)], []byte("ping")) {
		s.do("pty data", fmt.Errorf("the master read %q, want the slave's ping", buf[:max(count, 0)]))
	}
	s.finish("a pty opened as /dev/pts/N carries a size and bytes between its ends")
}

// linuxPoll waits for millis at most. A signal ends a ppoll with EINTR on every
// host, and no host starts the call again, so this waits for the time left.
func linuxPoll(fds []linuxPollFd, millis int) (int, error) {
	deadline := time.Now().Add(time.Duration(millis) * time.Millisecond)
	for {
		timeout := syscall.NsecToTimespec(int64(max(time.Until(deadline), 0)))
		found, _, errno := syscall.Syscall6(syscall.SYS_PPOLL, uintptr(unsafe.Pointer(&fds[0])), uintptr(len(fds)),
			uintptr(unsafe.Pointer(&timeout)), 0, 0, 0)
		if errno == syscall.EINTR {
			continue
		}
		if errno != 0 {
			return 0, errno
		}
		return int(found), nil
	}
}

// checkPpoll waits on a terminal and a pipe in one ppoll. This is how a
// terminal program waits for a key and for its own wake-up. Apple's poll does
// not watch a terminal, so this is the case the macOS emulation exists for.
func checkPpoll() {
	s := &softStep{name: "ppoll", soft: cosmoHostOS() == "windows"}
	master, slave, ok := openLinuxPty(s)
	if !ok {
		s.finish("")
		return
	}
	defer master.Close()
	defer slave.Close()
	reader, writer, err := os.Pipe()
	if !s.do("pipe", err) {
		s.finish("")
		return
	}
	defer reader.Close()
	defer writer.Close()

	fds := []linuxPollFd{{Fd: int32(slave.Fd()), Events: linuxPollIn}, {Fd: int32(reader.Fd()), Events: linuxPollIn}}
	found, err := linuxPoll(fds, 20)
	if s.do("ppoll with nothing to read", err) && found != 0 {
		s.do("ppoll with nothing to read", fmt.Errorf("found %d ready, events %+v", found, fds))
	}

	// A line typed at the master is input on the slave.
	if _, err := master.Write([]byte("key\n")); s.do("write to the master", err) {
		found, err = linuxPoll(fds, 2000)
		if s.do("ppoll on a terminal", err) && (found != 1 || fds[0].Revents&linuxPollIn == 0 || fds[1].Revents != 0) {
			s.do("ppoll on a terminal", fmt.Errorf("found %d ready, events %+v, want the terminal alone", found, fds))
		}
	}
	if _, err := writer.Write([]byte("w")); s.do("write to the pipe", err) {
		found, err = linuxPoll(fds, 2000)
		if s.do("ppoll on a terminal and a pipe", err) && (found != 2 || fds[1].Revents&linuxPollIn == 0) {
			s.do("ppoll on a terminal and a pipe", fmt.Errorf("found %d ready, events %+v, want both", found, fds))
		}
	}

	spare, err := os.Open(os.DevNull)
	if s.do("open the null device", err) {
		gone := int32(spare.Fd())
		spare.Close()
		closed := []linuxPollFd{{Fd: gone, Events: linuxPollIn}}
		found, err = linuxPoll(closed, 0)
		if s.do("ppoll on a closed descriptor", err) && (found != 1 || closed[0].Revents != linuxPollNval) {
			s.do("ppoll on a closed descriptor", fmt.Errorf("found %d, events %+v, want POLLNVAL", found, closed))
		}
	}
	s.finish("ppoll waits on a terminal and a pipe together")
}

// unixMessage is larger than the send buffer macOS gives a unix socket and well inside the Linux gives it.
const unixMessage = 64 << 10

// checkUnixBuffer sends one message over a unix stream socket in one write,
// on a socket that does not block. Linux takes it whole. macOS gives such a
// socket a far smaller buffer and returns a short count. A caller that
// sends a request in one sendmsg does not expect that. The emulation gives
// the socket Linux's size.
func checkUnixBuffer() {
	s := &softStep{name: "unixbuf", soft: cosmoHostOS() == "windows"}
	message := make([]byte, unixMessage)

	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_NONBLOCK, 0)
	if s.do("socketpair", err) {
		sent, err := syscall.Write(pair[0], message)
		if s.do("write to a socket pair", err) && sent != len(message) {
			s.do("write to a socket pair", fmt.Errorf("one write took %d of %d bytes", sent, len(message)))
		}
		syscall.Close(pair[0])
		syscall.Close(pair[1])
	}

	// A socket that accept returns, and the socket that connected to it.
	dir, err := os.MkdirTemp("", "rp-unixbuf")
	if !s.do("mkdtemp", err) {
		s.finish("")
		return
	}
	defer os.RemoveAll(dir)
	listener, err := net.Listen("unix", filepath.Join(dir, "s"))
	if !s.do("listen", err) {
		s.finish("")
		return
	}
	defer listener.Close()
	client, err := net.Dial("unix", listener.Addr().String())
	if !s.do("dial", err) {
		s.finish("")
		return
	}
	defer client.Close()
	server, err := listener.Accept()
	if !s.do("accept", err) {
		s.finish("")
		return
	}
	defer server.Close()
	for _, end := range []struct {
		name string
		conn net.Conn
	}{{"the connecting socket", client}, {"the accepted socket", server}} {
		raw, err := end.conn.(*net.UnixConn).SyscallConn()
		if !s.do("raw connection of "+end.name, err) {
			continue
		}
		sent, failure := 0, error(nil)
		err = raw.Write(func(fd uintptr) bool {
			sent, failure = syscall.Write(int(fd), message)
			return true
		})
		if s.do("write on "+end.name, err) && s.do("write on "+end.name, failure) && sent != len(message) {
			s.do("write on "+end.name, fmt.Errorf("one write took %d of %d bytes", sent, len(message)))
		}
	}
	s.finish(fmt.Sprintf("a unix stream socket takes %d bytes in one write", unixMessage))
}

const (
	linuxTCSBRK   = 0x5409
	linuxTCXONC   = 0x540a
	linuxTCFLSH   = 0x540b
	linuxTIOCEXCL = 0x540c
	linuxTIOCNXCL = 0x540d
	linuxTIOCOUTQ = 0x5411
	linuxFIONREAD = 0x541b
	linuxTIOCPKT  = 0x5420
	linuxFIONBIO  = 0x5421
	linuxFIONCLEX = 0x5450
	linuxFIOCLEX  = 0x5451

	linuxTCIOFLUSH = 2

	ttySetDiscipline  = 0x5423     // TIOCSETD
	ttyGetDiscipline  = 0x5424     // TIOCGETD
	ttySessionRequest = 0x5429     // TIOCGSID
	ptySignalRequest  = 0x40045436 // TIOCSIG
	ptyPeerRequest    = 0x5441     // TIOCGPTPEER
	linuxTCOOFF       = 0
	linuxTCOON        = 1
)

// fdFlags reads one set of descriptor flags with fcntl.
func fdFlags(fd int, command uintptr) (uintptr, error) {
	flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), command, 0)
	if errno != 0 {
		return 0, errno
	}
	return flags, nil
}

// checkTtyControl uses the terminal requests that Linux and Apple number
// apart: drain, flow control, exclusive mode, packet mode and flush. It also
// sets the descriptor flags that Linux takes as ioctl requests.
func checkTtyControl() {
	s := &softStep{name: "ttyctl", soft: cosmoHostOS() == "windows"}
	master, slave, ok := openLinuxPty(s)
	if !ok {
		s.finish("")
		return
	}
	defer master.Close()
	defer slave.Close()
	mfd, sfd := int(master.Fd()), int(slave.Fd())

	// The drain comes first. Nothing reads the master here, and a drain waits for output to leave.
	s.do("TCSBRK drain", syscall.Ioctl(sfd, linuxTCSBRK, 1))
	queued := int32(-1)
	if s.do("TIOCOUTQ", syscall.Ioctl(sfd, linuxTIOCOUTQ, uintptr(unsafe.Pointer(&queued)))) && queued != 0 {
		s.do("TIOCOUTQ", fmt.Errorf("an idle terminal reports %d bytes of output", queued))
	}
	s.do("TCXONC stop", syscall.Ioctl(sfd, linuxTCXONC, linuxTCOOFF))
	s.do("TCXONC start", syscall.Ioctl(sfd, linuxTCXONC, linuxTCOON))
	s.do("TIOCEXCL", syscall.Ioctl(sfd, linuxTIOCEXCL, 0))
	s.do("TIOCNXCL", syscall.Ioctl(sfd, linuxTIOCNXCL, 0))
	on, off := int32(1), int32(0)
	s.do("TIOCPKT on", syscall.Ioctl(mfd, linuxTIOCPKT, uintptr(unsafe.Pointer(&on))))
	s.do("TIOCPKT off", syscall.Ioctl(mfd, linuxTIOCPKT, uintptr(unsafe.Pointer(&off))))
	if err := syscall.Ioctl(sfd, linuxTCFLSH, 3); err != syscall.EINVAL {
		s.do("TCFLSH of no queue", fmt.Errorf("got %v, want EINVAL", err))
	}

	discipline := int32(-1)
	if s.do("TIOCGETD", syscall.Ioctl(sfd, ttyGetDiscipline, uintptr(unsafe.Pointer(&discipline)))) && discipline != 0 {
		s.do("TIOCGETD", fmt.Errorf("a new terminal has discipline %d, want the terminal discipline 0", discipline))
	}
	s.do("TIOCSETD", syscall.Ioctl(sfd, ttySetDiscipline, uintptr(unsafe.Pointer(&off))))

	// No process has this pty as its terminal, so the signal reaches nobody.
	s.do("TIOCSIG", syscall.Ioctl(mfd, ptySignalRequest, uintptr(syscall.SIGINT)))
	if err := syscall.Ioctl(mfd, ptySignalRequest, uintptr(syscall.SIGKILL)); err != syscall.EINVAL {
		s.do("TIOCSIG with SIGKILL", fmt.Errorf("got %v, want EINVAL", err))
	}
	peer, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(mfd), ptyPeerRequest, uintptr(syscall.O_RDWR|syscall.O_NOCTTY))
	if errno != 0 {
		s.do("TIOCGPTPEER", errno)
	} else {
		var peerStat, slaveStat syscall.Stat_t
		if s.do("fstat the peer", syscall.Fstat(int(peer), &peerStat)) && s.do("fstat the slave", syscall.Fstat(sfd, &slaveStat)) &&
			peerStat.Rdev != slaveStat.Rdev {
			s.do("TIOCGPTPEER", fmt.Errorf("the peer is device %#x and the slave is device %#x", peerStat.Rdev, slaveStat.Rdev))
		}
		syscall.Close(int(peer))
	}

	// A line typed at the master waits at the slave until a flush drops it.
	// The flush names both queues, so it drops the echo of the line too.
	if _, err := master.Write([]byte("typed\n")); s.do("write to the master", err) {
		fds := []linuxPollFd{{Fd: int32(sfd), Events: linuxPollIn}}
		found, err := linuxPoll(fds, 5000)
		if s.do("ppoll on the slave", err) && found != 1 {
			s.do("ppoll on the slave", fmt.Errorf("the typed line did not arrive"))
		}
		if s.do("TCFLSH", syscall.Ioctl(sfd, linuxTCFLSH, linuxTCIOFLUSH)) {
			waiting := int32(-1)
			if s.do("FIONREAD", syscall.Ioctl(sfd, linuxFIONREAD, uintptr(unsafe.Pointer(&waiting)))) && waiting != 0 {
				s.do("TCFLSH", fmt.Errorf("%d bytes of input stay after the flush", waiting))
			}
		}
	}

	var pipe [2]int
	if s.do("pipe", syscall.Pipe(pipe[:])) {
		defer syscall.Close(pipe[0])
		defer syscall.Close(pipe[1])
		for _, step := range []struct {
			name    string
			request int
			arg     *int32
			command uintptr
			bit     uintptr
			set     bool
		}{
			{"FIOCLEX", linuxFIOCLEX, nil, syscall.F_GETFD, syscall.FD_CLOEXEC, true},
			{"FIONCLEX", linuxFIONCLEX, nil, syscall.F_GETFD, syscall.FD_CLOEXEC, false},
			{"FIONBIO on", linuxFIONBIO, &on, syscall.F_GETFL, syscall.O_NONBLOCK, true},
			{"FIONBIO off", linuxFIONBIO, &off, syscall.F_GETFL, syscall.O_NONBLOCK, false},
		} {
			if !s.do(step.name, syscall.Ioctl(pipe[0], step.request, uintptr(unsafe.Pointer(step.arg)))) {
				continue
			}
			flags, err := fdFlags(pipe[0], step.command)
			if s.do(step.name+" read back", err) && (flags&step.bit != 0) != step.set {
				s.do(step.name, fmt.Errorf("the flags read %#x afterwards", flags))
			}
		}
	}
	s.finish("a pty drains, stops, flushes and takes packet mode by its Linux requests")
}

// ttySessionMarker starts the line the ttysid child prints.
const ttySessionMarker = "ttysid"

// ttySessionChild is the RUNTIMEPROBE_CHILD=ttysid mode. Its standard input
// is its controlling terminal. It prints the session TIOCGSID answers for
// that terminal, and the session getsid answers for the process.
func ttySessionChild() {
	terminal := int32(-1)
	if err := syscall.Ioctl(0, ttySessionRequest, uintptr(unsafe.Pointer(&terminal))); err != nil {
		fmt.Println(ttySessionMarker, "TIOCGSID:", err)
		return
	}
	process, _, errno := syscall.Syscall(syscall.SYS_GETSID, 0, 0, 0)
	if errno != 0 {
		fmt.Println(ttySessionMarker, "getsid:", errno)
		return
	}
	fmt.Println(ttySessionMarker, terminal, int(process))
}

// checkLinuxCalls makes the calls a program written for Linux makes about
// its session and its mapped memory: getsid, TIOCGSID, msync, mlock, munlock.
func checkLinuxCalls() {
	s := &softStep{name: "linuxcalls", soft: cosmoHostOS() == "windows"}

	own, _, errno := syscall.Syscall(syscall.SYS_GETSID, 0, 0, 0)
	if errno != 0 {
		s.do("getsid", errno)
	} else if byPid, _, errno := syscall.Syscall(syscall.SYS_GETSID, uintptr(os.Getpid()), 0, 0); errno != 0 || byPid != own {
		s.do("getsid by pid", fmt.Errorf("got %d, %v, want %d", int(byPid), errno, int(own)))
	}

	checkTtySession(s)
	checkMappedFile(s)
	s.finish("getsid, TIOCGSID, msync, mlock and munlock answer as they do on Linux")
}

// checkTtySession starts a child as the leader of a new session on a pty.
// The terminal's session and the child's session must then be one number.
func checkTtySession(s *softStep) {
	master, slave, ok := openLinuxPty(s)
	if !ok {
		return
	}
	defer master.Close()
	defer slave.Close()
	cmd, _, bad := selfCommand(s.name, ttySessionMarker)
	if bad {
		s.bad = true
		return
	}
	var stdout strings.Builder
	cmd.Stdin = slave
	cmd.Stdout = &stdout
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if !s.do("start a child on the pty", cmd.Start()) {
		return
	}
	failure, completed := waitBounded(s.name, cmd)
	if !completed {
		s.bad = true
		return
	}
	if !s.do("the child on the pty", failure) {
		return
	}
	fields := strings.Fields(stdout.String())
	if len(fields) != 3 || fields[0] != ttySessionMarker || fields[1] != fields[2] || fields[1] == "0" {
		s.do("TIOCGSID", fmt.Errorf("the child printed %q, want the marker and one session twice", stdout.String()))
	}
}

// checkMappedFile writes through a shared mapping and reads the file back
// after msync. It locks and unlocks the same page.
func checkMappedFile(s *softStep) {
	file, err := os.CreateTemp("", "rp-msync")
	if !s.do("create a file to map", err) {
		return
	}
	defer os.Remove(file.Name())
	defer file.Close()
	size := os.Getpagesize()
	if !s.do("ftruncate", file.Truncate(int64(size))) {
		return
	}
	mapped, err := syscall.Mmap(int(file.Fd()), 0, size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if !s.do("mmap", err) {
		return
	}
	defer syscall.Munmap(mapped)
	address, length := uintptr(unsafe.Pointer(&mapped[0])), uintptr(size)
	copy(mapped, "synced")

	for _, call := range []struct {
		name  string
		trap  uintptr
		flags uintptr
	}{
		{"mlock", syscall.SYS_MLOCK, 0},
		{"msync MS_SYNC", syscall.SYS_MSYNC, 0x4},
		{"msync MS_ASYNC", syscall.SYS_MSYNC, 0x1},
		{"munlock", syscall.SYS_MUNLOCK, 0},
	} {
		if _, _, errno := syscall.Syscall(call.trap, address, length, call.flags); errno != 0 {
			s.do(call.name, errno)
		}
	}
	if _, _, errno := syscall.Syscall(syscall.SYS_MSYNC, address, length, 0x10); errno != syscall.EINVAL {
		s.do("msync with a flag Linux does not define", fmt.Errorf("got %v, want EINVAL", errno))
	}
	content, err := os.ReadFile(file.Name())
	if s.do("read the file back", err) && !bytes.HasPrefix(content, []byte("synced")) {
		s.do("msync", fmt.Errorf("the file starts %q after the mapping wrote %q", content[:min(len(content), 6)], "synced"))
	}
}

// checkFileCalls makes the file and memory calls a storage program written
// for Linux makes: fallocate, pwritev, preadv and mincore.
func checkFileCalls() {
	s := &softStep{name: "filecalls", soft: cosmoHostOS() == "windows"}
	file, err := os.CreateTemp("", "rp-filecalls")
	if !s.do("create a file", err) {
		s.finish("")
		return
	}
	defer os.Remove(file.Name())
	defer file.Close()
	fd := uintptr(file.Fd())

	const chunk = 1 << 20
	fileSize := func(what string) int64 {
		var stat syscall.Stat_t
		if !s.do("fstat after "+what, syscall.Fstat(int(fd), &stat)) {
			return -1
		}
		return stat.Size
	}
	if _, _, errno := syscall.Syscall6(syscall.SYS_FALLOCATE, fd, 0, 0, chunk, 0, 0); errno != 0 {
		s.do("fallocate", errno)
	} else if size := fileSize("fallocate"); size != chunk {
		s.do("fallocate", fmt.Errorf("the file is %d bytes long, want %d", size, chunk))
	}
	// FALLOC_FL_KEEP_SIZE reserves the space and leaves the length.
	if _, _, errno := syscall.Syscall6(syscall.SYS_FALLOCATE, fd, 1, 0, 2*chunk, 0, 0); errno != 0 {
		s.do("fallocate that keeps the size", errno)
	} else if size := fileSize("fallocate that keeps the size"); size != chunk {
		s.do("fallocate that keeps the size", fmt.Errorf("the file is %d bytes long, want %d", size, chunk))
	}
	if _, _, errno := syscall.Syscall6(syscall.SYS_FALLOCATE, fd, 0, 0, 0, 0, 0); errno != syscall.EINVAL {
		s.do("fallocate of no bytes", fmt.Errorf("got %v, want EINVAL", errno))
	}

	// Buffers go out in one pwritev at an offset and come back in one preadv.
	const offset = 4096
	first, second := []byte("vectored-"), []byte("write")
	out := []syscall.Iovec{{Base: &first[0]}, {Base: &second[0]}}
	out[0].SetLen(len(first))
	out[1].SetLen(len(second))
	total := len(first) + len(second)
	wrote, _, errno := syscall.Syscall6(syscall.SYS_PWRITEV, fd, uintptr(unsafe.Pointer(&out[0])), 2, offset, 0, 0)
	if errno != 0 {
		s.do("pwritev", errno)
	} else if int(wrote) != total {
		s.do("pwritev", fmt.Errorf("wrote %d bytes, want %d", int(wrote), total))
	}
	head, tail := make([]byte, 4), make([]byte, total-4)
	in := []syscall.Iovec{{Base: &head[0]}, {Base: &tail[0]}}
	in[0].SetLen(len(head))
	in[1].SetLen(len(tail))
	read, _, errno := syscall.Syscall6(syscall.SYS_PREADV, fd, uintptr(unsafe.Pointer(&in[0])), 2, offset, 0, 0)
	if errno != 0 {
		s.do("preadv", errno)
	} else if got := string(head) + string(tail); int(read) != total || got != "vectored-write" {
		s.do("preadv", fmt.Errorf("read %d bytes %q, want %q", int(read), got, "vectored-write"))
	}

	// A page this process has written is in memory.
	page := os.Getpagesize()
	mapped, err := syscall.Mmap(-1, 0, page, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if s.do("mmap", err) {
		mapped[0] = 1
		var resident [1]byte
		if _, _, errno := syscall.Syscall(syscall.SYS_MINCORE, uintptr(unsafe.Pointer(&mapped[0])), uintptr(page),
			uintptr(unsafe.Pointer(&resident[0]))); errno != 0 {
			s.do("mincore", errno)
		} else if resident[0]&1 == 0 {
			s.do("mincore", fmt.Errorf("a page that was just written is reported as not in memory"))
		}
		syscall.Munmap(mapped)
	}
	s.finish("fallocate, pwritev, preadv and mincore answer as they do on Linux")
}

// procFields reads a /proc file and splits it into fields.
func procFields(s *softStep, path string) []string {
	data, err := os.ReadFile(path)
	if !s.do("read "+path, err) {
		return nil
	}
	return strings.Fields(string(data))
}

// procKeyed reads a /proc file of "Key: value" lines.
func procKeyed(s *softStep, path string) map[string]string {
	data, err := os.ReadFile(path)
	if !s.do("read "+path, err) {
		return nil
	}
	keyed := make(map[string]string)
	for _, line := range strings.Split(string(data), "\n") {
		if key, value, found := strings.Cut(line, ":"); found {
			keyed[key] = strings.TrimSpace(value)
		}
	}
	return keyed
}

// checkProcfs reads the /proc files a program written for Linux reads, and
// holds each against a number this process knows another way.
func checkProcfs() {
	s := &softStep{name: "procfs", soft: cosmoHostOS() == "windows"}
	pid := strconv.Itoa(os.Getpid())

	// The process's own files.
	if comm, err := os.ReadFile("/proc/self/comm"); s.do("read /proc/self/comm", err) {
		if name := strings.TrimSuffix(string(comm), "\n"); name == "" || len(name) > 15 || name == string(comm) {
			s.do("/proc/self/comm", fmt.Errorf("%q is not a name of at most fifteen bytes and a newline", comm))
		}
	}
	if stat := procFields(s, "/proc/self/stat"); stat != nil {
		// The name can hold a space, so the fields after it are counted from the end.
		if len(stat) < 52 || stat[0] != pid || stat[len(stat)-49] != strconv.Itoa(os.Getppid()) {
			s.do("/proc/self/stat", fmt.Errorf("pid %s and parent %d are not in %q", pid, os.Getppid(), stat))
		}
	}
	if status := procKeyed(s, "/proc/self/status"); status != nil {
		if status["Pid"] != pid || status["PPid"] != strconv.Itoa(os.Getppid()) || status["Name"] == "" {
			s.do("/proc/self/status", fmt.Errorf("pid %s is not in %v", pid, status))
		}
		if ids := strings.Fields(status["Uid"]); len(ids) != 4 || ids[0] != strconv.Itoa(os.Getuid()) || ids[1] != strconv.Itoa(os.Geteuid()) {
			s.do("/proc/self/status", fmt.Errorf("Uid is %q, and this process runs as %d and %d", status["Uid"], os.Getuid(), os.Geteuid()))
		}
		if ids := strings.Fields(status["Gid"]); len(ids) != 4 || ids[0] != strconv.Itoa(os.Getgid()) {
			s.do("/proc/self/status", fmt.Errorf("Gid is %q, and this process runs as %d", status["Gid"], os.Getgid()))
		}
		if rss, _ := strconv.Atoi(strings.TrimSuffix(status["VmRSS"], " kB")); rss <= 0 {
			s.do("/proc/self/status", fmt.Errorf("VmRSS is %q, want this process's memory", status["VmRSS"]))
		}
	}
	if cmdline, err := os.ReadFile("/proc/self/cmdline"); s.do("read /proc/self/cmdline", err) {
		args := strings.Split(strings.TrimSuffix(string(cmdline), "\x00"), "\x00")
		if len(os.Args) > 1 && !slices.Contains(args, os.Args[1]) {
			s.do("/proc/self/cmdline", fmt.Errorf("%q does not hold the argument %q", args, os.Args[1]))
		}
	}
	if wd, err := os.Getwd(); s.do("getwd", err) {
		real, _ := filepath.EvalSymlinks(wd)
		if cwd, err := os.Readlink("/proc/self/cwd"); s.do("readlink /proc/self/cwd", err) && cwd != real && cwd != wd {
			s.do("/proc/self/cwd", fmt.Errorf("names %q, and the working directory is %q", cwd, real))
		}
	}
	if own, err := os.Readlink("/proc/self"); s.do("readlink /proc/self", err) && own != pid {
		s.do("/proc/self", fmt.Errorf("names %q, want %s", own, pid))
	}
	if info, err := os.Stat("/proc/self"); s.do("stat /proc/self", err) && !info.IsDir() {
		s.do("/proc/self", fmt.Errorf("mode %v is not a directory", info.Mode()))
	}
	if _, err := os.Stat("/proc/999999999"); !os.IsNotExist(err) {
		s.do("stat of a pid no process has", fmt.Errorf("got %v, want a missing file", err))
	}
	if comm, err := os.ReadFile("/proc/" + strconv.Itoa(os.Getppid()) + "/comm"); s.do("read the parent's comm", err) && len(comm) < 2 {
		s.do("the parent's comm", fmt.Errorf("%q names nothing", comm))
	}

	// Pid 1 belongs to another user on most hosts. Who it is stays readable.
	if first := procKeyed(s, "/proc/1/status"); first != nil {
		if first["Pid"] != "1" || first["Name"] == "" || len(strings.Fields(first["Uid"])) != 4 {
			s.do("/proc/1/status", fmt.Errorf("%v does not say who pid 1 is", first))
		}
	}
	if stat := procFields(s, "/proc/1/stat"); stat != nil && (len(stat) < 52 || stat[0] != "1") {
		s.do("/proc/1/stat", fmt.Errorf("%q is not the stat line of pid 1", stat))
	}

	// An open file is a link under fd.
	if file, err := os.CreateTemp("", "rp-procfs"); s.do("create a file", err) {
		real, _ := filepath.EvalSymlinks(file.Name())
		link := "/proc/self/fd/" + strconv.Itoa(int(file.Fd()))
		if target, err := os.Readlink(link); s.do("readlink "+link, err) && target != real && target != file.Name() {
			s.do(link, fmt.Errorf("names %q, and the file is %q", target, real))
		}
		if entries, err := os.ReadDir("/proc/self/fd"); s.do("readdir /proc/self/fd", err) {
			if !slices.ContainsFunc(entries, func(entry os.DirEntry) bool { return entry.Name() == strconv.Itoa(int(file.Fd())) }) {
				s.do("/proc/self/fd", fmt.Errorf("%d entries, and the open file's descriptor is not one", len(entries)))
			}
		}
		file.Close()
		os.Remove(file.Name())
	}

	// The host's files.
	if entries, err := os.ReadDir("/proc"); s.do("readdir /proc", err) {
		names := make([]string, len(entries))
		for idx, entry := range entries {
			names[idx] = entry.Name()
		}
		for _, want := range []string{pid, "stat", "meminfo", "self"} {
			if !slices.Contains(names, want) {
				s.do("/proc", fmt.Errorf("%d entries, and %s is not one", len(names), want))
			}
		}
	}
	if stat, err := os.ReadFile("/proc/stat"); s.do("read /proc/stat", err) {
		lines := strings.Split(string(stat), "\n")
		total := strings.Fields(lines[0])
		if len(total) < 8 || total[0] != "cpu" || !strings.HasPrefix(lines[0], "cpu  ") {
			s.do("/proc/stat", fmt.Errorf("the first line is %q, want the summed cpu times", lines[0]))
		}
		processors, booted := 0, int64(0)
		for _, line := range lines[1:] {
			fields := strings.Fields(line)
			switch {
			case len(fields) > 4 && strings.HasPrefix(fields[0], "cpu"):
				processors++
			case len(fields) == 2 && fields[0] == "btime":
				booted, _ = strconv.ParseInt(fields[1], 10, 64)
			}
		}
		if processors < 1 {
			s.do("/proc/stat", fmt.Errorf("no line for a single processor in %q", stat))
		}
		if now := time.Now().Unix(); booted < 1000000000 || booted > now {
			s.do("/proc/stat", fmt.Errorf("btime is %d, want a time before now (%d)", booted, now))
		}
	}
	if memory := procKeyed(s, "/proc/meminfo"); memory != nil {
		kilobytes := func(key string) int {
			count, _ := strconv.Atoi(strings.TrimSuffix(memory[key], " kB"))
			return count
		}
		if total, available := kilobytes("MemTotal"), kilobytes("MemAvailable"); total <= 0 || available <= 0 || available > total {
			s.do("/proc/meminfo", fmt.Errorf("MemTotal %q and MemAvailable %q", memory["MemTotal"], memory["MemAvailable"]))
		}
		for _, key := range []string{"SwapTotal", "SwapFree"} {
			if _, found := memory[key]; !found {
				s.do("/proc/meminfo", fmt.Errorf("no %s line", key))
			}
		}
	}
	if load := procFields(s, "/proc/loadavg"); load != nil {
		if _, err := strconv.ParseFloat(load[0], 64); len(load) != 5 || err != nil {
			s.do("/proc/loadavg", fmt.Errorf("%q is not three averages, a task count and a pid", load))
		}
	}
	if uptime := procFields(s, "/proc/uptime"); uptime != nil {
		if up, _ := strconv.ParseFloat(uptime[0], 64); len(uptime) != 2 || up <= 0 {
			s.do("/proc/uptime", fmt.Errorf("%q is not a time since boot and an idle time", uptime))
		}
	}
	if table, err := os.ReadFile("/proc/net/dev"); s.do("read /proc/net/dev", err) {
		loopback := false
		for _, line := range strings.Split(string(table), "\n") {
			name, counts, found := strings.Cut(line, ":")
			if !found {
				continue
			}
			if len(strings.Fields(counts)) != 16 {
				s.do("/proc/net/dev", fmt.Errorf("the line of %s has not sixteen counts: %q", strings.TrimSpace(name), line))
			}
			if name = strings.TrimSpace(name); name == "lo" || name == "lo0" {
				loopback = true
			}
		}
		if !loopback {
			s.do("/proc/net/dev", fmt.Errorf("no loopback interface in %q", table))
		}
	}
	s.finish("the /proc files a Linux program reads are served")
}
