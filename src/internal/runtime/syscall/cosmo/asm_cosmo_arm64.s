// Copyright 2024 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build cosmo && arm64

#include "textflag.h"

// Host OS indicators (must match runtime values)
#define HOSTXNU 8

// Linux ARM64 syscall numbers
#define SYS_exit		93
#define SYS_read		63
#define SYS_write		64
#define SYS_openat		56
#define SYS_close		57
#define SYS_mmap		222
#define SYS_munmap		215
#define SYS_mprotect		226
#define SYS_nanosleep		101
#define SYS_clock_gettime	113
#define SYS_sigaction		134
#define SYS_sigaltstack		132
#define SYS_pselect6		72

// Helper macro: check if we're on macOS and jump to label if so
// Clobbers R9
#define CHECK_DARWIN(label) \
	MOVW	runtime·__hostos(SB), R9; \
	CMPW	$HOSTXNU, R9; \
	BEQ	label

// func Syscall6(num, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2, errno uintptr)
//
// Cosmopolitan Libc uses Linux syscall conventions on all platforms.
// For arm64, the syscall number goes in R8, arguments in R0-R5.
// On Darwin ARM64, raw syscalls crash with SIGSYS - we must route
// through syslib functions instead.
TEXT ·Syscall6(SB),NOSPLIT,$88-80
	CHECK_DARWIN(syscall6_darwin)

	// Linux path: direct syscall (unchanged)
	MOVD	num+0(FP), R8	// syscall number
	MOVD	a1+8(FP), R0
	MOVD	a2+16(FP), R1
	MOVD	a3+24(FP), R2
	MOVD	a4+32(FP), R3
	MOVD	a5+40(FP), R4
	MOVD	a6+48(FP), R5
	SVC
	CMN	$4095, R0
	BCC	ok
	MOVD	$-1, R4
	MOVD	R4, r1+56(FP)
	MOVD	ZR, r2+64(FP)
	NEG	R0, R0
	MOVD	R0, errno+72(FP)
	RET
ok:
	MOVD	R0, r1+56(FP)
	MOVD	R1, r2+64(FP)
	MOVD	ZR, errno+72(FP)
	RET

// Darwin path: dispatch to syslib functions based on syscall number
syscall6_darwin:
	MOVD	num+0(FP), R8		// syscall number
	MOVD	runtime·__syslib(SB), R10
	CBZ	R10, darwin_enosys	// No syslib - return ENOSYS

	// Load arguments for C call (used by all paths)
	MOVD	a1+8(FP), R0
	MOVD	a2+16(FP), R1
	MOVD	a3+24(FP), R2
	MOVD	a4+32(FP), R3
	MOVD	a5+40(FP), R4
	MOVD	a6+48(FP), R5

	// Dispatch based on syscall number
	CMPW	$SYS_write, R8
	BEQ	darwin_write
	CMPW	$SYS_read, R8
	BEQ	darwin_read
	CMPW	$SYS_close, R8
	BEQ	darwin_close
	CMPW	$SYS_openat, R8
	BEQ	darwin_openat
	CMPW	$SYS_mmap, R8
	BEQ	darwin_mmap
	CMPW	$SYS_munmap, R8
	BEQ	darwin_munmap
	CMPW	$SYS_mprotect, R8
	BEQ	darwin_mprotect
	CMPW	$SYS_exit, R8
	BEQ	darwin_exit
	CMPW	$SYS_nanosleep, R8
	BEQ	darwin_nanosleep
	CMPW	$SYS_clock_gettime, R8
	BEQ	darwin_clock_gettime
	CMPW	$SYS_sigaction, R8
	BEQ	darwin_sigaction
	CMPW	$SYS_sigaltstack, R8
	BEQ	darwin_sigaltstack
	CMPW	$SYS_pselect6, R8
	BEQ	darwin_pselect

	// Not one of the assembly fast paths: call the Go slow path, which
	// emulates more syscalls with libc functions resolved via the
	// Syslib's dlsym. See syscall_cosmo_arm64.go.
	//
	// This must be a real CALL with outgoing arguments in this frame.
	// A tail JMP is NOT safe here: this function contains BL sites, so
	// the assembler gave it a stack frame, and JMP does not pop that
	// frame - the target would see every FP offset shifted by 16 and
	// the caller's stack would be corrupted on return (SIGBUS on
	// macOS). R0-R5 already hold a1..a6, R8 holds num.
	MOVD	R8, 8(RSP)
	MOVD	R0, 16(RSP)
	MOVD	R1, 24(RSP)
	MOVD	R2, 32(RSP)
	MOVD	R3, 40(RSP)
	MOVD	R4, 48(RSP)
	MOVD	R5, 56(RSP)
	CALL	·syscall6SlowDarwin(SB)
	MOVD	64(RSP), R0
	MOVD	72(RSP), R1
	MOVD	80(RSP), R2
	MOVD	R0, r1+56(FP)
	MOVD	R1, r2+64(FP)
	MOVD	R2, errno+72(FP)
	RET

	// No Syslib, or the required Syslib entry is missing - return ENOSYS
