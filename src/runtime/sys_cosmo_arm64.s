// Copyright 2024 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build cosmo && arm64

//
// System calls for arm64, Cosmopolitan
// Supports both Linux (direct SVC) and macOS (via Syslib from APE loader)
//

#include "go_asm.h"
#include "go_tls.h"
#include "textflag.h"
#include "cgo/abi_arm64.h"

#define AT_FDCWD -100

#define CLOCK_REALTIME 0
#define CLOCK_MONOTONIC 1
// Apple clockids differ from Linux. On Apple: CLOCK_REALTIME is 0 (same as
// Linux), CLOCK_MONOTONIC is 6, CLOCK_MONOTONIC_RAW is 4, CLOCK_UPTIME_RAW
// is 8. Passing the Linux value 1 to Apple clock_gettime asks for an
// undefined clockid and fails with EINVAL.
#define CLOCK_MONOTONIC_APPLE 6
// clock_gettime_nsec_np's clockid: monotonic since boot, not slewed.
#define CLOCK_UPTIME_RAW_APPLE 8

// Host OS indicators (must match os_cosmo_arm64.go)
#define HOSTXNU 8

// Linux ARM64 syscall numbers
#define SYS_exit		93
#define SYS_read		63
#define SYS_write		64
#define SYS_openat		56
#define SYS_close		57
#define SYS_pipe2		59
#define SYS_nanosleep		101
#define SYS_mmap		222
#define SYS_munmap		215
#define SYS_setitimer		103
#define SYS_clone		220
#define SYS_sched_yield		124
#define SYS_rt_sigreturn	139
#define SYS_rt_sigaction	134
#define SYS_rt_sigprocmask	135
#define SYS_sigaltstack		132
#define SYS_madvise		233
#define SYS_mincore		232
#define SYS_getpid		172
#define SYS_gettid		178
#define SYS_kill		129
#define SYS_tgkill		131
#define SYS_futex		98
#define SYS_sched_getaffinity	123
#define SYS_exit_group		94
#define SYS_clock_gettime	113
#define SYS_faccessat		48
#define SYS_socket		198
#define SYS_connect		203
#define SYS_brk			214
#define SYS_timer_create	107
#define SYS_timer_settime	110
#define SYS_timer_delete	111

// Syslib structure offsets (must match os_cosmo_arm64.go and ape-m1.c)
// Using inline constants since Go asm doesn't support arbitrary #define macros.
// Each pointer is 8 bytes on ARM64
//
// Offset reference:
// 0    magic (int32)
// 4    version (int32)
// 8    fork
// 16   pipe
// 24   clock_gettime
// 32   nanosleep
// 40   mmap
// 48   pthread_jit_write_protect_supported_np
// 56   pthread_jit_write_protect_np
// 64   sys_icache_invalidate
// 72   pthread_create
// 80   pthread_exit
// 88   pthread_kill
// 96   pthread_sigmask
// 104  pthread_setname_np
// 112  dispatch_semaphore_create
// 120  dispatch_semaphore_signal
// 128  dispatch_semaphore_wait
// 136  dispatch_walltime
// 144  pthread_self
// 152  dispatch_release
// 160  raise
// 168  pthread_join
// 176  pthread_yield_np
// 184  pthread_stack_min (int32)
// 188  sizeof_pthread_attr_t (int32)
// 192  pthread_attr_init
// 200  pthread_attr_destroy
// 208  pthread_attr_setstacksize
// 216  pthread_attr_setguardsize
// 224  exit
// 232  close
// 240  munmap
// 248  openat
// 256  write
// 264  read
// 272  sigaction
// 280  pselect
// 288  mprotect
// 296  sigaltstack

// libcCall calls a C function through the Syslib.
// fn is the function pointer, arg is a pointer to the argument structure.
// This follows the Apple ARM64 calling convention.
TEXT runtime·libcCall(SB),NOSPLIT,$0-24
	MOVD	fn+0(FP), R12		// function pointer
	MOVD	arg+8(FP), R0		// argument (struct pointer or first arg)
	SUB	$16, RSP		// align stack for C ABI
	BL	(R12)
	ADD	$16, RSP
	MOVD	R0, ret+16(FP)
	RET

// func cosmoLibcCallVariadic1(fn, a1, a2, v1 uintptr) uintptr
// C-ABI call to a VARIADIC libc function with two fixed arguments and
// one variadic argument.
//
// arm64-apple deliberately diverges from AAPCS64 here: a variadic
// argument is passed on the STACK, never in a register, even when
// argument registers are still free. Passing it in R2 like a fixed
// argument leaves the callee reading uninitialized stack memory, and
// since the value it wants is usually a flag word, the call then
// succeeds while doing something other than what was asked.
//
// That is not hypothetical. fcntl(2) is variadic, so every
// fcntl(fd, F_SETFD, FD_CLOEXEC) issued through the fixed-argument
// trampoline set close-on-exec from whatever happened to be on the
// stack: descriptors came back without FD_CLOEXEC perhaps a third of
// the time, which left os/exec's child status pipe open across exec and
// deadlocked any parent whose child did not exit promptly. The same
// defect made fcntl(F_DUPFD_CLOEXEC) fail with EINVAL. See DEBUGGING.md
// "2026-07-26: the macOS fork/exec wedge".
TEXT runtime·cosmoLibcCallVariadic1(SB),NOSPLIT,$0-40
	MOVD	fn+0(FP), R12
	MOVD	a1+8(FP), R0		// fixed arg 1 -> register
	MOVD	a2+16(FP), R1		// fixed arg 2 -> register
	MOVD	v1+24(FP), R3
	SUB	$16, RSP		// align stack for C ABI
	MOVD	R3, (RSP)		// variadic arg -> STACK, per arm64-apple
	BL	(R12)
	ADD	$16, RSP
	MOVD	R0, ret+32(FP)
	RET

// func cosmoLibcCallVariadic3(fn, a1, a2, a3, v1 uintptr) uintptr
// The same for a callee with three fixed arguments, such as semctl.
TEXT runtime·cosmoLibcCallVariadic3(SB),NOSPLIT,$0-48
	MOVD	fn+0(FP), R12
	MOVD	a1+8(FP), R0
	MOVD	a2+16(FP), R1
	MOVD	a3+24(FP), R2
	MOVD	v1+32(FP), R3
	SUB	$16, RSP		// align stack for C ABI
	MOVD	R3, (RSP)		// variadic arg -> STACK, per arm64-apple
	BL	(R12)
	ADD	$16, RSP
	MOVD	R0, ret+40(FP)
	RET

// func cosmoLibcCall6(fn, a1, a2, a3, a4, a5, a6 uintptr) uintptr
// Generic C-ABI call through a Syslib or dlsym-resolved function pointer
// with up to six integer arguments. C functions taking fewer arguments
// simply ignore the extra registers, so one trampoline serves them all.
// NOT usable for variadic callees on arm64-apple - see
// cosmoLibcCallVariadic1 above.
TEXT runtime·cosmoLibcCall6(SB),NOSPLIT,$0-64
	MOVD	fn+0(FP), R12
	MOVD	a1+8(FP), R0
	MOVD	a2+16(FP), R1
	MOVD	a3+24(FP), R2
	MOVD	a4+32(FP), R3
	MOVD	a5+40(FP), R4
	MOVD	a6+48(FP), R5
	SUB	$16, RSP		// keep 16-byte alignment for C ABI
	BL	(R12)
	ADD	$16, RSP
	MOVD	R0, ret+56(FP)
	RET

// cosmo_ccall_trampoline calls the function a cosmoCCall names, with asmcgocall
// having moved to the g0 stack and passed the cosmoCCall in R0.
TEXT runtime·cosmo_ccall_trampoline(SB),NOSPLIT,$0
	MOVD	R0, R19
	MOVD	0(R19), R12
	FMOVD	56(R19), F0
	MOVD	8(R19), R0
	MOVD	16(R19), R1
	MOVD	24(R19), R2
	MOVD	32(R19), R3
	MOVD	40(R19), R4
	MOVD	48(R19), R5
	BL	(R12)
	MOVD	R0, 64(R19)
	RET

