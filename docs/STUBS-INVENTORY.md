# Cosmo syscall-emulation stub inventory

What is still stubbed, lying, or unverified in the cosmo syscall emulation and runtime. A row leaves this file when the work is done and a green run proves it. Finished work does not belong here.

## 1. Silent "return success" stubs

These pretend to succeed while doing nothing, so a caller cannot tell the operation was skipped.

| # | Location | Behavior |
|---|----------|----------|
| 1 | `src/runtime/sys_cosmo_amd64.s` (`rt_sigaction` NT branch) | Answered success on NT with no signal machinery behind it. Fixed on this branch, unconfirmed: `sysSigaction` routes NT to `ntSigaction`, which records the handler, so the asm branch is unreachable and crashes rather than lies. |
| 2 | `src/runtime/sys_cosmo_amd64.s` (`rtsigprocmask_nt`) | Answered success on NT while blocking nothing, so a critical section that had masked every signal could still be reentered by one. Fixed on this branch, unconfirmed: the runtime keeps its own mask (`ntSigMask`), a blocked signal waits pending, and an unblock delivers what waited. |
| 3 | `src/runtime/sys_cosmo_arm64.s` (`madvise` darwin) | Answered 0 without advising anything, so `MADV_DONTNEED` and `MADV_FREE` never reached the kernel and the heap kept every page it had touched. Fixed on this branch, unconfirmed: `osArchInit` resolves Apple's madvise through dlsym, and the advice number is translated - the two systems agree only up to 4. |
| 4 | `src/net/interface_cosmo.go` (the interface table, on an NT host) | Linux reads netlink and Darwin reads the AF_ROUTE sysctl; NT wants `GetAdaptersAddresses`, which is not built. `interfacesServedHere` reports NT as unserved and the four `net` interface tests skip there, so nothing claims the machine has no interfaces. `NetlinkRIB` answers EAFNOSUPPORT on that host rather than an empty table. |

## 2. ENOSYS stubs

