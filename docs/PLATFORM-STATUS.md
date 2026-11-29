# Per-platform runtime status (GOOS=cosmo)

Windows status (NT bring-up a later wave COMPLETE plus the LookPath fix - CI-verified by the runtimeprobe gauntlet on windows-latest, against binaries built on all platforms).

Basics: stdout/stderr (console CP_UTF8+VT), os.Args via GetCommandLineW, environment, os.Exit, VirtualAlloc memory, CreateThread Ms, WaitOnAddress futexes, KUSER clocks, NumCPU. Every user-level syscall routes through an NT emulation dispatcher (Linux numbers/errnos/structs in, Win32 out - src/runtime/os_cosmo_nt_sys.go). It covers process identity, ProcessPrng entropy, and the whole file I/O family with an fd table.

Os/exec: pipe2 over CreatePipe, blocking and non-pollable on purpose. A posix_spawn-style CreateProcessW path carries upstream-ported quoting and env block. The wait4 call packs the Linux wait-status protocol. Its exit status is `code<<8`. NTSTATUS crashes and encoded signal deaths of the form `0xC0DE0000|sig` decode as Linux termination signals. The pair exec.LookPath/exec.Command resolves names against the HOST-format PATH (src/os/exec/lp_cosmo.go: runtime host switch.

On NT a lp_windows.go port applies: '.' split, PATHEXT/.exe probing, ErrDot semantics, and case-INSENSITIVE PATH/PATHEXT env lookup. NT blocks spell "Path" while cosmo's os.Getenv stays exact-case. Unix hosts keep verbatim lp_unix behavior).

Sockets over classic synchronous winsock (non-overlapped WSASocketW, FIONBIO, AF_INET6 10<->23 and curated sockopt translation - SO_REUSEADDR is swallowed for AF_UNIX because msafd accepts it and afunix.sys then refuses bind - WSAE->errno map, SIO_UDP_CONNRESET disabled on UDP) with a WSAPoll readiness netpoller (netpoll_aix.go's level-triggered two-lock design. The wake channel is a connected loopback TCP pair because real NT may drop loopback UDP datagrams - a lost wake stalls the poller. Pipes stay non-pollable/blocking on purpose).

AF_UNIX pathname stream sockets over afunix.sys (sun_path through the path layer. Abstract names refused EINVAL. Wine's ws2_32 lacks AF_UNIX fully, so wine runs show exactly one red there while windows-latest proves it). Wave-3 socket growth added socketpair(2) over a loopback TCP pair dressed as unnamed AF_UNIX, and socket-kind dup(2). It also added sendmsg/recvmsg + readv/writev (net.Buffers) over WSASend/WSARecv. Pathname AF_UNIX carriers only, same user, both ends must be cosmo binaries.

The signal layer covers VEH-based sigpanic (SIGSEGV recover works), self-signals (kill/tkill with full delivery through sigtrampgo), and os/signal Notify. Async preemption works via SuspendThread/SetThreadContext injection (preempt ~180ms on the CI runner, upstream preemptM semantics). Signal deaths are encoded for the wait4 protocol, and SIGPROF-parity CPU profiling works. The ctrlbreak probe CI-proves the conhost-injected handler chain end to end.

File metadata followed (the metadata wave): utimensat, truncate, fchdir and linkat over SetFileTime, SetEndOfFile, GetFinalPathNameByHandleW+SetCurrentDirectoryW and CreateHardLinkW. As a result, os.Chtimes, os.Truncate, os.File.Chdir and os.Link work here. The runtimeprobe fsmeta check is a hard assertion on this host too.

Symlinks and the read-only attribute followed (2026-09-16, `os_cosmo_nt_link.go`). A symlink is created over CreateSymbolicLinkW. Readlink reads the substitute name through FSCTL_GET_REPARSE_POINT. Lstat and getdents64 report a name-surrogate reparse point as a link. Every fd kind duplicates over DuplicateHandle, through dup, dup2 and dup3. Unlink clears FILE_ATTRIBUTE_READONLY before DeleteFileW and takes a directory symlink.

Chmod carries the owner's write bit as that attribute, and stat reports it as 0555 against 0755. The temp directory is answered in the /c/ spelling Getwd and Executable use, so a path built under it compares equal to one read back.

What Windows cannot serve, all of it absent from upstream's own windows port as well: `prlimit64` is ENOSYS, because Windows has no counterpart. `fchmod` and `fchmodat` carry one bit, and `fchown`/`fchownat` have no unix ownership to change.

inotify is served over `ReadDirectoryChangesW` in `src/syscall/inotify_nt_cosmo.go`, so fsnotify's inotify backend works unchanged. One goroutine takes every directory's changes from a completion port. A watch on a file reads its parent directory, because NT reports changes only to a directory. Every host reports the same events: docs/INOTIFY.md.

**The binaries the NT suite starts are not APEs.** So `dist test` on each leg tests that host's own port. The windows leg tests `GOOS=windows`. The binaries it builds, copies and starts are native PEs from this fork's linker. `os/exec`'s TestCommand comes from `lp_windows_test.go`.

A cosmo build does not compile that file at all. The cosmo port's own coverage is `dats/checks/cosmo-tests.dats`, on the ubuntu leg.

Each property below decides whether NT starts such a PE. A test holds each.

**A test binary must start under a stripped environment.** The suite puts every package's tests in one binary. A cgo package rides in with them. The link therefore goes through gcc, and gcc names `libwinpthread-1.dll`. That DLL sits in mingw's own directory. Only PATH reaches it.

So `cmd/dist` links that binary against a static mingw runtime. What remains is `kernel32` and the CRT API sets, which the loader finds with no PATH at all. `os/exec`'s TestStrippedPathStartsAChild copies the binary and starts the copy. It uses an inherited PATH, the system directory alone, a dot, and an empty value. It logs every DLL the import table names. The loader reports a missing one only as `0xc0000135`, STATUS_DLL_NOT_FOUND.

`dats/test/nt-strippedpath.ps1` holds the other half. A copy of a system binary and a copy of an upstream gofmt each start under those same values. The host therefore stops no program by itself.

**The directory of the load config data must describe memory the image holds.** Windows 10 and later read that directory before they start an image. They answer one that points outside the image with ERROR_BAD_EXE_FORMAT. Under `-flto`, GNU ld writes it an address of `0xc0000000` and a size of zero. The image ends at `0x2c2000`. So `cmd/link` reads the image after an external link.

It zeroes an entry that names memory the image does not hold. A zero entry says the image carries no load config, which Windows accepts. `cmd/cgo/internal/swig`'s TestLinkUnderLTO builds one cgo call twice, plain and under `-flto`. It logs both headers and starts both. Neither swig nor C++ is needed to produce the defect. `dats/test/nt-lto.ps1` keeps the host side measured. gcc links C files under `-flto` here.

That result runs.

The probe `cmd/link` already carries for this cannot answer it. The probe links a program of its own. The defect needs the whole link to appear. So the probe reads a sound directory while the real link writes a bad one. Only the image answers for the image.

`os/exec` is upstream on this host, and a diff against go1.27.0 says so. Its startProcess is a passthrough to os.StartProcess wherever the build is not cosmo. Its addCriticalEnv differs only when the parent itself carries no SYSTEMROOT. The runner carries one. Env lookup on NT is case-insensitive. So the all-caps `SYSTEMROOT` key the cmd/go script harness copies does reach the child.

Wine reproduces neither property. It runs a cosmo APE as an NT host. It also runs the windows-targeted os/exec test binary green, TestCommand included. What wine leaves red is its own win32 gap, in Test64BitReturnStdCall and TestEnumWindows.

NT dispatches an exception on the stack of the goroutine that faulted. The frame it writes there holds the extended CPU state the host enabled. Its size belongs to the host: AVX-512 adds to it, and AMX makes it larger than a minimum goroutine stack. The runtime asks `InitializeContext` for that size at startup and reserves it below every goroutine stack. `exceptionStackReserve` does this for `GOOS=windows` and `ntExceptionStackReserve` does it for a cosmo APE on an NT host. A reserve smaller than the frame lets NT write below the stack, into the heap.

Upstream tracks this as golang/go issue 81238. The code here is the change proposed there. `TestExceptionStackReserve` in `runtime` checks the reserve against the host.

One fault on the NT leg has no proven cause. A frame that ran below its stack is the likely one. A `*testState` pointer read back as `0x1000000000000000` inside `testing.(*T).Parallel`. The fault address came through as `0xffffffffffffffff`. It landed right after TestStackGrowthCallback. That makes the repacked pclntab a candidate, because stack copying reads the funcdata that format moved.

It appeared one time and has not repeated.

A stdlib test branches on `runtime.GOOS`. On cosmo that is a readonly var naming the HOST. An NT runner therefore takes the windows expectations. The package under it compiled `path_unix.go`, whose tag is `unix || (js && wasm) || wasip1`, and cosmo is a unix. The test asks a unix build for windows behavior.

One such host switch is gone rather than fixed: `os.UserCacheDir` answers `$XDG_CACHE_HOME`, else `$HOME/.cache`, on every host. Upstream picks `$HOME/Library/Caches` on darwin, `%LocalAppData%` on NT and `$home/lib/cache` on plan9, which gives one binary a different cache on each machine it runs on. `go env GOCACHE` follows it, so the build cache lands in `~/.cache/go-build` everywhere.

`path/filepath` carries both readings in one file. `TestIsLocal` asks `testenv.GOOS`, the build-target constant. It appends nothing and passes. `TestLocalize` switches on `runtime.GOOS`, appends `winlocalizetests`, and fails on NUL. The durable fix is a host switch inside the package. `os/exec`'s `lp_cosmo.go` is the shape to copy.

Widening a build tag is not the fix.

The remainder of that red, by cause:

| what the failures say | what it is |
|---|---|
| `got broken pipe, expected errno 232` | NT answers a closed pipe with ERROR_NO_DATA, and cosmo maps it to EPIPE |
| `protocol not available` | sockopts NT does not serve |
| `The system cannot find the path specified` | the path layer |
| `unknown directive "MZqFpD='"` | a tool parses an APE's own header as source |
| `function not implemented` | ENOSYS stubs |
| `Mode = "-rwx------", want "-rw-------"` | NT has no unix mode bits |
| `os` and `os/exec` at 600s | neither fails. Both hang to the timeout |

Still missing on Windows: Windows/arm64 (the charter's step-one experiment ran 2026-07-21: WoA x86-64 emulation is FAIL-to-boot - deterministic pre-main SIGSEGV at 0x2000c9000. so native bring-up gains urgency). The DNS half of the 2026-07-20 outbound-HTTPS report is fixed - a cosmo build takes `dnsconfig_unix.go`, whose tag is `!windows`. It read a resolv.conf. The trust store was the same shape of gap one layer up, and is also fixed. Every path in crypto/x509's `root_cosmo.go` is a unix. Keyboard chords, window close, LOGOFF/SHUTDOWN, and group-targeted CTRL_C stay documented-not-asserted).

macOS ARM64 status: file I/O (create/read/write/stat/rename/remove), directory listing (os.ReadDir/filepath.WalkDir/os.RemoveAll via a getdents64 emulation over Apple's __getdirentries64), getpid/getppid, NumCPU, and the monotonic clock all work. Timers (time.Sleep/Ticker/After, context timeouts), TCP/UDP loopback sockets with deadlines, unix-domain stream (the abstract namespace is Linux-only and refused EINVAL), and readv/writev (net.Buffers) work too.

sendmsg/recvmsg with SCM_RIGHTS fd passing: msghdr/cmsghdr layouts differ - Linux 16-byte/8-aligned cmsg headers against Apple's. ReadMsgUnix/WriteMsgUnix work. MSG_CMSG_CLOEXEC is emulated via fcntl. Truncation-dropped fds are closed and never leaked. The runtimeprobe sendmsg/fdpass checks are mandatory on macOS.

SIGPROF CPU profiling: runtime/pprof and -test.cpuprofile deliver real samples on macOS hosts, over setitimer(ITIMER_PROF) through dlsym. The pthread parking wrappers record m.libcall* so samples inside pthread_cond_wait attribute to the Go call site. The runtimeprobe cpuprof check is mandatory here. SIGPIPE stays suppressed per-socket via SO_NOSIGPIPE, matching Go's EPIPE-error semantics.

As of wave 9 the darwin netpoller is a kqueue port of upstream netpoll_kqueue.go (kqueue/kevent via dlsym). M parking is upstream `os_darwin.go`'s `pthread_mutex`+`pthread_cond` design. The wave-9 "still missing on macOS hosts" backlog is closed - sendmsg/recvmsg and SIGPROF profiling were its last entries.

A profile taken on an arm64 macOS host names its own mapping one page above the image base. `cmd/pprof -disasm` then resolves no function.

`objTool.Open` computes `offset = mappingStart - loadAddress`. loadAddress is the first executable PT_LOAD's vaddr. On linux/amd64 both values are 0x100000000. The offset is 0 there. On darwin/arm64 the mapping reads 0x800001000 against 0x800000000. Every address moves by 0x1000.

`main.main` matches nothing.

The samples are correct. The profile still symbolizes main.main through the pclntab. Linux reads the real base from /proc/self/maps. The darwin path reports the text start instead. cmd/pprof's TestDisasm fails on that leg alone.

File metadata and system information followed (2026-09-02, the metadata wave): fsync, truncate/ftruncate, chmod/fchmod/fchmodat, chown/fchown/fchownat, fchdir, link/symlink, and chtimes (utimensat). The wave also added mkfifo, statfs/fstatfs, uname, getrlimit/setrlimit (prlimit64), get/setpriority, getpgid, get/setgroups, the. Everything the syscall package exposes and Apple can serve now works on macOS. The runtimeprobe fsmeta/sysinfo/sendfile checks are mandatory on macOS. A raw `Syscall` statfs or fstatfs with a Linux `Statfs_t` works too. That is the call golang.org/x/sys/unix makes.

`Syscall` converts the struct before it enters the syscall.

What Apple cannot serve. `Fchmodat` reports `EOPNOTSUPP` for `AT_SYMLINK_NOFOLLOW` on every host: the Linux syscall takes no flags, and one APE must not answer one call multiple ways. Linux `Statfs_t` fields have no Apple source - `Type` carries Apple's own filesystem-type number, and `Namelen` stays zero rather than carrying a guess. `Utsname.Domainname` stays empty for the same reason.

inotify is served over FSEvents in `src/syscall/inotify_fsevents_cosmo_arm64.go`, so fsnotify's inotify backend works unchanged and a watched directory costs no descriptor per child. Every host reports the same events: docs/INOTIFY.md.

Locking, durability and the terminal followed: flock, fdatasync, sync, getrusage, gettimeofday, and ioctl. The ioctl support covers the window-size and job-control requests. It also covers the termios family (TCGETS/TCSETS/TCSETSW/TCSETSF) through Apple's TIOCGETA/TIOCSETA. A program can therefore put a terminal into raw mode here. termios converts the struct as well as the request. Apple has 64-bit flag words against 32, and twenty control characters against nineteen at different indices. Apple keeps speeds in their own fields, not inside c_cflag.

Some bits collide: Linux IXON is Apple IXOFF.

**A program written for Linux reads a pty, the host's numbers and a terminal's input the Linux way, and a macOS host answers.** The syscall package serves all three before the call reaches the kernel. `golang.org/x/sys/unix` calls through the same `Syscall`. It gets the same answers.

A pty opens as it does on Linux. `TIOCSPTLCK` with a zero is Apple's grant and unlock. `TIOCGPTN` answers the number in Apple's name for the slave, and a path under `/dev/pts` opens that name: `/dev/pts/3` is `/dev/ttys003`. Apple's own requests still pass unchanged.

These control requests are served as well. The runtimeprobe `ttyctl` check runs the first a couple of rows on a pty and a pipe.

```
TCFLSH TCSBRK TCXONC TIOCOUTQ TIOCEXCL TIOCNXCL TIOCPKT TIOCSIG TIOCGPTPEER TIOCGETD TIOCSETD
FIONBIO FIOCLEX FIONCLEX
TIOCSTI TIOCSBRK TIOCCBRK TIOCMGET TIOCMSET TIOCMBIS TIOCMBIC
```

These calls about a session and about mapped memory are served too.

```
getsid TIOCGSID msync mlock munlock
fallocate preadv pwritev mincore
```

`golang.org/x/sys/unix` asks its process, its user and its thread with assembly that issues a system call instruction itself. Only a Linux host runs that instruction. `cmd/asm` rewrites those functions for this target, and they ask the host as package syscall does. The runtimeprobe `xsysraw` check runs that assembly in a child on every host.

`fallocate` goes through Apple's `F_PREALLOCATE` and `ftruncate`. It serves mode zero and `FALLOC_FL_KEEP_SIZE`. It refuses every other mode with `EOPNOTSUPP`, and a range inside a file that has a hole. This is because Apple has no call that fills a hole. The runtimeprobe `filecalls` check runs the last row.

The runtimeprobe `linuxcalls` check runs them, with a child that leads a session on a pty.

`ppoll` is a `select` over the same descriptors, because Apple's `poll` does not watch a device and a terminal is one. A terminal program therefore waits for a key and for its own wake-up pipe in one call. `select` sets the limits: a descriptor of 1024 or above is refused with EINVAL, a hangup shows as input on a descriptor that asked for input. The signal mask is not applied.

`/proc` is text built from libproc, sysctl and the Mach host calls, in the layout Linux writes:

| path | what it carries |
|---|---|
| `/proc/stat` | the summed and the per-processor times, and `btime` |
| `/proc/net/dev`, `/proc/<pid>/net/dev` | each interface's counters |
| `/proc/sys/kernel/{hostname,osrelease,ostype}` | what `uname` reports |
| `/proc/<pid>/{comm,cmdline,stat,status}` | the name, the arguments and the Linux `stat` and `status` text |
| `/proc/<pid>/{cwd,exe,root}`, `/proc/self/fd/<n>` | symbolic links |

`self` works wherever a pid does. A file is a snapshot taken at the open, handed over as a pipe. A reader that seeks back to sample again gets ESPIPE, not the old bytes.

What macOS does not report is left out, not made up. `/proc/stat` has no `ctxt` line, and none. Each time after idle on a cpu line is zero. `/proc/loadavg` names the reader alone as running and carries zero for the last pid. In `/proc/<pid>/stat` the session, the flags and every field after `rss` are zero, and the terminal is Apple's device number. A process of another user keeps its `/proc/<pid>` directory, with the paths every process has.

Its `cmdline`, `cwd` and what it uses answer EACCES, because macOS shows those to the owner and to root alone. Only this process's `fd` directory is served.

A path this table does not list is ENOENT, as it is on a Linux kernel built without that file. docs/STUBS-INVENTORY.md lists the ones a program is most likely to ask for.

A unix stream socket gets the buffer sizes Linux gives one. macOS starts such a socket at 8 KiB, where a `sendmsg` of a larger message returns a short count. A program that sends a request in one call then loses its end. The darwin `socket` and `socketpair` set `SO_SNDBUF` and `SO_RCVBUF` to Linux's default. A socket `accept` returns takes the listener's. The runtimeprobe `unixbuf` check holds it.

A program that issues the message calls itself gets the Linux contract, as golang.org/x/sys/unix and golang.org/x/net do. The header carries a Linux address and Linux control records. The flags are Linux flags. `sendmmsg` and `recvmmsg` are a loop over the single calls, and `MSG_WAITFORONE` waits for the first message alone. The runtimeprobe `rawmsg` check holds it.

```
SYS_SENDMSG  SYS_RECVMSG  SYS_SENDMMSG  SYS_RECVMMSG
```

`eventfd` and `eventfd2` are served. The descriptor is one end of a socket pair, and a read or a write of it works on a count this process keeps. A duplicate of the descriptor names the same count. The runtimeprobe `eventfd` check holds it.

`uname` with a Linux `utsname` is served for a caller that issues it through `RawSyscall`, as golang.org/x/sys/unix does. Each field comes from the `sysctl` value Apple's own `uname` reads. The runtimeprobe `rawuname` check compares it with `syscall.Uname`.

`waitid` is served over Apple's own. The options take Linux values, `WNOWAIT` among them, and the record of the child has the Linux layout with a Linux signal number in it. Package os waits this way before it reaps a child, as it does on Linux. The runtimeprobe `waitid` check holds it.

These calls go to their equal in Apple's libc. `statx` and `sysinfo` are built from a stat and from the readings `/proc` is served from. The runtimeprobe `xsyscalls` check holds them. docs/STUBS-INVENTORY.md has what each leaves out, and the calls that still have no answer.

```
exit_group  clock_getres  times  getitimer  setitimer  fadvise64  preadv2  pwritev2
fsetxattr  fgetxattr  flistxattr  removexattr  lremovexattr  fremovexattr  statx  sysinfo
```

A Mac has no one equal of the calls below, and each is built from what it has. `clock_nanosleep` to a point in time reads the clock and sleeps for the rest. `rt_sigprocmask` changes the mask of the calling thread, in Linux signal numbers. `copy_file_range` copies between regular files. `close_range` works on the descriptors that are open. The same check holds them.

```
clock_nanosleep  syncfs  rt_sigprocmask  copy_file_range  close_range
```

System V shared memory goes to Apple's own calls, and so do the calls that set the name and the time of the host. The same check holds them. It asks for nothing only root may do.

```
shmget  shmat  shmdt  shmctl  sethostname  setdomainname  settimeofday  clock_settime
```

The calls about a thread and its process are served too. The id of a thread is its `pthread_t`, so `tkill` and `tgkill` reach a thread of this process over `pthread_kill`. `getresuid` and `getresgid` read the saved id from `proc_pidinfo`. `prctl` names the calling thread and reads that name back. The same check holds them. A Mac binds no process to a CPU, so `sched_getaffinity` and `sched_setaffinity` both stay unanswered there.

```
getrlimit  setrlimit  getresuid  getresgid  prctl  faccessat2  sync_file_range
tkill  tgkill  rt_sigpending  sched_yield
```

More calls have an answer the host makes from other calls of its own. A timerfd is one end of a socket pair. A goroutine writes to the pair when the time comes, so a poll sees the timer. `memfd_create` makes a file with no name in the temporary directory. `futex` waits and wakes over Apple's wait on an address. The scheduling calls set and read the policy of the calling thread over `pthread_setschedparam`.

The message queue and the semaphore calls go to Apple's own. A socket takes `SO_RCVTIMEO` and `SO_SNDTIMEO`. docs/STUBS-INVENTORY.md has what each one leaves out.

```
timerfd_create  timerfd_settime  timerfd_gettime  memfd_create  futex
sched_getscheduler  sched_setscheduler  sched_getparam  sched_setparam
sched_get_priority_max  sched_get_priority_min  getcpu  rt_sigsuspend
setresuid  setresgid  setfsuid  setfsgid  mlock2  readahead  acct  umount2
msgget  msgsnd  msgrcv  msgctl  semget  semop  semtimedop  semctl
splice  vmsplice  openat2  execveat
```

A build names the calls that stay unanswered. The link of the arm64 code prints a `portability warning` for each function outside the standard library that issues such a call. It prints one too for a function that calls a function of package syscall or of golang.org/x/sys/unix that issues one. The warning has the file and the first line of the function.

```
link/attempt.go:41: portability warning: example.com/app/link.wait calls golang.org/x/sys/unix.PidfdOpen, which issues the Linux call pidfd_open, and a macOS host does not answer that call
```

The compiler marks a call whose number is a constant, after inlining (`src/cmd/compile/internal/cosmocalls`). The linker reads the marks of the code the program reaches (`src/cmd/link/internal/ld/cosmocalls.go`). A number that is not a constant gets no mark, and neither does a call in assembly. A call through a function value or an interface is not followed. The standard library gets no warning, because it answers for the calls it issues for itself.

A program that does not run on a Mac leaves `darwin/arm64` out of GOCOSMOPLATFORMS. The link then prints nothing. `dats/checks/unanswered-calls.dats` holds all of it.

A host fact stays visible through the emulation. macOS answers ENOTTY to `TIOCSWINSZ` and to the termios requests on a pty master until a process opens its slave. Linux takes them at once.

Process control followed (os_cosmo_nt_ctrl.go). sched_setaffinity and sched_getaffinity go over SetProcessAffinityMask and GetProcessAffinityMask. getpriority and setpriority go over GetPriorityClass and SetPriorityClass. The nice-to-class mapping is cosmo libc's (libc/proc/setpriority-nt.c). The SIGSTOP/SIGCONT pair goes over ntdll's NtSuspendProcess and NtResumeProcess. A stop signal stops a process here instead of ending it. Each call reaches a pid that names a process this runtime started.

That is the same limit cosmo libc's own NT implementations have. The runtimeprobe proccontrol check covers them, and is mandatory on every host. It round-trips a CPU mask, moves a child's priority, and holds a child stopped long enough to see its output stop.

Windows serves flock over LockFileEx. That lock is mandatory: a reader of a locked file gets EACCES. The fcntl record locks (F_GETLK/F_SETLK/F_SETLKW) use LockFileEx too, with one duplicated handle per file identity (src/runtime/os_cosmo_nt_lock.go). As on Linux, a close of any descriptor of the file drops them. Windows serves getrusage over GetProcessTimes, GetThreadTimes and K32GetProcessMemoryInfo, with RUSAGE_CHILDREN summed from the children wait4 reaps. It serves gettimeofday from the runtime's wall clock, and statfs/fstatfs over GetVolumePathNameW, GetDiskFreeSpaceW, GetDiskFreeSpaceExW and GetVolumeInformationW.

Runtimeprobe checks: flock, durable, rusage, ioctl, termios, volume, proccontrol. The ubuntu leg's unit tests pin the termios translation, but no CI runner has a terminal. As a result, its round trip has never run against a live driver - untested, not unbuilt.

The remaining known macOS gap is AllThreadsSyscall (Linux-only rt-signal machinery, unused by the stdlib on cosmo).

**Variadic libc calls must pass their variadic arguments on the STACK (2026-07-26).** arm64-apple diverges from AAPCS64 here even when argument registers are free, so. `fcntl(fd, F_SETFD, FD_CLOEXEC)` through the fixed-argument trampoline set close-on-exec from stack garbage, leaving descriptors unprotected perhaps a third of the time. That put os/exec's child status pipe into the child. That deadlocked any parent whose child did not exit promptly - the long-standing "flaky" macOS fdpass. The same defect explains the F_DUPFD_CLOEXEC EINVAL and O_CREAT modes taken from garbage.

Use `runtime.cosmoLibcCallVariadic1` / `darwin_call_v3` for any variadic libc function (fcntl, open/openat with a mode, ioctl). Never `cosmoLibcCall6` or `darwin_call`. The runtimeprobe `cloexec` check gates it.

macOS Intel status: not a platform this toolchain emits. `cosmoape`'s table drops darwin/amd64. As a result, the linker writes no Mach-O header and `GOCOSMOPLATFORMS=darwin/amd64` is refused. XNU reads the Mach-O header at offset 0, which an APE cannot carry there. Starting on that host needs a copy of the whole program in a writable place, and every platform here starts without writing anything. The runtime's amd64 XNU surface stays in the tree and stays untested.

Bringing the platform back means answering the offset-0 problem, not adding a table row.

Signal installation closed the same day. `darwinSigaction` translates the Linux `sigactiont` and issues the raw `__sigaction` syscall with `runtime·cosmoXnuSigtramp` as its `sa_tramp`. The `syscall` package's own `rt_sigaction` emulation (`internal/runtime/syscall/cosmo`) carries its own trampoline. `darwinSigprocmask` translates `how` and bridges the sigset width (8-byte Linux, 4-byte Apple) in both directions, signal by signal. Thread creation joined the closed list via bsdthread_create, and parking via the raw `__ulock_wait`/`__ulock_wake` syscalls, XNU's futex.

Signal delivery is closed too: `sigctxt` dispatches on the host and reads XNU's `user_ucontext64`, whose mcontext sits behind a pointer at offset 48. Apple's SIGFPE `si_code` values are remapped to Linux's for sigpanic.

No Intel-mac CI runner exists. Nothing there has ever executed. Do not claim macOS Intel "works".