// cosmo_longcall_trampoline is cosmo_ccall_trampoline for a cosmoLongCall. The
// arguments past the eighth go on the stack, as the C ABI has them.
TEXT runtime·cosmo_longcall_trampoline(SB),NOSPLIT,$0
	MOVD	R0, R19
	SUB	$64, RSP
	LDP	72(R19), (R0, R1)
	STP	(R0, R1), 0(RSP)
	LDP	88(R19), (R0, R1)
	STP	(R0, R1), 16(RSP)
	LDP	104(R19), (R0, R1)
	STP	(R0, R1), 32(RSP)
	LDP	120(R19), (R0, R1)
	STP	(R0, R1), 48(RSP)
	MOVD	0(R19), R12
	LDP	8(R19), (R0, R1)
	LDP	24(R19), (R2, R3)
	LDP	40(R19), (R4, R5)
	LDP	56(R19), (R6, R7)
	BL	(R12)
	ADD	$64, RSP
	MOVD	R0, 136(R19)
	RET

// cosmo_fsevents_noop is what dispatch_sync_f runs to wait for a queue.
TEXT runtime·cosmo_fsevents_noop(SB),NOSPLIT|NOFRAME,$0
	RET

// void cosmo_fsevents_callback(stream, info, count, paths, flags, ids)
//
// FSEventStreamCallback, on a libdispatch thread with no g and a C stack. It
// keeps the C ABI's callee-saved registers. Each event goes to the descriptor in
// info as an id, flags, a path length and the path. The write can only wait for
// the goroutine reading the pipe, which takes no lock the streams' owner holds.
TEXT runtime·cosmo_fsevents_callback(SB),NOSPLIT|NOFRAME,$0
	SUB	$96, RSP
	MOVD	R19, 24(RSP)
	MOVD	R20, 32(RSP)
	MOVD	R21, 40(RSP)
	MOVD	R22, 48(RSP)
	MOVD	R23, 56(RSP)
	MOVD	R24, 64(RSP)
	MOVD	R27, 72(RSP)
	MOVD	R30, 80(RSP)
	MOVD	R1, R19
	MOVD	R2, R20
	MOVD	R3, R21
	MOVD	R4, R22
	MOVD	R5, R23
fsevent_next:
	CBZ	R20, fsevent_done
	MOVD	(R21), R0
	MOVD	runtime·cosmoFSEventStrlen(SB), R12
	BL	(R12)
	MOVD	R0, R24
	MOVD	(R23), R1
	MOVD	R1, 0(RSP)
	MOVWU	(R22), R1
	MOVW	R1, 8(RSP)
	MOVW	R24, 12(RSP)
	MOVD	R19, R0
	MOVD	RSP, R1
	MOVD	$16, R2
	MOVD	runtime·cosmoFSEventWrite(SB), R12
	BL	(R12)
	MOVD	R19, R0
	MOVD	(R21), R1
	MOVD	R24, R2
	MOVD	runtime·cosmoFSEventWrite(SB), R12
	BL	(R12)
	ADD	$8, R21
	ADD	$4, R22
	ADD	$8, R23
	SUB	$1, R20
	B	fsevent_next
fsevent_done:
	MOVD	24(RSP), R19
	MOVD	32(RSP), R20
	MOVD	40(RSP), R21
	MOVD	48(RSP), R22
	MOVD	56(RSP), R23
	MOVD	64(RSP), R24
	MOVD	72(RSP), R27
	MOVD	80(RSP), R30
	ADD	$96, RSP
	RET

// Trampolines for the dlsym'd Apple pthread functions that back M
// parking on XNU hosts (os_cosmo_arm64_sema.go). They follow upstream
// sys_darwin_arm64.s exactly: asmcgocall has already switched to the
// g0 stack and passes a pointer to the Go wrapper's argument block in
// R0; the trampoline unpacks it into C argument registers and calls
// the resolved function pointer. The callee address comes from a
// runtime·cosmoPthread*Fn variable instead of upstream's dyld-bound
// symbol; if resolution failed the trampoline returns Apple's ENOSYS
// (78) - semacreate throws long before that can happen, this is
// belt and braces against jumping to address zero.

TEXT runtime·cosmo_pthread_mutex_init_trampoline(SB),NOSPLIT,$0
	MOVD	runtime·cosmoPthreadMutexInitFn(SB), R12
	CBZ	R12, mutex_init_enosys
	MOVD	8(R0), R1	// arg 2 attr
	MOVD	0(R0), R0	// arg 1 mutex
	BL	(R12)
	RET
mutex_init_enosys:
	MOVW	$78, R0		// Apple ENOSYS
	RET

TEXT runtime·cosmo_pthread_mutex_lock_trampoline(SB),NOSPLIT,$0
	MOVD	runtime·cosmoPthreadMutexLockFn(SB), R12
	CBZ	R12, mutex_lock_enosys
	MOVD	0(R0), R0	// arg 1 mutex
	BL	(R12)
	RET
mutex_lock_enosys:
	MOVW	$78, R0		// Apple ENOSYS
	RET

TEXT runtime·cosmo_pthread_mutex_unlock_trampoline(SB),NOSPLIT,$0
	MOVD	runtime·cosmoPthreadMutexUnlockFn(SB), R12
	CBZ	R12, mutex_unlock_enosys
	MOVD	0(R0), R0	// arg 1 mutex
	BL	(R12)
	RET
mutex_unlock_enosys:
	MOVW	$78, R0		// Apple ENOSYS
	RET

TEXT runtime·cosmo_pthread_cond_init_trampoline(SB),NOSPLIT,$0
	MOVD	runtime·cosmoPthreadCondInitFn(SB), R12
	CBZ	R12, cond_init_enosys
	MOVD	8(R0), R1	// arg 2 attr
	MOVD	0(R0), R0	// arg 1 cond
	BL	(R12)
	RET
cond_init_enosys:
	MOVW	$78, R0		// Apple ENOSYS
	RET

TEXT runtime·cosmo_pthread_cond_wait_trampoline(SB),NOSPLIT,$0
	MOVD	runtime·cosmoPthreadCondWaitFn(SB), R12
	CBZ	R12, cond_wait_enosys
	MOVD	8(R0), R1	// arg 2 mutex
	MOVD	0(R0), R0	// arg 1 cond
	BL	(R12)
	RET
cond_wait_enosys:
	MOVW	$78, R0		// Apple ENOSYS
	RET

TEXT runtime·cosmo_pthread_cond_timedwait_trampoline(SB),NOSPLIT,$0
	MOVD	runtime·cosmoPthreadCondTimedwaitFn(SB), R12
	CBZ	R12, cond_timedwait_enosys
	MOVD	8(R0), R1	// arg 2 mutex
	MOVD	16(R0), R2	// arg 3 timeout
	MOVD	0(R0), R0	// arg 1 cond
	BL	(R12)
	RET
cond_timedwait_enosys:
	MOVW	$78, R0		// Apple ENOSYS
	RET

TEXT runtime·cosmo_pthread_cond_signal_trampoline(SB),NOSPLIT,$0
	MOVD	runtime·cosmoPthreadCondSignalFn(SB), R12
	CBZ	R12, cond_signal_enosys
	MOVD	0(R0), R0	// arg 1 cond
	BL	(R12)
	RET
cond_signal_enosys:
	MOVW	$78, R0		// Apple ENOSYS
	RET

// The __ulock_wait and __ulock_wake trampolines unpack xnuUlockWait's and
// xnuUlockWake's argument blocks the same way.
TEXT runtime·cosmo_ulock_wait_trampoline(SB),NOSPLIT,$0
	MOVD	runtime·cosmoUlockWaitFn(SB), R12
	MOVWU	24(R0), R3	// arg 4 timeout
	MOVD	16(R0), R2	// arg 3 value
	MOVD	8(R0), R1	// arg 2 addr
	MOVWU	0(R0), R0	// arg 1 op
	BL	(R12)
	RET

TEXT runtime·cosmo_ulock_wake_trampoline(SB),NOSPLIT,$0
	MOVD	runtime·cosmoUlockWakeFn(SB), R12
	MOVD	16(R0), R2	// arg 3 wake value
	MOVD	8(R0), R1	// arg 2 addr
	MOVWU	0(R0), R0	// arg 1 op
	BL	(R12)
	RET

// Helper macro: check if we're on macOS and jump to label if so
// Clobbers R9
#define CHECK_DARWIN(label) \
	MOVW	runtime·__hostos(SB), R9; \
	CMPW	$HOSTXNU, R9; \
	BEQ	label