| # | Location | Behavior |
|---|----------|----------|
| 1 | `src/runtime/sys_cosmo_arm64.s` (`mincore` darwin) | Answered -1 always, so the page-size probe in `sysauxv` read every size as unsupported and `physPageSize` fell back to 256K. Fixed on this branch, unconfirmed: `osArchInit` resolves Apple's mincore through dlsym. |
| 2 | `src/internal/runtime/syscall/cosmo/asm_cosmo_amd64.s` (`*at` family) | The BSD numbers are in `syscall/zsysnum_darwin_amd64.go`, but each needs its `AT_*` flags translated - Linux `AT_SYMLINK_NOFOLLOW` is 0x100 against Apple's 0x20 - and the amd64 dispatch is assembly with no room for a table. |
| 3 | `internal/poll/sendfile_unix.go` | Carried no cosmo build tag, so `io.Copy` from a file to a socket never reached the syscall on any cosmo host. Fixed on this branch, unconfirmed: `net` and `internal/poll` carry the tag, `ntEmuSendfile` serves NT, and the runtimeprobe `sendfile` check is now hard on Windows. |
| 4 | `src/syscall/eventfd_cosmo.go` (`eventfd` off a Linux host) | A macOS host serves it over a socket pair, with the count in this process. A program this process starts gets a plain socket for an eventfd it inherits. `readv` and `writev` reach the socket and not the count. A Windows host has no eventfd. |
| 6 | `src/syscall/procfs_cosmo.go` (`/proc` on a macOS host) | Serves the files docs/PLATFORM-STATUS.md lists and answers ENOENT for the rest. Not served. `/proc/stat` has no `ctxt` or `procs_running` line, because macOS reports neither. A Windows host serves no `/proc` path except `/proc/self/auxv`. |
| 7 | `src/internal/runtime/syscall/cosmo/file_cosmo_arm64.go` (pty requests on macOS) | `TIOCSPTLCK` with a nonzero argument is EINVAL: Apple has no request that locks a pty again. `TIOCGPTLCK` is ENOSYS: Apple has no request that reads the lock. `TIOCSETD` takes the terminal discipline alone. A size or a termios request on a master whose slave no process has opened is ENOTTY, which is the kernel's own answer. |
| 8 | `src/internal/runtime/syscall/cosmo/socket_msg_cosmo.go` (control records and message flags on macOS) | Only an `SCM_RIGHTS` record crosses. A send drops a record of any level but `SOL_SOCKET`, so `IP_PKTINFO` and `IP_TOS` records do not reach the host, and a receive reports none. `SCM_CREDENTIALS` is EOPNOTSUPP. A flag Apple has no equal of is EINVAL. |
| 9 | `src/internal/runtime/syscall/cosmo/exec_cosmo_arm64.go` (`waitid` on macOS) | A caller that asks for the rusage gets EINVAL: Apple's `waitid` has none, and no other call supplies it for a child that stays a zombie. `P_PIDFD` is EINVAL. A Windows host answers ENOSYS, and package os waits with `wait4` there. |
| 10 | `src/internal/runtime/syscall/cosmo/xsys_cosmo_arm64.go` (macOS) | `preadv2` and `pwritev2` with a flag are EOPNOTSUPP. `fadvise64` checks its arguments and advises nothing: Apple has no call that takes the advice. |
| 11 | `src/syscall/statx_cosmo.go` (macOS) | `statx` fills the fields of a stat. Its mask names no time of birth. |
| 12 | `src/syscall/sysinfo_cosmo.go` (macOS) | `sysinfo` reports no shared memory and no buffer memory. The host counts neither. |
| 13 | `src/internal/runtime/syscall/cosmo/xsys_cosmo_arm64.go` (macOS) | `clock_nanosleep` takes the realtime and the monotonic clock. Another clock is EINVAL. `syncfs` writes every file system, because Apple has no call for one. |
| 14 | `src/syscall/filerange_cosmo.go` (macOS) | `copy_file_range` moves the bytes with reads and writes. It shares no blocks between the files. |
| 18 | `src/syscall/memfd_cosmo.go` (macOS) | `memfd_create` makes a file with no name in the temporary directory. Its pages can go to the disk, and it takes no seal. Apple's shared memory object takes no read and no write, so it is not the file here. |
| 19 | `src/syscall/timerfd_cosmo.go` (macOS) | A timerfd is one end of a socket pair, and a goroutine waits for its time. `TFD_TIMER_CANCEL_ON_SET` is EINVAL. A timer on the realtime clock does not follow a change of that clock. |
| 20 | `src/internal/runtime/syscall/cosmo/emulate_cosmo_arm64.go` (scheduling on macOS) | The scheduling calls reach the calling thread only, and another id is ESRCH. `SCHED_FIFO` and `SCHED_RR` take Apple's priorities, which `sched_get_priority_min` and `sched_get_priority_max` report. |
| 21 | `src/internal/runtime/syscall/cosmo/emulate_cosmo_arm64.go` (ids on macOS) | `setresuid` and `setresgid` set the effective id alone, or every id when the superuser asks for one value. Another request is ENOSYS. `setfsuid` and `setfsgid` return the effective id and change nothing. |
| 22 | `src/internal/runtime/syscall/cosmo/emulate_cosmo_arm64.go` (message queues and semaphores on macOS) | `msgctl` removes a queue, and `semctl` takes every command but a stat and a set of the set. `semtimedop` with a time limit is ENOSYS. `MSG_EXCEPT` and `MSG_COPY` are EINVAL. |
| 23 | `src/internal/runtime/syscall/cosmo/emulate_cosmo_arm64.go` (futex on macOS) | `futex` takes `FUTEX_WAIT` and `FUTEX_WAKE`. Another operation is ENOSYS. A wake answers one when any thread woke, because Apple counts none. |
| 24 | `src/internal/runtime/syscall/cosmo/emulate_cosmo_arm64.go` (macOS) | `mlock2` locks every page now. `umount2` takes `MNT_FORCE`, and another flag is EINVAL. `getcpu` reports node zero. |
| 25 | `src/syscall/pipecalls_cosmo.go` (macOS) | `splice` reads the bytes and writes them. Bytes it read from a pipe and could not write are lost, where Linux leaves them in the pipe. `vmsplice` is a write of the memory. `tee` stays ENOSYS: nothing reads a pipe and leaves its bytes there. |
| 26 | `src/syscall/atcalls_cosmo.go` (macOS) | `openat2` opens a path with no rule about how it resolves. A request with such a rule is ENOSYS, which a caller with a fallback of its own looks for. `execveat` is an execve of the path its arguments name. |
| 15 | `src/internal/runtime/syscall/cosmo/xsys_cosmo_arm64.go` (shared memory on macOS) | `shmctl` removes a segment. A stat or a set of one is EINVAL, because the struct differs between the systems. `settimeofday` with a time zone and no time is EINVAL. |
| 16 | `src/internal/runtime/syscall/cosmo/thread_cosmo_arm64.go` (macOS) | `prctl` takes `PR_SET_NAME` and `PR_GET_NAME`. Every other option is EINVAL, which is what Linux answers to an option it does not know. A thread nobody named reads an empty name. `tgkill` to a thread of another process is EPERM. |
| 17 | `src/internal/runtime/syscall/cosmo/thread_cosmo_arm64.go` (macOS) | `sync_file_range` writes the data of the whole file, and it waits. `sched_getaffinity` and `sched_setaffinity` stay ENOSYS together: a Mac binds no process to a CPU, and a mask a program can read and not set misleads it. |
| 5 | `src/syscall/bigbuf_cosmo.go` (statfs on macOS-Intel) | `cosmo.Darwin()` is set only on the arm64 XNU path, so on macOS-Intel the statfs conversion never runs and the amd64 size guard answers EINVAL to every statfs and fstatfs. |