darwin_enosys:
	MOVD	$-1, R0
	MOVD	R0, r1+56(FP)
	MOVD	ZR, r2+64(FP)
	MOVD	$38, R0			// ENOSYS
	MOVD	R0, errno+72(FP)
	RET

// Syslib function calls - offsets match runtime/sys_cosmo_arm64.s
darwin_write:
	MOVD	256(R10), R12		// syslib.write
	B	darwin_call
darwin_read:
	MOVD	264(R10), R12		// syslib.read
	B	darwin_call
darwin_close:
	MOVD	232(R10), R12		// syslib.close
	B	darwin_call
darwin_openat:
	// Syslib openat is Apple's real openat: translate the Linux
	// AT_FDCWD sentinel in the dirfd (Linux -100 -> Apple -2) and the
	// Linux O_* flag bits (shared helper; see its table in
	// runtime/sys_cosmo_arm64.s). Without this, os.Create's
	// O_CREAT (Linux 0x40) arrived as Apple O_SHLOCK and no file was
	// ever created.
	MOVW	R0, R9
	CMNW	$100, R9
	BNE	darwin_openat_dirfd_done
	MOVD	$-2, R0			// Apple AT_FDCWD
darwin_openat_dirfd_done:
	BL	runtime·cosmo_xlat_oflags_r2(SB)
	MOVD	248(R10), R12		// syslib.openat
	// openat(int, const char *, int, ...) is VARIADIC: the mode is the
	// variadic argument, and arm64-apple passes those on the stack. Left
	// in R3 it is never read, so an O_CREAT open takes its permission
	// bits from stack garbage.
	B	darwin_call_v3
darwin_mmap:
	// mmap needs flag translation: Linux MAP_ANONYMOUS (0x20) -> macOS MAP_ANON (0x1000)
	// R3 = flags argument
	AND	$0x20, R3, R6		// Extract MAP_ANONYMOUS bit
	CMP	$0, R6
	BEQ	darwin_mmap_call
	AND	$~0x20, R3, R3		// Clear Linux MAP_ANONYMOUS
	ORR	$0x1000, R3, R3		// Set macOS MAP_ANON
darwin_mmap_call:
	MOVD	40(R10), R12		// syslib.mmap
	B	darwin_call
darwin_munmap:
	MOVD	240(R10), R12		// syslib.munmap
	B	darwin_call
darwin_mprotect:
	MOVD	288(R10), R12		// syslib.mprotect
	B	darwin_call
darwin_exit:
	MOVD	224(R10), R12		// syslib.exit
	B	darwin_call
darwin_nanosleep:
	MOVD	32(R10), R12		// syslib.nanosleep
	B	darwin_call
darwin_clock_gettime:
	// Translate the Linux clockid in a1 to Apple's numbering:
	// CLOCK_REALTIME is 0 on both; Linux CLOCK_MONOTONIC (1) is Apple
	// CLOCK_MONOTONIC (6); Linux and Apple CLOCK_MONOTONIC_RAW agree (4).
	// Other clockids pass through and may fail with EINVAL, which is
	// more honest than silently reading the wrong clock.
	CMP	$1, R0
	BNE	darwin_clock_gettime_xlated
	MOVD	$6, R0			// Apple CLOCK_MONOTONIC
darwin_clock_gettime_xlated:
	MOVD	24(R10), R12		// syslib.clock_gettime
	B	darwin_call
darwin_sigaction:
	// syslib.sigaction takes Apple's LIBC struct sigaction, an Apple
	// signal number and Apple flag values, so nothing rt_sigaction was
	// handed can be forwarded to it. The translation is in Go
	// (sigaction_cosmo_arm64.go), which cannot reach the Syslib table
	// itself - hence the function pointer as the first argument.
	//
	// A real CALL, for the reason the slow-path dispatch above gives.
	MOVD	272(R10), R12		// syslib.sigaction
	MOVD	R12, 8(RSP)
	MOVD	R0, 16(RSP)
	MOVD	R1, 24(RSP)
	MOVD	R2, 32(RSP)
	MOVD	R3, 40(RSP)
	CALL	·darwinSigactionSyslib(SB)
	MOVD	48(RSP), R0
	MOVD	56(RSP), R1
	MOVD	64(RSP), R2
	MOVD	R0, r1+56(FP)
	MOVD	R1, r2+64(FP)
	MOVD	R2, errno+72(FP)
	RET