TEXT runtime·exit(SB),NOSPLIT|NOFRAME,$0-4
	CHECK_DARWIN(exit_darwin)
	// Linux path: direct syscall
	MOVW	code+0(FP), R0
	MOVD	$SYS_exit_group, R8
	SVC
	RET
exit_darwin:
	// macOS path: call Syslib exit function
	MOVD	runtime·__syslib(SB), R9
	MOVD	224(R9), R12
	MOVW	code+0(FP), R0
	SUB	$16, RSP
	BL	(R12)
	ADD	$16, RSP
	RET

// func exitThread(wait *atomic.Uint32)
TEXT runtime·exitThread(SB),NOSPLIT|NOFRAME,$0-8
	MOVD	wait+0(FP), R0
	// We're done using the stack.
	MOVW	$0, R1
	STLRW	R1, (R0)
	CHECK_DARWIN(exitThread_darwin)
	// Linux path
	MOVW	$0, R0	// exit code
	MOVD	$SYS_exit, R8
	SVC
	JMP	0(PC)
exitThread_darwin:
	// macOS path: call pthread_exit
	MOVD	runtime·__syslib(SB), R9
	MOVD	80(R9), R12
	MOVD	$0, R0
	SUB	$16, RSP
	BL	(R12)
	ADD	$16, RSP
	JMP	0(PC)

TEXT runtime·open(SB),NOSPLIT,$0-20
	CHECK_DARWIN(open_darwin)
	// Linux path
	MOVD	$AT_FDCWD, R0
	MOVD	name+0(FP), R1
	MOVW	mode+8(FP), R2
	MOVW	perm+12(FP), R3
	MOVD	$SYS_openat, R8
	SVC
	CMN	$4095, R0
	BCC	open_done
	MOVW	$-1, R0
open_done:
	MOVW	R0, ret+16(FP)
	RET
open_darwin:
	// macOS path: call Syslib openat, which is Apple's real openat.
	// Apple's AT_FDCWD is -2 (Linux uses -100), and the O_* flag bits
	// differ, so both must be translated before the call.
	MOVD	runtime·__syslib(SB), R9
	MOVD	248(R9), R12
	MOVD	$-2, R0			// Apple AT_FDCWD
	MOVD	name+0(FP), R1
	MOVW	mode+8(FP), R2
	BL	runtime·cosmo_xlat_oflags_r2(SB)
	MOVW	perm+12(FP), R3
	SUB	$16, RSP
	BL	(R12)
	ADD	$16, RSP
	CMN	$4095, R0
	BCC	open_darwin_done
	MOVW	$-1, R0
open_darwin_done:
	MOVW	R0, ret+16(FP)
	RET

TEXT runtime·closefd(SB),NOSPLIT,$0-12
	CHECK_DARWIN(closefd_darwin)
	// Linux path
	MOVW	fd+0(FP), R0
	MOVD	$SYS_close, R8
	SVC
	CMN	$4095, R0
	BCC	closefd_done
	MOVW	$-1, R0
closefd_done:
	MOVW	R0, ret+8(FP)
	RET
closefd_darwin:
	MOVD	runtime·__syslib(SB), R9
	MOVD	232(R9), R12
	MOVW	fd+0(FP), R0
	SUB	$16, RSP
	BL	(R12)
	ADD	$16, RSP
	CMN	$4095, R0
	BCC	closefd_darwin_done
	MOVW	$-1, R0
closefd_darwin_done:
	MOVW	R0, ret+8(FP)
	RET

TEXT runtime·write1(SB),NOSPLIT,$0-28
	CHECK_DARWIN(write1_darwin)
	// Linux path
	MOVD	fd+0(FP), R0
	MOVD	p+8(FP), R1
	MOVW	n+16(FP), R2
	MOVD	$SYS_write, R8
	SVC
	MOVW	R0, ret+24(FP)
	RET
write1_darwin:
	MOVD	runtime·__syslib(SB), R9
	MOVD	256(R9), R12
	MOVD	fd+0(FP), R0
	MOVD	p+8(FP), R1
	MOVW	n+16(FP), R2
	SUB	$16, RSP
	BL	(R12)
	ADD	$16, RSP
	// The Syslib write is sysret-wrapped: failure comes back as -errno
	// with APPLE numbering, but callers (the darwin netpoller's pipe
	// wakeups) compare against LINUX errnos (-EINTR, -EAGAIN).
	CMN	$4095, R0
	BCC	write1_darwin_done
	NEG	R0, R0
	BL	runtime·cosmo_xlat_errno_r0(SB)
	NEG	R0, R0
write1_darwin_done:
	MOVW	R0, ret+24(FP)
	RET

TEXT runtime·read(SB),NOSPLIT,$0-28
	CHECK_DARWIN(read_darwin)
	// Linux path
	MOVW	fd+0(FP), R0
	MOVD	p+8(FP), R1
	MOVW	n+16(FP), R2
	MOVD	$SYS_read, R8
	SVC
	MOVW	R0, ret+24(FP)
	RET
read_darwin:
	MOVD	runtime·__syslib(SB), R9
	MOVD	264(R9), R12
	MOVW	fd+0(FP), R0
	MOVD	p+8(FP), R1
	MOVW	n+16(FP), R2
	SUB	$16, RSP
	BL	(R12)
	ADD	$16, RSP
	// Translate a -errno failure from Apple to Linux numbering (see
	// write1_darwin).
	CMN	$4095, R0
	BCC	read_darwin_done
	NEG	R0, R0
	BL	runtime·cosmo_xlat_errno_r0(SB)
	NEG	R0, R0
read_darwin_done:
	MOVW	R0, ret+24(FP)
	RET

// func pipe2Linux(flags int32) (r, w int32, errno int32)
// Linux hosts only; the darwin path lives in Go (runtime.pipe2 in
// os_cosmo_arm64.go), which emulates the flags with fcntl.
TEXT runtime·pipe2Linux(SB),NOSPLIT,$16-20
	MOVD	$r+8(FP), R0
	MOVW	flags+0(FP), R1
	MOVW	$SYS_pipe2, R8
	SVC
	MOVW	R0, errno+16(FP)
	RET

// func cosmo_pipe_trampoline(fds *int32) int32
// Calls the Syslib's pipe (offset 16, v1+). Returns 0 on success or a
// NEGATIVE Linux errno (the Apple errno from the loader's sysret
// wrapper is translated).
TEXT runtime·cosmo_pipe_trampoline(SB),NOSPLIT,$0-12
	MOVD	runtime·__syslib(SB), R9
	CBZ	R9, pipe_tramp_enosys
	MOVD	16(R9), R12
	CBZ	R12, pipe_tramp_enosys
	MOVD	fds+0(FP), R0
	SUB	$16, RSP
	BL	(R12)
	ADD	$16, RSP
	CBZ	R0, pipe_tramp_done
	NEG	R0, R0
	BL	runtime·cosmo_xlat_errno_r0(SB)
	NEG	R0, R0
pipe_tramp_done:
	MOVW	R0, ret+8(FP)
	RET
pipe_tramp_enosys:
	MOVW	$-38, R0	// -ENOSYS
	MOVW	R0, ret+8(FP)
	RET

TEXT runtime·usleep(SB),NOSPLIT,$24-4
	MOVWU	usec+0(FP), R3
	MOVD	R3, R5
	MOVW	$1000000, R4
	UDIV	R4, R3
	MOVD	R3, 8(RSP)	// seconds
	MUL	R3, R4
	SUB	R4, R5
	MOVW	$1000, R4
	MUL	R4, R5
	MOVD	R5, 16(RSP)	// nanoseconds

	CHECK_DARWIN(usleep_darwin)
	// Linux path: nanosleep(&ts, 0)
	ADD	$8, RSP, R0
	MOVD	$0, R1
	MOVD	$SYS_nanosleep, R8
	SVC
	RET
usleep_darwin:
	// macOS path
	MOVD	runtime·__syslib(SB), R9
	MOVD	32(R9), R12
	ADD	$8, RSP, R0	// timespec pointer
	MOVD	$0, R1		// remainder (NULL)
	BL	(R12)
	RET

