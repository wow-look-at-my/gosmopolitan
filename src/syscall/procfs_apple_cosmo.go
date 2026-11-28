// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// The parsers of what a macOS kernel writes. Each is plain arithmetic over bytes, so a test on any host pins it.

package syscall

func appleUint32(buf []byte, offset int) uint32 {
	return uint32(buf[offset]) | uint32(buf[offset+1])<<8 | uint32(buf[offset+2])<<16 | uint32(buf[offset+3])<<24
}

func appleUint64(buf []byte, offset int) uint64 {
	return uint64(appleUint32(buf, offset)) | uint64(appleUint32(buf, offset+4))<<32
}

// appleString is the bytes of buf before its first zero.
func appleString(buf []byte) string {
	for idx, char := range buf {
		if char == 0 {
			return string(buf[:idx])
		}
	}
	return string(buf)
}

// The process states of XNU's sys/proc.h.
const (
	appleSIDL  = 1
	appleSSTOP = 4
	appleSZOMB = 5
)

// appleNoDevice is NODEV, the terminal of a process that has none.
const appleNoDevice = 0xffffffff

// The layout of struct kinfo_proc on a 64-bit kernel, from XNU's
// sys/sysctl.h and sys/proc.h. An extern_proc comes first and an eproc
// after it. Each constant is the offset of one field from the start.
const (
	appleKinfoProcSize = 648

	appleKinfoStartSec  = 0
	appleKinfoStartUsec = 8
	appleKinfoStat      = 36
	appleKinfoPid       = 40
	appleKinfoNice      = 242
	appleKinfoComm      = 243
	appleKinfoCommSize  = 17

	appleKinfoRuid  = 392
	appleKinfoSvuid = 396
	appleKinfoRgid  = 400
	appleKinfoSvgid = 404
	appleKinfoUid   = 420
	appleKinfoGid   = 428
	appleKinfoPpid  = 560
	appleKinfoPgid  = 564
	appleKinfoTdev  = 572
	appleKinfoTpgid = 576
)

// appleKinfoProc reads who a process is out of the kinfo_proc the
// kern.proc.pid sysctl answers. It reports false for a buffer too short to
// be one.
func appleKinfoProc(raw []byte) (procProcess, bool) {
	if len(raw) < appleKinfoProcSize {
		return procProcess{}, false
	}
	process := procProcess{
		pid:       int(int32(appleUint32(raw, appleKinfoPid))),
		name:      appleString(raw[appleKinfoComm : appleKinfoComm+appleKinfoCommSize]),
		state:     'S',
		ppid:      int(int32(appleUint32(raw, appleKinfoPpid))),
		pgid:      int(int32(appleUint32(raw, appleKinfoPgid))),
		uid:       appleUint32(raw, appleKinfoRuid),
		euid:      appleUint32(raw, appleKinfoUid),
		suid:      appleUint32(raw, appleKinfoSvuid),
		gid:       appleUint32(raw, appleKinfoRgid),
		egid:      appleUint32(raw, appleKinfoGid),
		sgid:      appleUint32(raw, appleKinfoSvgid),
		tty:       appleUint32(raw, appleKinfoTdev),
		tpgid:     int(int32(appleUint32(raw, appleKinfoTpgid))),
		nice:      int(int8(raw[appleKinfoNice])),
		startSec:  int64(appleUint64(raw, appleKinfoStartSec)),
		startUsec: int64(int32(appleUint32(raw, appleKinfoStartUsec))),
	}
	if process.tty == appleNoDevice {
		process.tty = 0
	}
	switch raw[appleKinfoStat] {
	case appleSIDL:
		process.state = 'I'
	case appleSSTOP:
		process.state = 'T'
	case appleSZOMB:
		process.state = 'Z'
	}
	return process, true
}

// appleProcargs cuts the arguments out of what KERN_PROCARGS2 answers: a
// count, the path of the program, padding, the arguments and then the
// environment. The result is each argument with its zero byte, which is
// the text of /proc/<pid>/cmdline.
func appleProcargs(raw []byte) []byte {
	if len(raw) < 4 {
		return nil
	}
	wanted := int(appleUint32(raw, 0))
	pos := 4
	for pos < len(raw) && raw[pos] != 0 {
		pos++
	}
	for pos < len(raw) && raw[pos] == 0 {
		pos++
	}
	start := pos
	for ; wanted > 0 && pos < len(raw); wanted-- {
		for pos < len(raw) && raw[pos] != 0 {
			pos++
		}
		if pos < len(raw) {
			pos++
		}
	}
	return append([]byte(nil), raw[start:pos]...)
}

// The layout of the interface table NET_RT_IFLIST2 answers, from XNU's
// net/if.h and net/if_var.h.
const (
	appleIfMsghdr2Size = 160
	appleIfData64At    = 32
	appleSockaddrDLAt  = appleIfMsghdr2Size
)

// appleInterfaces reads each interface's name and counters out of the table.
func appleInterfaces(table []byte) []procInterface {
	var interfaces []procInterface
	for len(table) >= 4 {
		length := int(table[0]) | int(table[1])<<8
		if length < 4 || length > len(table) {
			break
		}
		message := table[:length]
		table = table[length:]
		if message[3] != RTM_IFINFO2 || len(message) < appleSockaddrDLAt+8 {
			continue
		}
		// The link address carries its family, the length of the name and then the name.
		link := message[appleSockaddrDLAt:]
		nameLen := int(link[5])
		if link[1] != AF_LINK || nameLen == 0 || 8+nameLen > len(link) {
			continue
		}
		data := message[appleIfData64At:]
		interfaces = append(interfaces, procInterface{
			name:        string(link[8 : 8+nameLen]),
			rxPackets:   appleUint64(data, 24),
			rxErrors:    appleUint64(data, 32),
			txPackets:   appleUint64(data, 40),
			txErrors:    appleUint64(data, 48),
			collisions:  appleUint64(data, 56),
			rxBytes:     appleUint64(data, 64),
			txBytes:     appleUint64(data, 72),
			rxMulticast: appleUint64(data, 80),
			rxDrops:     appleUint64(data, 96),
		})
	}
	return interfaces
}
