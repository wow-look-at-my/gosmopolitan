# A cosmo program runs on a macOS host too, and some Linux calls get no
# answer there. The link of the arm64 code names each such call that code
# outside the standard library can reach. See src/cmd/link/internal/ld/cosmocalls.go.
#
# The toolchain must already be built: run make.bash first.
tests:
	# The go command prints a warning as a workflow command under GitHub Actions, so a test reads the file and the text apart.
	- desc: a call with its number written in the program is named, with the file of the function
	  cmd: export PATH="$PWD/bin:$PATH"; cd testdata/unansweredcalls && GOARCH=arm64 GOCOSMOFAT=0 go build -o "$(mktemp -d)/direct.com" ./direct
	  exit: 0
	  outputs:
		stderr:
			- "portability warning: main.remount issues the Linux call mount, and a macOS host does not answer that call"
			- "direct/direct.go"
		!stderr:
			- getpid

	- desc: a call through a function of package syscall is named at its caller
	  cmd: export PATH="$PWD/bin:$PATH"; cd testdata/unansweredcalls && GOARCH=arm64 GOCOSMOFAT=0 go build -o "$(mktemp -d)/wrapped.com" ./wrapped
	  exit: 0
	  outputs:
		stderr:
			- "portability warning: main.attach calls syscall.Mount, which issues the Linux call mount, and a macOS host does not answer that call"
			- "wrapped/wrapped.go"

	- desc: a call through golang.org/x/sys/unix is named at its caller, inlined or not
	  cmd: export PATH="$PWD/bin:$PATH"; cd testdata/unansweredcalls && GOARCH=arm64 GOCOSMOFAT=0 go build -o "$(mktemp -d)/viaxsys.com" ./viaxsys
	  exit: 0
	  outputs:
		stderr:
			- "portability warning: main.attach calls golang.org/x/sys/unix.Mount, which issues the Linux call mount, and a macOS host does not answer that call"
			- "portability warning: main.detach issues the Linux call umount2, and a macOS host does not answer that call"
		!stderr:
			- getpid
			- "unix.go"

	- desc: code that the program does not reach says nothing
	  cmd: export PATH="$PWD/bin:$PATH"; cd testdata/unansweredcalls && GOARCH=arm64 GOCOSMOFAT=0 go build -o "$(mktemp -d)/unreached.com" ./unreached
	  exit: 0
	  outputs:
		!stderr:
			- portability warning

	- desc: the standard library answers for the calls it issues for itself
	  cmd: export PATH="$PWD/bin:$PATH"; cd testdata/unansweredcalls && GOARCH=arm64 GOCOSMOFAT=0 go build -o "$(mktemp -d)/plain.com" ./plain
	  exit: 0
	  outputs:
		!stderr:
			- portability warning

	- desc: a build that leaves macOS out has no such host to warn about
	  cmd: export PATH="$PWD/bin:$PATH"; cd testdata/unansweredcalls && GOARCH=arm64 GOCOSMOPLATFORMS=linux/arm64 go build -o "$(mktemp -d)/linuxonly.com" ./direct
	  exit: 0
	  outputs:
		!stderr:
			- portability warning

	- desc: the amd64 code never runs on a macOS host, so its link says nothing
	  cmd: export PATH="$PWD/bin:$PATH"; cd testdata/unansweredcalls && GOARCH=amd64 GOCOSMOFAT=0 go build -o "$(mktemp -d)/amd64.com" ./direct
	  exit: 0
	  outputs:
		!stderr:
			- portability warning

	- desc: the build of both architectures names the call once
	  cmd: export PATH="$PWD/bin:$PATH"; cd testdata/unansweredcalls && go build -o "$(mktemp -d)/fat.com" ./direct 2>&1 | grep -c 'portability warning'
	  exit: 0
	  outputs:
		stdout:
			- "1"