TEXT runtime·gettid(SB),NOSPLIT,$0-4
	CHECK_DARWIN(gettid_darwin)
	MOVD	$SYS_gettid, R8
	SVC
	MOVW	R0, ret+0(FP)
	RET
gettid_darwin:
	// macOS: use pthread_self as a thread identifier
	MOVD	runtime·__syslib(SB), R9
	MOVD	144(R9), R12
	SUB	$16, RSP
	BL	(R12)
	ADD	$16, RSP
	MOVW	R0, ret+0(FP)
	RET

TEXT runtime·raise(SB),NOSPLIT,$0
	CHECK_DARWIN(raise_darwin)
	// Linux path
	MOVD	$SYS_getpid, R8
	SVC
	MOVW	R0, R19
	MOVD	$SYS_gettid, R8
	SVC
	MOVW	R0, R1	// arg 2 tid
	MOVW	R19, R0	// arg 1 pid
	MOVW	sig+0(FP), R2	// arg 3
	MOVD	$SYS_tgkill, R8
	SVC
	RET
raise_darwin:
	// The Syslib raise is Apple libc raise: translate the runtime's
	// Linux signal number. Unmapped numbers become 0 (raise(0) is a
	// no-op existence probe - better than delivering a random signal).
	MOVD	runtime·__syslib(SB), R9
	MOVD	160(R9), R12
	MOVW	sig+0(FP), R0
	CMPW	$65, R0
	BHS	raise_darwin_call
	MOVD	$runtime·cosmoSigL2ATab(SB), R9
	MOVBU	(R9)(R0), R0
raise_darwin_call:
	SUB	$16, RSP
	BL	(R12)
	ADD	$16, RSP
	RET

TEXT runtime·raiseproc(SB),NOSPLIT,$0
	CHECK_DARWIN(raiseproc_darwin)
	// Linux path
	MOVD	$SYS_getpid, R8
	SVC
	MOVW	R0, R0		// arg 1 pid
	MOVW	sig+0(FP), R1	// arg 2
	MOVD	$SYS_kill, R8
	SVC
	RET
raiseproc_darwin:
	// kill(getpid(), sig) through Apple libc, not the Syslib raise: raise
	// signals the calling thread. Same signature, so the FP slot carries
	// over.
	JMP	runtime·darwinRaiseproc(SB)

TEXT ·getpid(SB),NOSPLIT,$0-8
	CHECK_DARWIN(getpid_darwin)
	// Linux path
	MOVD	$SYS_getpid, R8
	SVC
	MOVD	R0, ret+0(FP)
	RET
getpid_darwin:
	// macOS: the Syslib has no getpid entry, so osArchInit resolves the
	// real Apple libc getpid via Syslib dlsym at startup. (This used to
	// call Syslib offset 112, which is dispatch_semaphore_create: every
	// call leaked a semaphore and returned the object pointer as the
	// "pid".) The function pointer, not the value, is cached so that a
	// fork()ed child still observes its own pid.
	MOVD	runtime·cosmoDarwinGetpidFn(SB), R12
	CBZ	R12, getpid_darwin_none
	SUB	$16, RSP
	BL	(R12)
	ADD	$16, RSP
	MOVD	R0, ret+0(FP)
	RET
getpid_darwin_none:
	// dlsym unavailable (pre-v6 loader) or resolution failed. Return -1
	// so the failure is visible instead of fabricating a plausible pid.
	// The only runtime caller is signalM, whose darwin tgkill path
	// ignores the pid and signals through pthread_kill.
	MOVD	$-1, R0
	MOVD	R0, ret+0(FP)
	RET

TEXT ·tgkill(SB),NOSPLIT,$0-24
	CHECK_DARWIN(tgkill_darwin)
	MOVD	tgid+0(FP), R0
	MOVD	tid+8(FP), R1
	MOVD	sig+16(FP), R2
	MOVD	$SYS_tgkill, R8
	SVC
	RET
tgkill_darwin:
	// macOS: use pthread_kill. (signalM dispatches to darwinSignalM in
	// Go before reaching this asm; the branch stays correct for any
	// other caller.) Translate the Linux signal number to Apple's;
	// unmapped numbers become 0 = existence probe.
	MOVD	runtime·__syslib(SB), R9
	MOVD	88(R9), R12
	MOVD	tid+8(FP), R0	// pthread_t
	MOVD	sig+16(FP), R1	// signal
	CMPW	$65, R1
	BHS	tgkill_darwin_call
	MOVD	$runtime·cosmoSigL2ATab(SB), R9
	MOVBU	(R9)(R1), R1
tgkill_darwin_call:
	SUB	$16, RSP
	BL	(R12)
	ADD	$16, RSP
	RET

TEXT runtime·setitimerLinux(SB),NOSPLIT,$0-24
	CHECK_DARWIN(setitimerLinux_darwin)
	// Linux path
	MOVW	mode+0(FP), R0
	MOVD	new+8(FP), R1
	MOVD	old+16(FP), R2
	MOVD	$SYS_setitimer, R8
	SVC
	RET
setitimerLinux_darwin:
	// Unreachable: runtime.setitimer dispatches XNU hosts to
	// darwinSetitimer (signal_cosmo_xnu.go), which translates the
	// itimerval layout (Apple tv_usec is 32-bit) and calls Apple
	// libc setitimer resolved via dlsym - a raw SVC here would
	// SIGSYS anyway. Crash loudly if a new caller ever bypasses
	// the dispatch.
	MOVD	$0, R0
	MOVD	R0, (R0)
	RET

// runtime·sigreturn__sigaction is the sa_restorer trampoline the x86
// rt_sigaction ABI requires. arm64 has no sa_restorer, so setsig never
// takes its address here - but os_cosmo.go declares the function for
// both arches, and a declaration with no definition is a hole the
// linker only notices once something references it. It crashes rather
// than returning, because reaching it means the caller found that hole.
TEXT runtime·sigreturn__sigaction(SB),NOSPLIT,$0
	MOVD	$0xfa, R0
	MOVD	R0, (R0)
	RET

TEXT runtime·mincore(SB),NOSPLIT,$0-28
	CHECK_DARWIN(mincore_darwin)
	// Linux path
	MOVD	addr+0(FP), R0
	MOVD	n+8(FP), R1
	MOVD	dst+16(FP), R2
	MOVD	$SYS_mincore, R8
	SVC
	MOVW	R0, ret+24(FP)
	RET
mincore_darwin:
	// The Syslib has no mincore entry, but libSystem exports one and
	// osArchInit resolves it through dlsym like getpid above. The old
	// stub returned -1 unconditionally, and its one caller
	// (sysauxv's page-size probe, os_cosmo.go) reads a failure as "try
	// the next size" - so every probe failed and physPageSize fell back
	// to 256K. The APE loader supplies an auxv on macOS, so that probe
	// is not reached today; a wrong page size is not a thing to leave
	// lying behind a branch that might be.
	MOVD	runtime·cosmoDarwinMincoreFn(SB), R12
	CBZ	R12, mincore_darwin_none
	MOVD	addr+0(FP), R0
	MOVD	n+8(FP), R1
	MOVD	dst+16(FP), R2
	SUB	$16, RSP
	BL	(R12)
	ADD	$16, RSP
	// Apple's libc mincore returns 0 or -1 with errno; the Linux
	// syscall returns 0 or a negative errno. The caller only tests
	// against zero, so -1 carries the failure faithfully.
	MOVW	R0, ret+24(FP)
	RET
mincore_darwin_none:
	MOVW	$-1, R0
	MOVW	R0, ret+24(FP)
	RET

// func walltime() (sec int64, nsec int32)
TEXT runtime·walltime(SB),NOSPLIT,$24-12
	MOVD	RSP, R20	// R20 is unchanged by C code
	MOVD	RSP, R1

	MOVD	g_m(g), R21	// R21 = m

	// Set vdsoPC and vdsoSP for SIGPROF traceback.
	MOVD	m_vdsoPC(R21), R2
	MOVD	m_vdsoSP(R21), R3
	MOVD	R2, 8(RSP)
	MOVD	R3, 16(RSP)

	MOVD	$ret-8(FP), R2 // caller's SP
	MOVD	LR, m_vdsoPC(R21)
	MOVD	R2, m_vdsoSP(R21)

	MOVD	m_curg(R21), R0
	CMP	g, R0
	BNE	walltime_noswitch

	MOVD	m_g0(R21), R3
	MOVD	(g_sched+gobuf_sp)(R3), R1	// Set RSP to g0 stack

