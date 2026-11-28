// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// How a syscall reads a /proc path this package serves: open, stat, readlink and a directory's entries.

package syscall

import (
	"sync"
	"sync/atomic"
	"unsafe"
)

// procPipeInline is the most a pipe takes before its reader starts.
const procPipeInline = 8192

// procOpen opens a node for reading and reports the descriptor.
func procOpen(node procNode, name string, flags int) (int, Errno) {
	if flags&O_ACCMODE != O_RDONLY {
		return -1, EACCES
	}
	switch node.kind {
	case procKindDir:
		return procOpenDir(node, name, flags)
	case procKindLink:
		if node.inside != nil {
			return procOpenDir(*node.inside, name, flags)
		}
		target, failure := node.link()
		if failure != 0 {
			return -1, failure
		}
		fd, err := Open(target, flags, 0)
		return fd, procErrno(err)
	}
	if flags&O_DIRECTORY != 0 {
		return -1, ENOTDIR
	}
	data, failure := node.read()
	if failure != 0 {
		return -1, failure
	}
	return procPipe(data, flags)
}

// procErrno is the Errno inside an error a syscall wrapper returned.
func procErrno(err error) Errno {
	if err == nil {
		return 0
	}
	if errno, ok := err.(Errno); ok {
		return errno
	}
	return EIO
}

// procPipe hands data over as the read end of a pipe. The reader sees the
// bytes and then the end of the file. A seek fails, so a reader that rewinds
// to sample again gets an error and never the bytes.
//
// Both ends are close-on-exec from the start, so a child that starts
// meanwhile cannot hold the write end open.
func procPipe(data []byte, flags int) (int, Errno) {
	var ends [2]int
	if err := Pipe2(ends[:], O_CLOEXEC); err != nil {
		return -1, procErrno(err)
	}
	reader, writer := ends[0], ends[1]
	if flags&O_CLOEXEC == 0 {
		if _, _, failure := hostSyscall6(SYS_FCNTL, uintptr(reader), F_SETFD, 0, 0, 0, 0); failure != 0 {
			Close(reader)
			Close(writer)
			return -1, failure
		}
	}
	if len(data) > procPipeInline {
		// The rest waits for the reader. A reader that closes early ends the write with EPIPE.
		go procPipeWrite(writer, data)
		return reader, 0
	}
	procPipeWrite(writer, data)
	return reader, 0
}

func procPipeWrite(writer int, data []byte) {
	for len(data) > 0 {
		count, err := Write(writer, data)
		if err == EINTR {
			continue
		}
		if err != nil || count <= 0 {
			break
		}
		data = data[count:]
	}
	Close(writer)
}

// procReadlink copies a link's target into buf. Like readlink, it cuts a target that does not fit.
func procReadlink(node procNode, buf []byte) (int, Errno) {
	if node.kind != procKindLink {
		return 0, EINVAL
	}
	target, failure := node.link()
	if failure != 0 {
		return 0, failure
	}
	return copy(buf, target), 0
}

// procStat describes a node. Linux reports no size for a /proc file, and neither does this.
func procStat(host procHost, node procNode, follow bool, stat *Stat_t) Errno {
	if stat == nil {
		return EFAULT
	}
	if node.kind == procKindLink && follow {
		if node.inside != nil {
			return procStat(host, *node.inside, false, stat)
		}
		target, failure := node.link()
		if failure != 0 {
			return failure
		}
		return procErrno(Stat(target, stat))
	}
	*stat = Stat_t{}
	switch node.kind {
	case procKindDir:
		stat.Mode = S_IFDIR | 0555
		stat.Nlink = 2
	case procKindLink:
		stat.Mode = S_IFLNK | 0777
		stat.Nlink = 1
	default:
		stat.Mode = S_IFREG | 0444
		stat.Nlink = 1
	}
	stat.Blksize = 1024
	sec, nsec := host.now()
	stamp := Timespec{Sec: sec, Nsec: nsec}
	stat.Atim, stat.Mtim, stat.Ctim = stamp, stamp, stamp
	return 0
}

// procDirState is one open /proc directory: its entries and how far a reader is.
type procDirState struct {
	node procNode
	// path is the directory's own path, which a path relative to the descriptor starts from.
	path  string
	names []string
	next  int
	// dev and ino name the descriptor that stands for the directory.
	dev, ino uint64
}

var procDirs struct {
	sync.Mutex
	open map[int]*procDirState
}

// procDirFds is the descriptors of procDirs, as a *[]int32 the nosplit trap reads.
var procDirFds unsafe.Pointer

// procDirPublish rebuilds procDirFds. The caller holds procDirs.
func procDirPublish() {
	if len(procDirs.open) == 0 {
		atomic.StorePointer(&procDirFds, nil)
		return
	}
	list := make([]int32, 0, len(procDirs.open))
	for fd := range procDirs.open {
		list = append(list, int32(fd))
	}
	atomic.StorePointer(&procDirFds, unsafe.Pointer(&list))
}

