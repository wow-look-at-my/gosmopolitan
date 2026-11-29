// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// copy_file_range and close_range on a macOS host, which has neither.

package syscall

import (
	"internal/runtime/syscall/cosmo"
	"unsafe"
)

const (
	linuxCLOSE_RANGE_UNSHARE = 0x2
	linuxCLOSE_RANGE_CLOEXEC = 0x4

	// copyRangeChunk is the most one read of a copy moves.
	copyRangeChunk = 1 << 20
)

// darwinFileRangeTrap reports whether trap is one of the calls of this file
// on a host with none.
//
//go:nosplit
func darwinFileRangeTrap(trap uintptr) bool {
	return (trap == SYS_COPY_FILE_RANGE || trap == sysCloseRange) && cosmo.Darwin()
}

// darwinFileRangeSyscall serves a trapped call. The offsets may be on the
// caller's stack, and the work below can grow that stack.
//
//go:nosplit
func darwinFileRangeSyscall(trap, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2 uintptr, err Errno) {
	if trap == sysCloseRange {
		return epollResult(0, closeRangeOf(procHostNow(), uint32(a1), uint32(a2), a3))
	}
	return epollResult(copyFileRange(int(a1), (*int64)(unsafe.Pointer(a2)), int(a3), (*int64)(unsafe.Pointer(a4)), int(a5), a6))
}

// copyFileRange copies between regular files with reads and writes. Like
// Linux it refuses a descriptor of another kind, so a caller goes to its
// own copy for a pipe or a socket. A nil offset is the file's own, which
// then moves.
func copyFileRange(from int, fromAt *int64, to int, toAt *int64, length int, flags uintptr) (uintptr, Errno) {
	if flags != 0 || length < 0 {
		return 0, EINVAL
	}
	for _, fd := range [...]int{from, to} {
		var st Stat_t
		if failure := Fstat(fd, &st); failure != nil {
			return 0, failure.(Errno)
		}
		if st.Mode&S_IFMT != S_IFREG {
			return 0, EINVAL
		}
	}
	buf := make([]byte, min(length, copyRangeChunk))
	copied := 0
	for copied < length {
		chunk := buf[:min(len(buf), length-copied)]
		var got int
		var failure error
		if fromAt != nil {
			got, failure = pread(from, chunk, *fromAt)
		} else {
			got, failure = read(from, chunk)
		}
		if failure == EINTR {
			continue
		}
		if failure != nil {
			return copyRangeEnd(copied, failure)
		}
		if got == 0 {
			break
		}
		if fromAt != nil {
			*fromAt += int64(got)
		}
		for written := 0; written < got; {
			var put int
			if toAt != nil {
				put, failure = pwrite(to, chunk[written:got], *toAt)
			} else {
				put, failure = write(to, chunk[written:got])
			}
			if failure == EINTR {
				continue
			}
			if failure != nil {
				return copyRangeEnd(copied+written, failure)
			}
			if toAt != nil {
				*toAt += int64(put)
			}
			written += put
		}
		copied += got
	}
	return uintptr(copied), 0
}

// copyRangeEnd is how a copy that failed part of the way ends: with the
// count when bytes moved, as Linux reports a short copy.
func copyRangeEnd(copied int, failure error) (uintptr, Errno) {
	if copied > 0 {
		return uintptr(copied), 0
	}
	return 0, failure.(Errno)
}

// closeRangeOf closes each open descriptor from first to last, or sets its
// close-on-exec flag. A process has one descriptor table here, so the
// unshare flag changes nothing.
func closeRangeOf(host procHost, first, last uint32, flags uintptr) Errno {
	if flags&^uintptr(linuxCLOSE_RANGE_UNSHARE|linuxCLOSE_RANGE_CLOEXEC) != 0 || first > last {
		return EINVAL
	}
	if host == nil {
		return ENOSYS
	}
	fds, failure := host.fds()
	if failure != 0 {
		return failure
	}
	for _, fd := range fds {
		if fd < 0 || uint32(fd) < first || uint32(fd) > last {
			continue
		}
		if flags&linuxCLOSE_RANGE_CLOEXEC != 0 {
			fcntl(fd, F_SETFD, FD_CLOEXEC)
		} else {
			Close(fd)
		}
	}
	return 0
}