walltime_noswitch:
	SUB	$16, R1
	BIC	$15, R1	// Align for C code
	MOVD	R1, RSP

	CHECK_DARWIN(walltime_darwin)
	// Linux path: Use syscall directly
	MOVW	$CLOCK_REALTIME, R0
	MOVD	RSP, R1
	MOVD	$SYS_clock_gettime, R8
	SVC
	B	walltime_finish

walltime_darwin:
	// macOS path: call Syslib clock_gettime
	MOVD	runtime·__syslib(SB), R9
	MOVD	24(R9), R12
	MOVW	$CLOCK_REALTIME, R0
	MOVD	RSP, R1		// timespec pointer
	BL	(R12)

walltime_finish:
	MOVD	0(RSP), R3	// sec
	MOVD	8(RSP), R5	// nsec

	MOVD	R20, RSP	// restore SP
	// Restore vdsoPC, vdsoSP
	MOVD	16(RSP), R1
	MOVD	R1, m_vdsoSP(R21)
	MOVD	8(RSP), R1
	MOVD	R1, m_vdsoPC(R21)

	MOVD	R3, sec+0(FP)
	MOVW	R5, nsec+8(FP)
	RET

TEXT runtime·nanotime1(SB),NOSPLIT,$24-8
	MOVD	RSP, R20	// R20 is unchanged by C code
	MOVD	RSP, R1

	MOVD	g_m(g), R21	// R21 = m

	// Set vdsoPC and vdsoSP for SIGPROF traceback.
	MOVD	m_vdsoPC(R21), R2
	MOVD	m_vdsoSP(R21), R3
	MOVD	R2, 8(RSP)
	MOVD	R3, 16(RSP)

	MOVD	$ret-8(FP), R2 // caller's SP
	MOVD	LR, m_vdsoPC(R21)
	MOVD	R2, m_vdsoSP(R21)

	MOVD	m_curg(R21), R0
	CMP	g, R0
	BNE	nanotime_noswitch

	MOVD	m_g0(R21), R3
	MOVD	(g_sched+gobuf_sp)(R3), R1	// Set RSP to g0 stack

nanotime_noswitch:
	SUB	$16, R1
	BIC	$15, R1
	MOVD	R1, RSP

	CHECK_DARWIN(nanotime_darwin)
	// Linux path: Use syscall directly
	MOVW	$CLOCK_MONOTONIC, R0
	MOVD	RSP, R1
	MOVD	$SYS_clock_gettime, R8
	SVC
	B	nanotime_finish

nanotime_darwin:
	// Apple's clock_gettime resolves to a MICROSECOND, so a caller that
	// times its own work reads the same instant many times over. A
	// timing-jitter entropy source degenerates on that, and crypto's
	// repetition-count health test fails. clock_gettime_nsec_np is what
	// upstream darwin Go calls and it answers in nanoseconds, so take it
	// when osArchInit resolved it.
	MOVD	runtime·cosmoDarwinClockNsecFn(SB), R12
	CBZ	R12, nanotime_darwin_ts
	MOVW	$CLOCK_UPTIME_RAW_APPLE, R0
	BL	(R12)
	CBZ	R0, nanotime_darwin_ts	// 0 is its only failure report
	MOVD	R0, R5			// whole reading, in nanoseconds
	MOVD	ZR, R3			// no seconds to scale
	B	nanotime_have

nanotime_darwin_ts:
	// Fallback: Syslib clock_gettime with the APPLE monotonic clockid.
	// Apple CLOCK_MONOTONIC (6) matches Linux CLOCK_MONOTONIC semantics
	// most closely: monotonic since boot and NTP-slewed.
	// Zero the result slots first so that even a double failure below
	// yields 0 rather than uninitialized stack memory.
	MOVD	ZR, 0(RSP)
	MOVD	ZR, 8(RSP)
	MOVD	runtime·__syslib(SB), R9
	MOVD	24(R9), R12
	MOVW	$CLOCK_MONOTONIC_APPLE, R0
	MOVD	RSP, R1		// timespec pointer
	BL	(R12)
	CBZ	R0, nanotime_finish
	// clock_gettime(CLOCK_MONOTONIC) failed (should not happen on any
	// supported macOS). Fall back to CLOCK_REALTIME (0 on both Linux
	// and Apple) rather than returning uninitialized stack values.
	MOVD	runtime·__syslib(SB), R9
	MOVD	24(R9), R12
	MOVW	$CLOCK_REALTIME, R0
	MOVD	RSP, R1
	BL	(R12)

nanotime_finish:
	MOVD	0(RSP), R3	// sec
	MOVD	8(RSP), R5	// nsec

nanotime_have:
	MOVD	R20, RSP	// restore SP
	MOVD	16(RSP), R1
	MOVD	R1, m_vdsoSP(R21)
	MOVD	8(RSP), R1
	MOVD	R1, m_vdsoPC(R21)

	// sec is in R3, nsec in R5
	// return nsec in R3
	MOVD	$1000000000, R4
	MUL	R4, R3
	ADD	R5, R3
	// DEBUG: exit 68 - nanotime1 return
	// MOVD	$68, R0
	// MOVD	runtime·__syslib(SB), R9
	// MOVD	224(R9), R12
	// BL	(R12)
	MOVD	R3, ret+0(FP)
	RET

TEXT runtime·rtsigprocmask(SB),NOSPLIT,$0-28
	CHECK_DARWIN(rtsigprocmask_darwin)
	// Linux path
	MOVW	how+0(FP), R0
	MOVD	new+8(FP), R1
	MOVD	old+16(FP), R2
	MOVW	size+24(FP), R3
	MOVD	$SYS_rt_sigprocmask, R8
	SVC
	CMN	$4095, R0
	BCC	rtsigprocmask_done
	MOVD	$0, R0
	MOVD	R0, (R0)	// crash
rtsigprocmask_done:
	RET
rtsigprocmask_darwin:
	// Unreachable: runtime.sigprocmask dispatches XNU hosts to
	// darwinSigprocmask (signal_cosmo_xnu.go), which translates the
	// `how` values, the sigset width AND the signal numbering that a
	// raw pthread_sigmask call here would get wrong. Crash loudly if
	// a new caller ever bypasses the dispatch.
	MOVD	$0, R0
	MOVD	R0, (R0)
	RET

TEXT runtime·rt_sigaction(SB),NOSPLIT,$0-36
	CHECK_DARWIN(rt_sigaction_darwin)
	// Linux path
	MOVD	sig+0(FP), R0
	MOVD	new+8(FP), R1
	MOVD	old+16(FP), R2
	MOVD	size+24(FP), R3
	MOVD	$SYS_rt_sigaction, R8
	SVC
	MOVW	R0, ret+32(FP)
	RET
rt_sigaction_darwin:
	// Unreachable: sysSigaction dispatches XNU hosts to darwinSigaction
	// (signal_cosmo_xnu.go), the Apple sigaction translation layer.
	// Report ENOSYS (a caller would throw) instead of the old silent
	// fake-success if a new path ever bypasses the dispatch.
	MOVW	$-38, R0
	MOVW	R0, ret+32(FP)
	RET

TEXT runtime·sigfwd(SB),NOSPLIT,$0-32
	MOVW	sig+8(FP), R0
	CHECK_DARWIN(sigfwd_darwin)
sigfwd_call:
	MOVD	info+16(FP), R1
	MOVD	ctx+24(FP), R2
	MOVD	fn+0(FP), R11
	BL	(R11)
	RET
sigfwd_darwin:
	// A forwarded handler is foreign code expecting the host's ABI:
	// info and ctx are already Apple-native (never translated), so
	// hand it the APPLE signal number too. sig is the runtime's Linux
	// number; unmapped numbers cannot get here (no handler could have
	// been installed for them).
	CMPW	$65, R0
	BHS	sigfwd_call
	MOVD	$runtime·cosmoSigL2ATab(SB), R9
	MOVBU	(R9)(R0), R0
	B	sigfwd_call