`src/internal/runtime/syscall/cosmo/testdata/darwin-unanswered.txt` lists every call of the Linux arm64 table that a macOS host answers ENOSYS to. Most of them have no meaning off a Linux kernel. `TestEveryLinuxCallIsServedOrListed` holds the list equal to the code. A call that gets a case leaves the list in the same change. It leaves the table of `src/cmd/internal/cosmoape/calls.go` with it. The linker names the calls of that table a program reaches.

docs/PLATFORM-STATUS.md has how. A number that is new in the table fails the test until it has a case or a line.

Of that list, golang.org/x/sys/unix issues these on Linux:

```
add_key adjtimex capget capset clock_adjtime delete_module
fanotify_init fanotify_mark finit_module fsconfig fsmount fsopen fspick
init_module kexec_file_load keyctl
memfd_secret mlockall mount mount_setattr move_mount mremap munlockall
name_to_handle_at open_by_handle_at open_tree perf_event_open
pidfd_getfd pidfd_open pidfd_send_signal pivot_root process_vm_readv
process_vm_writev ptrace reboot request_key sched_getaffinity sched_getattr sched_setaffinity
sched_setattr setns set_mempolicy signalfd4 syslog tee
unshare
```

## 3. Unverified paths

| # | Location | Behavior |
|---|----------|----------|
| 1 | `src/runtime/os_cosmo_nt_arm64.go` | **The Win32 layer is implemented on arm64; the boot path and the netpoller are not.** `sys_cosmo_nt_arm64.s` supplies the AAPCS64 `ntcall6`/`ntcall10` trampolines (TEB via `R18_PLATFORM`, the `SetLastError(0)` bracket), the thread start, the VEH/VCH thunks and the console/signal trampolines, and `os_cosmo_nt_ctx_arm64.go` supplies the `ARM64_NT_CONTEXT` record and the five operations preemption performs on it. Sourcing is upstream's own windows/arm64 port. Still throwing: `netpollinitNT` and friends, because they sit on the syscall-emulation layer, which is written against Linux **amd64** numbering — arm64 has no bare `stat`/`lstat`/`open`, its `struct stat` is 144 bytes rather than 128, and `O_DIRECTORY` differs. That split is its own job. **Still unreachable, and still enforced rather than asserted**: `iswindows` remains a constant `false` on arm64, because no APE boot stub sets `__hostos` there (`rt0_cosmo_nt_amd64.s` has no arm64 twin and the APE has no arm64 PE header), and `TestPlatformTableIsClosed` (`cmd/internal/cosmoape`, run unfiltered by the ubuntu leg) fails if a windows row for a non-amd64 arch is added to the linker's boot-mechanism table without the runtime to back it. |
| 3 | cgo on a macOS host (`runtime/cgo/gcc_cosmo.c`, `runtime/asm_arm64.s`) | Fixed on this branch, unconfirmed: XNU's context switch writes `TPIDR_EL0` (`set_thread_registers` in `osfmk/arm64/cswitch.s`), so arm64 keeps g and libcosmo's `x28` in Apple TSD slots off `TPIDRRO_EL0`. `TestCgoProbe` runs the probe on the macOS arm64 test leg. Nothing has run on macOS Intel: amd64 sets the GS base with `thread_fast_set_cthread_self` and keeps libcosmo's TIB at `gs:0x30`. libcosmo's `_start` now takes the APE loader's handoff, and `x_cgo_init` copies `__hostos` and `__syslib` to Go. See docs/CGO.md. |
| 4 | cgo on an NT host | Fixed on this branch, unconfirmed: the PE entry of a cgo image is libcosmo's `WinMain`, and its import directory is libcosmo's. `TestCgoProbe` runs the probe on the windows test leg. Wine cannot confirm it: libcosmo's own startup retries one fixed mapping forever under Wine, for any cosmocc program. See docs/CGO.md. |
| 2 | termios round trip | The conversion had never met a driver: the tables are unit-tested arithmetic, and the termios probe only proves the request reaches the kernel. Fixed on this branch, unconfirmed: the `pty` check opens `/dev/ptmx`, sets raw mode and reads it back, so it needs no controlling terminal. |
| 5 | `src/syscall/inotify_read_cosmo.go` (an instance past its process) | The read trap knows an instance by its descriptor number, and every duplicate in the process is registered. A descriptor passed across `exec` or over a socket reads raw socket bytes. docs/INOTIFY.md lists this with the other limits. |