// procOpenDir opens a directory of /proc. No host file holds its entries. A
// descriptor of the null device stands for it, and procDirSyscall answers
// what a reader asks of that descriptor.
func procOpenDir(node procNode, name string, flags int) (int, Errno) {
	names, failure := node.names()
	if failure != 0 {
		return -1, failure
	}
	fd, err := Open("/dev/null", O_RDONLY|flags&O_CLOEXEC, 0)
	if err != nil {
		return -1, procErrno(err)
	}
	var stat Stat_t
	if err := Fstat(fd, &stat); err != nil {
		Close(fd)
		return -1, procErrno(err)
	}
	procDirs.Lock()
	if procDirs.open == nil {
		procDirs.open = make(map[int]*procDirState)
	}
	for len(name) > len(procRoot) && name[len(name)-1] == '/' {
		name = name[:len(name)-1]
	}
	procDirs.open[fd] = &procDirState{node: node, path: name, names: names, dev: stat.Dev, ino: stat.Ino}
	procDirPublish()
	procDirs.Unlock()
	return fd, 0
}

// procDirTrap reports whether a syscall works on an open /proc directory.
//
//go:nosplit
func procDirTrap(trap, fd uintptr) bool {
	switch trap {
	case SYS_GETDENTS64, SYS_FSTAT, SYS_LSEEK, SYS_CLOSE:
	default:
		return false
	}
	return procDirFd(fd)
}

// procDirFd reports whether fd stands for an open /proc directory.
//
//go:nosplit
func procDirFd(fd uintptr) bool {
	list := (*[]int32)(atomic.LoadPointer(&procDirFds))
	if list == nil {
		return false
	}
	for _, known := range *list {
		if uintptr(known) == fd {
			return true
		}
	}
	return false
}

// procDirSyscall serves a syscall on an open /proc directory. The buffer's
// address becomes a pointer here, where the stack cannot move.
//
//go:nosplit
func procDirSyscall(trap, fd, a2, a3 uintptr) (r1, r2 uintptr, err Errno, served bool) {
	if trap == SYS_GETDENTS64 || trap == SYS_FSTAT {
		return procDirInto(trap, int(fd), unsafe.Pointer(a2), int(a3))
	}
	return procDirPlain(trap, int(fd), int64(a2), int(a3))
}

// procDirLive finds the directory fd stands for. It forgets and reports nil
// for a descriptor that no longer names the null device this package opened.
func procDirLive(fd int) *procDirState {
	procDirs.Lock()
	state := procDirs.open[fd]
	procDirs.Unlock()
	if state == nil {
		return nil
	}
	var stat Stat_t
	_, _, failure := hostSyscall6(SYS_FSTAT, uintptr(fd), uintptr(unsafe.Pointer(&stat)), 0, 0, 0, 0)
	if failure != 0 || stat.Dev != state.dev || stat.Ino != state.ino {
		procDirForget(fd)
		return nil
	}
	return state
}

// procDirForget stops fd meaning a directory, before the number can be used again.
func procDirForget(fd int) {
	procDirs.Lock()
	delete(procDirs.open, fd)
	procDirPublish()
	procDirs.Unlock()
}

func procDirInto(trap uintptr, fd int, out unsafe.Pointer, size int) (r1, r2 uintptr, err Errno, served bool) {
	state := procDirLive(fd)
	if state == nil {
		return 0, 0, 0, false
	}
	if trap == SYS_FSTAT {
		if failure := procStat(procHostNow(), state.node, false, (*Stat_t)(out)); failure != 0 {
			return ^uintptr(0), 0, failure, true
		}
		return 0, 0, 0, true
	}
	if out == nil || size < 0 {
		return ^uintptr(0), 0, EFAULT, true
	}
	procDirs.Lock()
	count, next := procDirents(unsafe.Slice((*byte)(out), size), state.names, state.next)
	full := count == 0 && next < len(state.names)
	state.next = next
	procDirs.Unlock()
	if full {
		// The buffer cannot hold the next entry.
		return ^uintptr(0), 0, EINVAL, true
	}
	return uintptr(count), 0, 0, true
}

func procDirPlain(trap uintptr, fd int, offset int64, whence int) (r1, r2 uintptr, err Errno, served bool) {
	if trap == SYS_CLOSE {
		// The host closes the descriptor that stands for the directory.
		procDirForget(fd)
		return 0, 0, 0, false
	}
	state := procDirLive(fd)
	if state == nil {
		return 0, 0, 0, false
	}
	// A seek to the start is how a reader lists the directory again.
	if offset != 0 || whence != 0 {
		return ^uintptr(0), 0, EINVAL, true
	}
	procDirs.Lock()
	state.next = 0
	procDirs.Unlock()
	return 0, 0, 0, true
}

// procDirentHeader is the bytes of a linux_dirent64 ahead of its name: the inode, the offset, the length and the type.
const procDirentHeader = 19

// procDirents writes Linux directory records for names[next:] into buf,
// each a multiple of several bytes long. It reports the bytes written and
// the index of the first name that did not fit. The type is DT_UNKNOWN, so
// a reader asks lstat for it.
func procDirents(buf []byte, names []string, next int) (int, int) {
	count := 0
	for next < len(names) {
		name := names[next]
		length := (procDirentHeader + len(name) + 1 + 7) &^ 7
		if count+length > len(buf) {
			break
		}
		record := buf[count : count+length]
		clear(record)
		// The inode is never zero, which a reader takes for a deleted entry. The offset is the index of the next entry.
		putUint64LE(record[0:], uint64(next+1))
		putUint64LE(record[8:], uint64(next+1))
		record[16] = byte(length)
		record[17] = byte(length >> 8)
		copy(record[procDirentHeader:], name)
		count += length
		next++
	}
	return count, next
}

func putUint64LE(buf []byte, value uint64) {
	for idx := 0; idx < 8; idx++ {
		buf[idx] = byte(value)
		value >>= 8
	}
}