// Called from c-abi, R0: sig, R1: info, R2: cxt
TEXT runtime·sigtramp(SB),NOSPLIT|TOPFRAME,$176
	// Save callee-save registers in the case of signal forwarding.
	SAVE_R19_TO_R28(8*4)
	SAVE_F8_TO_F15(8*14)

	// On XNU hosts the kernel delivered an APPLE signal number; the
	// runtime thinks in Linux numbers everywhere (sigtable, sigsend,
	// masks), so translate before any Go code sees it. info and ctx
	// stay Apple-native: sigctxt's accessors are host-aware.
	MOVW	runtime·__hostos(SB), R9
	CMPW	$HOSTXNU, R9
	BNE	sigtramp_signum_ok
	CMPW	$32, R0
	BHS	sigtramp_ignore		// out of table: no Linux meaning
	MOVD	$runtime·cosmoSigA2LTab(SB), R9
	MOVBU	(R9)(R0), R0
	CBZW	R0, sigtramp_ignore	// SIGEMT/SIGINFO: no Linux number
sigtramp_signum_ok:

	// this might be called in external code context,
	// where g is not set.
	// first save R0, because runtime·load_g will clobber it
	MOVW	R0, 8(RSP)
	MOVBU	runtime·iscgo(SB), R0
	CBZ	R0, 2(PC)
	BL	runtime·load_g(SB)

	// Restore signum to R0.
	MOVW	8(RSP), R0
	// R1 and R2 already contain info and ctx, respectively.
	MOVD	$runtime·sigtrampgo<ABIInternal>(SB), R3
	BL	(R3)

sigtramp_ignore:
	// Restore callee-save registers.
	RESTORE_R19_TO_R28(8*4)
	RESTORE_F8_TO_F15(8*14)

	RET

TEXT runtime·cgoSigtramp(SB),NOSPLIT|NOFRAME,$0
	B	runtime·sigtramp(SB)

TEXT runtime·mmap(SB),NOSPLIT,$0
	CHECK_DARWIN(mmap_darwin)
	// Linux path
	MOVD	addr+0(FP), R0
	MOVD	n+8(FP), R1
	MOVW	prot+16(FP), R2
	MOVW	flags+20(FP), R3
	MOVW	fd+24(FP), R4
	MOVW	off+28(FP), R5

	MOVD	$SYS_mmap, R8
	SVC
	CMN	$4095, R0
	BCC	mmap_ok
	NEG	R0,R0
	MOVD	$0, p+32(FP)
	MOVD	R0, err+40(FP)
	RET
mmap_ok:
	MOVD	R0, p+32(FP)
	MOVD	$0, err+40(FP)
	RET
mmap_darwin:
	// macOS path: call Syslib mmap
	// Save LR
	MOVD	LR, R19
	MOVD	runtime·__syslib(SB), R9
	CMP	$0, R9
	BEQ	mmap_darwin_nosyslib
	MOVD	40(R9), R12              // mmap function pointer
	CMP	$0, R12
	BEQ	mmap_darwin_nommap

	// Load all arguments BEFORE any stack manipulation
	// R0-R5 will hold the mmap arguments
	MOVD	addr+0(FP), R0
	MOVD	n+8(FP), R1
	MOVW	prot+16(FP), R2
	MOVW	flags+20(FP), R3
	MOVW	fd+24(FP), R4
	MOVWU	off+28(FP), R5

	// Translate Linux flags to macOS flags:
	// Linux MAP_ANONYMOUS = 0x20, macOS MAP_ANON = 0x1000
	AND	$0x20, R3, R6            // Extract MAP_ANONYMOUS bit
	CMP	$0, R6
	BEQ	mmap_darwin_no_anon
	AND	$~0x20, R3, R3           // Clear Linux MAP_ANONYMOUS
	ORR	$0x1000, R3, R3          // Set macOS MAP_ANON
mmap_darwin_no_anon:

	// Sign-extend fd for -1 to become proper 64-bit -1
	SXTW	R4, R4

	// Now save R0-R5 and R12 to stack, then align stack
	MOVD	RSP, R7                  // R7 = original SP
	SUB	$80, RSP                 // Allocate space for saved values + alignment
	MOVD	RSP, R6
	AND	$~15, R6, R6
	MOVD	R6, RSP                  // RSP now aligned

	// Save original SP, mmap pointer, and all arguments
	MOVD	R7, (RSP)                // [RSP+0] = original SP
	MOVD	R12, 8(RSP)              // [RSP+8] = mmap function pointer
	MOVD	R0, 16(RSP)              // [RSP+16] = addr
	MOVD	R1, 24(RSP)              // [RSP+24] = n
	MOVD	R2, 32(RSP)              // [RSP+32] = prot
	MOVD	R3, 40(RSP)              // [RSP+40] = flags (translated)
	MOVD	R4, 48(RSP)              // [RSP+48] = fd
	MOVD	R5, 56(RSP)              // [RSP+56] = off

	// Reload arguments from stack and call mmap
	MOVD	16(RSP), R0
	MOVD	24(RSP), R1
	MOVD	32(RSP), R2
	MOVD	40(RSP), R3
	MOVD	48(RSP), R4
	MOVD	56(RSP), R5
	MOVD	8(RSP), R12

	// Load all arguments from stack for the mmap call
	MOVD	16(RSP), R0              // addr from stack
	MOVD	24(RSP), R1              // n from stack
	MOVD	32(RSP), R2              // prot from stack
	MOVD	40(RSP), R3              // flags from stack (translated)
	MOVD	48(RSP), R4              // fd from stack
	MOVD	56(RSP), R5              // off from stack

	BL	(R12)                        // Call mmap

	// R0 now contains mmap result
	// Save result and restore stack
	MOVD	R0, R6                   // Save result in R6
	MOVD	(RSP), R7                // Original SP
	MOVD	R7, RSP                  // Restore SP
	MOVD	R19, LR                  // Restore LR

	// Check for error: if R6 >= -4095 (unsigned), it's an error (-errno)
	CMN	$4095, R6
	BCC	mmap_darwin_ok

	// Error case: syslib mmap returned -errno with an APPLE errno.
	// Translate to the Linux value Go compares against.
	NEG	R6, R6
	MOVD	R6, R0
	BL	runtime·cosmo_xlat_errno_r0(SB)
	MOVD	$0, p+32(FP)
	MOVD	R0, err+40(FP)
	RET

mmap_darwin_ok:
	MOVD	R6, p+32(FP)
	MOVD	$0, err+40(FP)
	RET
mmap_darwin_nosyslib:
	MOVD	$0, p+32(FP)
	MOVD	$12, R0
	MOVD	R0, err+40(FP)
	RET
mmap_darwin_nommap:
	MOVD	$0, p+32(FP)
	MOVD	$12, R0
	MOVD	R0, err+40(FP)
	RET

TEXT runtime·munmap(SB),NOSPLIT,$0
	CHECK_DARWIN(munmap_darwin)
	// Linux path
	MOVD	addr+0(FP), R0
	MOVD	n+8(FP), R1
	MOVD	$SYS_munmap, R8
	SVC
	CMN	$4095, R0
	BCC	munmap_cool
	MOVD	R0, 0xf0(R0)
munmap_cool:
	RET
munmap_darwin:
	MOVD	runtime·__syslib(SB), R9
	MOVD	240(R9), R12
	MOVD	addr+0(FP), R0
	MOVD	n+8(FP), R1
	SUB	$16, RSP
	BL	(R12)
	ADD	$16, RSP
	CMN	$4095, R0
	BCC	munmap_darwin_cool
	MOVD	R0, 0xf0(R0)
munmap_darwin_cool:
	RET

TEXT runtime·madvise(SB),NOSPLIT,$0-28
	CHECK_DARWIN(madvise_darwin)
	// Linux path
	MOVD	addr+0(FP), R0
	MOVD	n+8(FP), R1
	MOVW	flags+16(FP), R2
	MOVD	$SYS_madvise, R8
	SVC
	MOVW	R0, ret+24(FP)
	RET