## 4. The distribution suite under the cosmo port

`run.bash` runs `dist test` for the cosmo port on every CI leg. These are red.

| # | Package | Behavior |
|---|---------|----------|
| 0 | every package, on the windows leg | NO cosmo binary built from this tree runs on that host, fizzbuzz included: fat and thin alike die and write nothing. A REGRESSION, not a gap. A matrix bisect over this branch's own commits named it: master, `2b5c9490` and `e2f008f8` all build a fizzbuzz that prints on that runner, and `4e8ff115` - the commit that made GOOS and GOARCH variables - and every commit after it does not. It is a FAULT, not a throw: a leg that captured stderr read exit 139. The boot trace (`-tags cosmontdebug`) shows it reaching the end of `schedinit`: handles, ntResolve, ntBootInit, osinit, randinit, mallocinit, stkobjinit, goargs, goenvs, checkfds, gcinit. |
| 2 | `runtime`, on the ubuntu leg | Fixed on this branch, unconfirmed: `TestGoroutineProfile` took the process-wide barrier while `TestSpuriousWakeupsNeverHangSemasleep` waited on a subprocess, so both sat for the full ten minutes and the package timed out. It runs in a child process now. |
| 3 | `os` and `os/signal`, on a macOS host | Still red. Fixed on this branch, unconfirmed: `TestHostname` reads `kern.hostname` rather than a Linux-only `/proc` path, `TestMkdirStickyUmask` chmods the sticky bit on where mkdir drops it, and the three `Root` chmod tests reach Apple's fchmodat with the flag translated. |
| 4 | `runtime` and `internal/trace`, on a macOS host | Fixed on this branch, unconfirmed: `TestTraceStacks` compared against the darwin PORT's libc frames on a cosmo binary. |
| 6 | six packages, on a macOS host | Still red, and each one passes on the ubuntu leg, so every one is about the host rather than the port. |
| 5 | four packages fixed together, on a macOS host | Unconfirmed: `crypto/x509` accepted every certificate (see the security note below), `log/syslog`'s three failures were all `os.Hostname`, `mime` measured the runner's own database, `testing/iotest` shared the log package's globals, and `crypto/internal/fips140test`'s entropy source is timing jitter that Apple's microsecond `clock_gettime` flattened. |