darwin_sigaltstack:
	MOVD	296(R10), R12		// syslib.sigaltstack
	B	darwin_call
darwin_pselect:
	MOVD	280(R10), R12		// syslib.pselect
	B	darwin_call

darwin_call_v3:
	// Call a VARIADIC libc function with three fixed arguments (R0-R2)
	// and one variadic argument (R3). arm64-apple passes variadic
	// arguments on the stack even when argument registers are free, so
	// R3 is stored at the call frame's stack top instead. Falls into the
	// shared return handling below.
	CBZ	R12, darwin_enosys	// Function not in syslib
	SUB	$16, RSP		// Align stack for C ABI
	MOVD	R3, (RSP)		// variadic arg -> STACK
	BL	(R12)
	ADD	$16, RSP
	B	darwin_call_ret

darwin_call:
	CBZ	R12, darwin_enosys	// Function not in syslib
	SUB	$16, RSP		// Align stack for C ABI
	BL	(R12)
	ADD	$16, RSP

darwin_call_ret:
	// Handle return value: negative = -errno, non-negative = success
	CMN	$4095, R0
	BCC	darwin_success

	// Error case: R0 contains -errno with an APPLE errno number
	// (Syslib functions run real Apple libc calls). Translate to the
	// Linux errno Go expects. Shared helper in runtime/sys_cosmo_arm64.s.
	NEG	R0, R0			// Make errno positive
	BL	runtime·cosmo_xlat_errno_r0(SB)
	MOVD	$-1, R1
	MOVD	R1, r1+56(FP)
	MOVD	ZR, r2+64(FP)
	MOVD	R0, errno+72(FP)
	RET

darwin_success:
	MOVD	R0, r1+56(FP)
	MOVD	R1, r2+64(FP)
	MOVD	ZR, errno+72(FP)
	RET

// func darwinLibcCall6(fn, a1, a2, a3, a4, a5, a6 uintptr) uintptr
// Tail jump to the runtime's generic C-ABI call trampoline (identical
// signature and frame layout).
TEXT ·darwinLibcCall6(SB),NOSPLIT,$0-64
	JMP	runtime·cosmoLibcCall6(SB)

// func darwinLibcCallVariadic1(fn, a1, a2, v1 uintptr) uintptr
// Tail jump to the runtime's variadic trampoline, which puts v1 on the
// stack as arm64-apple requires for variadic arguments. Every call to a
// variadic libc function (fcntl, open with a mode, ioctl) must come
// through here rather than darwinLibcCall6.
TEXT ·darwinLibcCallVariadic1(SB),NOSPLIT,$0-40
	JMP	runtime·cosmoLibcCallVariadic1(SB)

// func darwinLibcCallVariadic3(fn, a1, a2, a3, v1 uintptr) uintptr
TEXT ·darwinLibcCallVariadic3(SB),NOSPLIT,$0-48
	JMP	runtime·cosmoLibcCallVariadic3(SB)

// func xlatErrnoDarwin(errno uintptr) uintptr
// FP-args wrapper around the register-based shared translation helper so
// the Apple->Linux errno table has a single definition (in the runtime).
TEXT ·xlatErrnoDarwin(SB),NOSPLIT,$0-16
	MOVD	errno+0(FP), R0
	BL	runtime·cosmo_xlat_errno_r0(SB)
	MOVD	R0, ret+8(FP)
	RET

// func darwinErrno() uintptr
// Fetches the calling thread's errno via Apple's __error() and
// translates it to Linux numbering. Returns EIO (5) if __error is
// unavailable (cause unknowable). Kept in assembly with a 16-byte frame
// because it sits on the deepest nosplit chains of the darwin syscall
// emulation.
TEXT ·darwinErrno(SB),NOSPLIT,$0-8
	MOVD	·darwinErrorFn(SB), R12
	CBZ	R12, errno_tramp_unknown
	SUB	$16, RSP
	BL	(R12)
	ADD	$16, RSP
	CBZ	R0, errno_tramp_unknown
	MOVW	(R0), R0		// *(int *)__error()
	BL	runtime·cosmo_xlat_errno_r0(SB)
	MOVD	R0, ret+0(FP)
	RET
errno_tramp_unknown:
	MOVD	$5, R0			// Linux EIO
	MOVD	R0, ret+0(FP)
	RET