madvise_darwin:
	// The Syslib has no madvise entry, but libSystem exports one and
	// osArchInit resolves it through dlsym, like mincore below. The old
	// stub answered 0 without advising anything, so MADV_DONTNEED and
	// MADV_FREE never reached the kernel and the heap kept every page it
	// had ever touched.
	MOVD	runtime·cosmoDarwinMadviseFn(SB), R12
	CBZ	R12, madvise_darwin_none
	// The advice numbers agree only up to MADV_DONTNEED (4). Linux
	// MADV_FREE is 8, which Apple numbers 5 and spends on
	// MADV_FREE_REUSE instead, so a forward would advise the wrong
	// thing. Anything else is Linux-only (MADV_HUGEPAGE and friends)
	// and fails rather than naming an unrelated Apple advice.
	MOVW	flags+16(FP), R2
	CMPW	$8, R2			// Linux MADV_FREE
	BNE	madvise_darwin_range
	MOVW	$5, R2			// Apple MADV_FREE
	B	madvise_darwin_call
madvise_darwin_range:
	CMPW	$4, R2			// 0..4 are the same on both
	BHI	madvise_darwin_none
madvise_darwin_call:
	MOVD	addr+0(FP), R0
	MOVD	n+8(FP), R1
	SUB	$16, RSP
	BL	(R12)
	ADD	$16, RSP
	// Apple's libc madvise returns 0 or -1 with errno. Every caller here
	// tests against zero only, so -1 carries the failure faithfully.
	MOVW	R0, ret+24(FP)
	RET
madvise_darwin_none:
	MOVW	$-1, R0
	MOVW	R0, ret+24(FP)
	RET

// int64 futex(int32 *uaddr, int32 op, int32 val,
//	struct timespec *timeout, int32 *uaddr2, int32 val2);
TEXT runtime·futex(SB),NOSPLIT,$0
	CHECK_DARWIN(futex_darwin)
	// Linux path
	MOVD	addr+0(FP), R0
	MOVW	op+8(FP), R1
	MOVW	val+12(FP), R2
	MOVD	ts+16(FP), R3
	MOVD	addr2+24(FP), R4
	MOVW	val3+32(FP), R5
	MOVD	$SYS_futex, R8
	SVC
	MOVW	R0, ret+40(FP)
	RET
futex_darwin:
	// Unreachable. cosmo/arm64 builds lock_sema.go, so an M parks on the
	// Syslib's pthread condition variables, and futexsleep/futexwakeup
	// (os_cosmo.go) branch on isdarwin() before they reach here. A crash
	// poke rather than an errno: a caller that enters this assembly
	// directly has found a hole, and an ENOSYS would let it pass.
	MOVD	$0xf9, R0
	MOVD	R0, (R0)
	MOVW	R0, ret+40(FP)
	RET

// int64 clone(int32 flags, void *stk, M *mp, G *gp, void (*fn)(void));
TEXT runtime·clone(SB),NOSPLIT,$0
	CHECK_DARWIN(clone_darwin)
	// Linux path
	MOVW	flags+0(FP), R0
	MOVD	stk+8(FP), R1

	// Copy mp, gp, fn off parent stack for use by child.
	MOVD	mp+16(FP), R10
	MOVD	gp+24(FP), R11
	MOVD	fn+32(FP), R12

	MOVD	R10, -8(R1)
	MOVD	R11, -16(R1)
	MOVD	R12, -24(R1)
	MOVD	$1234, R10
	MOVD	R10, -32(R1)

	MOVD	$SYS_clone, R8
	SVC

	// In parent, return.
	CMP	ZR, R0
	BEQ	clone_child
	MOVW	R0, ret+40(FP)
	RET
clone_child:

	// In child, on new stack.
	MOVD	-32(RSP), R10
	MOVD	$1234, R0
	CMP	R0, R10
	BEQ	clone_good
	MOVD	$0, R0
	MOVD	R0, (R0)	// crash

clone_good:
	// Initialize m->procid to Linux tid
	MOVD	$SYS_gettid, R8
	SVC

	MOVD	-24(RSP), R12     // fn
	MOVD	-16(RSP), R11     // g
	MOVD	-8(RSP), R10      // m

	CMP	$0, R10
	BEQ	clone_nog
	CMP	$0, R11
	BEQ	clone_nog

	MOVD	R0, m_procid(R10)

	// In child, set up new stack
	MOVD	R10, g_m(R11)
	MOVD	R11, g

clone_nog:
	// Call fn
	MOVD	R12, R0
	BL	(R0)

	// It shouldn't return. If it does, exit that thread.
	MOVW	$111, R0
clone_again:
	MOVD	$SYS_exit, R8
	SVC
	B	clone_again	// keep exiting

clone_darwin:
	// macOS: use pthread_create instead of clone
	// Get pthread_create from syslib (offset 72)
	MOVD	runtime·__syslib(SB), R9
	CBZ	R9, clone_darwin_fail
	MOVD	72(R9), R12
	CBZ	R12, clone_darwin_fail

	// pthread_create signature:
	// int pthread_create(pthread_t *thread, const pthread_attr_t *attr,
	//                    void *(*start_routine)(void *), void *arg)
	//
	// We need to create a thread that runs mstart with the new m.
	// For pthread, we'll use mstart_stub_cosmo which expects mp in the argument.

	// Clone args: flags+0, stk+8, mp+16, gp+24, fn+32
	// Load mp BEFORE modifying RSP (FP offsets may be affected by RSP changes)
	MOVD	mp+16(FP), R19		// R19 = mp (callee-saved, will survive BL)

	// Allocate space for pthread_t and save callee-saves we'll use
	SUB	$48, RSP
	STP	(R19, R20), 32(RSP)	// Save R19 (mp) and R20 (unused but paired)

	MOVD	RSP, R0			// &thread (first 16 bytes)
	MOVD	$0, R1			// attr = NULL (default)
	MOVD	$runtime·mstart_stub_cosmo(SB), R2	// start_routine
	MOVD	R19, R3			// arg = mp

	BL	(R12)			// pthread_create

	// Restore callee-saves
	LDP	32(RSP), (R19, R20)
	ADD	$48, RSP

	// pthread_create returns 0 on success, error code on failure
	// clone returns child tid on success (> 0), negative errno on failure
	CMP	$0, R0
	BNE	clone_darwin_fail

	// Return a fake positive tid
	MOVW	$1, R0
	MOVW	R0, ret+40(FP)
	RET

clone_darwin_fail:
	MOVW	$-38, R0	// ENOSYS
	MOVW	R0, ret+40(FP)
	RET

// mstart_stub_cosmo is the entry point for threads created with pthread_create
// It receives mp as the argument and sets up the thread to run mstart
// Matches the structure of darwin's mstart_stub
TEXT runtime·mstart_stub_cosmo(SB),NOSPLIT,$160
	// R0 points to the m.
	// We are already on m's g0 stack (provided by pthread).
	// This matches darwin's mstart_stub exactly.

	// Save callee-save registers.
	SAVE_R19_TO_R28(8)
	SAVE_F8_TO_F15(88)

	MOVD	m_g0(R0), g
	BL	runtime·save_g(SB)

	BL	runtime·mstart(SB)

	// Restore callee-save registers.
	RESTORE_R19_TO_R28(8)
	RESTORE_F8_TO_F15(88)

	// Go is all done with this OS thread.
	// Tell pthread everything is ok (we never join with this thread, so
	// the value here doesn't really matter).
	MOVD	$0, R0

	RET

// sigaltstackLinux is the Linux-host half of runtime.sigaltstack; the
// darwin half is darwinSigaltstack in signal_cosmo_xnu.go (Apple's
// stack_t layout and SS_DISABLE value differ, so the struct cannot be
// passed through raw).
TEXT runtime·sigaltstackLinux(SB),NOSPLIT,$0
	MOVD	new+0(FP), R0
	MOVD	old+8(FP), R1
	MOVD	$SYS_sigaltstack, R8
	SVC
	CMN	$4095, R0
	BCC	sigaltstack_ok
	MOVD	$0, R0
	MOVD	R0, (R0)	// crash
sigaltstack_ok:
	RET

TEXT runtime·osyield(SB),NOSPLIT,$8
	CHECK_DARWIN(osyield_darwin)
	// Linux path
	MOVD	$SYS_sched_yield, R8
	SVC
	RET
osyield_darwin:
	// usleep(1), as upstream darwin. XNU's own yield (swtch_pri) holds
	// the caller at priority 0 for a quantum, so on a saturated host each
	// yield costs ~10ms.
	MOVW	$1, R0
	MOVW	R0, 8(RSP)
	BL	runtime·usleep(SB)
	RET

TEXT runtime·sched_getaffinity(SB),NOSPLIT,$0-28
	// Linux only - macOS doesn't have this
	CHECK_DARWIN(sched_getaffinity_darwin)
	MOVD	pid+0(FP), R0
	MOVD	len+8(FP), R1
	MOVD	buf+16(FP), R2
	MOVD	$SYS_sched_getaffinity, R8
	SVC
	MOVW	R0, ret+24(FP)
	RET
sched_getaffinity_darwin:
	// Return 1 CPU as default on macOS
	MOVW	$-38, R0	// ENOSYS
	MOVW	R0, ret+24(FP)
	RET

// int access(const char *name, int mode)
// Only reached from Android-specific runtime code today; on macOS raw
// SVC is not an option and no Syslib equivalent is wired up, so fail
// with ENOSYS explicitly rather than executing a roulette syscall
// (XNU dispatches on whatever happens to be in x16).
TEXT runtime·access(SB),NOSPLIT,$0-20
	CHECK_DARWIN(access_darwin)
	// Use faccessat on Linux
	MOVD	$AT_FDCWD, R0
	MOVD	name+0(FP), R1
	MOVW	mode+8(FP), R2
	MOVD	$SYS_faccessat, R8
	SVC
	MOVW	R0, ret+16(FP)
	RET
access_darwin:
	MOVW	$-38, R0	// -ENOSYS
	MOVW	R0, ret+16(FP)
	RET

// int connect(int fd, const struct sockaddr *addr, socklen_t len)
// Android-only callers; explicit ENOSYS on macOS (see access above).
TEXT runtime·connect(SB),NOSPLIT,$0-28
	CHECK_DARWIN(connect_darwin)
	MOVW	fd+0(FP), R0
	MOVD	addr+8(FP), R1
	MOVW	len+16(FP), R2
	MOVD	$SYS_connect, R8
	SVC
	MOVW	R0, ret+24(FP)
	RET
connect_darwin:
	MOVW	$-38, R0	// -ENOSYS
	MOVW	R0, ret+24(FP)
	RET

// int socket(int domain, int typ, int prot)
// Android-only callers; explicit ENOSYS on macOS (see access above).
TEXT runtime·socket(SB),NOSPLIT,$0-20
	CHECK_DARWIN(socket_darwin)
	MOVW	domain+0(FP), R0
	MOVW	typ+4(FP), R1
	MOVW	prot+8(FP), R2
	MOVD	$SYS_socket, R8
	SVC
	MOVW	R0, ret+16(FP)
	RET
socket_darwin:
	MOVW	$-38, R0	// -ENOSYS
	MOVW	R0, ret+16(FP)
	RET

// func sbrk0() uintptr
TEXT runtime·sbrk0(SB),NOSPLIT,$0-8
	// mallocinit calls this unconditionally. XNU has no brk; return 0
	// ("not implemented", matching stubs_nonlinux.go's contract)
	// instead of issuing a raw SVC whose result register is garbage.
	CHECK_DARWIN(sbrk0_darwin)
	// Implemented as brk(NULL).
	MOVD	$0, R0
	MOVD	$SYS_brk, R8
	SVC
	MOVD	R0, ret+0(FP)
	RET
sbrk0_darwin:
	MOVD	ZR, ret+0(FP)
	RET

// runtime·cosmo_xlat_oflags_r2 translates Linux open(2) flags in R2 into
// Apple flags in R2. Leaf; clobbers only R9 and R11, preserves all other
// registers, so it is BL-safe from any framed darwin openat path.
//
// Bit-by-bit mapping (Linux value as this port's syscall package defines
// it in zerrors_cosmo_arm64.go, which follows the arm64 kernel's
// asm-generic numbers -> Apple value):
//   0x3      access mode          -> unchanged (same encoding)
//   0x40     O_CREAT              -> 0x200
//   0x80     O_EXCL               -> 0x800
//   0x100    O_NOCTTY             -> 0x20000
//   0x200    O_TRUNC              -> 0x400
//   0x400    O_APPEND             -> 0x8
//   0x800    O_NONBLOCK           -> 0x4
//   0x1000   O_DSYNC              -> 0x400000
//   0x2000   O_ASYNC              -> 0x40
//   0x4000   O_DIRECTORY          -> 0x100000
//   0x8000   O_NOFOLLOW           -> 0x100
//   0x80000  O_CLOEXEC            -> 0x1000000
//   0x100000 __O_SYNC (O_SYNC hi) -> 0x80
// Stripped (no Apple equivalent; dropping beats passing garbage bits
// that Apple would interpret as unrelated flags):
//   0x10000 O_DIRECT, 0x20000 O_LARGEFILE (asm-generic numbers; before
//   wave 7 this port's arm64 userspace wrongly carried the amd64-style
//   O_DIRECTORY/O_NOFOLLOW in exactly these bits, which the arm64
//   Linux kernel reads as O_DIRECT/O_LARGEFILE - os.ReadDir failed
//   EINVAL on tmpfs), 0x40000 O_NOATIME, 0x200000 O_PATH (degrades to
//   a plain read-only open), 0x400000 __O_TMPFILE.
TEXT runtime·cosmo_xlat_oflags_r2(SB),NOSPLIT|NOFRAME,$0
	AND	$0x3, R2, R9
	TBZ	$6, R2, 2(PC)
	ORR	$0x200, R9, R9		// O_CREAT
	TBZ	$7, R2, 2(PC)
	ORR	$0x800, R9, R9		// O_EXCL
	TBZ	$8, R2, 2(PC)
	ORR	$0x20000, R9, R9	// O_NOCTTY
	TBZ	$9, R2, 2(PC)
	ORR	$0x400, R9, R9		// O_TRUNC
	TBZ	$10, R2, 2(PC)
	ORR	$0x8, R9, R9		// O_APPEND
	TBZ	$11, R2, 2(PC)
	ORR	$0x4, R9, R9		// O_NONBLOCK
	TBZ	$12, R2, 2(PC)
	ORR	$0x400000, R9, R9	// O_DSYNC
	TBZ	$13, R2, 2(PC)
	ORR	$0x40, R9, R9		// O_ASYNC
	TBZ	$14, R2, 2(PC)
	ORR	$0x100000, R9, R9	// O_DIRECTORY
	TBZ	$15, R2, 2(PC)
	ORR	$0x100, R9, R9		// O_NOFOLLOW
	TBZ	$19, R2, 2(PC)
	ORR	$0x1000000, R9, R9	// O_CLOEXEC
	TBZ	$20, R2, 2(PC)
	ORR	$0x80, R9, R9		// O_SYNC
	MOVD	R9, R2
	RET

// func cosmoXlatErrno(errno uintptr) uintptr
// Go-callable FP wrapper around cosmo_xlat_errno_r0 (register-based)
// so runtime Go code (netpoller, errno fetches) can use the shared
// Apple->Linux errno table.
TEXT runtime·cosmoXlatErrno(SB),NOSPLIT,$0-16
	MOVD	errno+0(FP), R0
	BL	runtime·cosmo_xlat_errno_r0(SB)
	MOVD	R0, ret+8(FP)
	RET

// runtime·cosmo_xlat_errno_r0 translates a positive Apple errno in R0 into
// the corresponding positive Linux errno in R0. Values outside 1..106 pass
// through unchanged. Leaf; clobbers only R9 and R11, so it is BL-safe from
// any darwin return path (callers are all non-leaf, so their prologue has
// already saved LR).
//
// The APE loader's Syslib functions run real Apple libc calls and report
// failure as -errno with APPLE errno numbers, while Go compares against
// LINUX errno values (Errno, EAGAIN, ...). The first 34 values agree; the
// BSD range diverges. See cosmo_errno_xlat_tab below for the full mapping.
TEXT runtime·cosmo_xlat_errno_r0(SB),NOSPLIT|NOFRAME,$0
	CMP	$107, R0
	BHS	errno_xlat_done
	MOVD	$runtime·cosmo_errno_xlat_tab(SB), R9
	MOVBU	(R9)(R0), R11
	MOVD	R11, R0
errno_xlat_done:
	RET

// The table itself is in sys_cosmo_errno.s, which carries no build-tag
// architecture: amd64's raw-XNU return path translates against the same
// 112 bytes, and two copies would drift the first time an entry was
// corrected.
