// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

package cosmo_test

import (
	"internal/runtime/syscall/cosmo"
	"testing"
)

func TestSchedPolicyMapsBothWays(t *testing.T) {
	for linux, apple := range map[uintptr]uintptr{0: 1, 1: 4, 2: 2} {
		if got, ok := cosmo.DarwinSchedPolicy(linux); !ok || got != apple {
			t.Errorf("DarwinSchedPolicy(%d) = %d, %v, want %d", linux, got, ok, apple)
		}
		if got, ok := cosmo.LinuxSchedPolicy(apple); !ok || got != linux {
			t.Errorf("LinuxSchedPolicy(%d) = %d, %v, want %d", apple, got, ok, linux)
		}
	}
	for _, linux := range []uintptr{3, 5, 6, 0x40000000} {
		if _, ok := cosmo.DarwinSchedPolicy(linux); ok {
			t.Errorf("DarwinSchedPolicy(%#x) has an equal, want none", linux)
		}
	}
}

func TestSetresPlan(t *testing.T) {
	const same = ^uint32(0)
	for _, test := range []struct {
		realID, effective, saved uint32
		superuser                bool
		want                     cosmo.IDPlan
	}{
		{same, same, same, false, cosmo.IDNothing},
		{same, 501, same, false, cosmo.IDEffective},
		{same, 0, same, true, cosmo.IDEffective},
		{501, 501, 501, true, cosmo.IDAll},
		{501, 501, 501, false, cosmo.IDNoEqual},
		{501, 502, 501, true, cosmo.IDNoEqual},
		{501, same, same, true, cosmo.IDNoEqual},
		{same, same, 501, true, cosmo.IDNoEqual},
		{501, 501, same, true, cosmo.IDNoEqual},
	} {
		if got := cosmo.SetresPlan(test.realID, test.effective, test.saved, test.superuser); got != test.want {
			t.Errorf("SetresPlan(%d, %d, %d, %v) = %d, want %d", test.realID, test.effective, test.saved, test.superuser, got, test.want)
		}
	}
}

func TestUnmountFlags(t *testing.T) {
	if got, ok := cosmo.DarwinUnmountFlags(0); !ok || got != 0 {
		t.Errorf("no flag maps to %#x, %v", got, ok)
	}
	if got, ok := cosmo.DarwinUnmountFlags(1); !ok || got != 0x80000 {
		t.Errorf("MNT_FORCE maps to %#x, %v, want 0x80000", got, ok)
	}
	for _, linux := range []uintptr{2, 4, 8, 3} {
		if _, ok := cosmo.DarwinUnmountFlags(linux); ok {
			t.Errorf("DarwinUnmountFlags(%#x) has an equal, want none", linux)
		}
	}
}

func TestSemctlCommands(t *testing.T) {
	want := map[uintptr]uintptr{0: 0, 11: 4, 12: 5, 13: 6, 14: 3, 15: 7, 16: 8, 17: 9}
	seen := map[uintptr]bool{}
	for linux := uintptr(0); linux < 32; linux++ {
		apple, ok := cosmo.DarwinSemctlCommand(linux)
		if wanted, known := want[linux]; ok != known || apple != wanted {
			t.Errorf("DarwinSemctlCommand(%d) = %d, %v, want %d, %v", linux, apple, ok, wanted, known)
		}
		if ok {
			if seen[apple] {
				t.Errorf("two commands map to Apple's %d", apple)
			}
			seen[apple] = true
		}
		// GETALL, SETVAL and SETALL read the last argument.
		if reads := linux == 13 || linux == 16 || linux == 17; cosmo.SemctlTakesArgument(linux) != reads {
			t.Errorf("SemctlTakesArgument(%d) = %v, want %v", linux, !reads, reads)
		}
	}
}

func TestFutexWaitMicros(t *testing.T) {
	const longest = 1<<32 - 1
	for _, test := range []struct {
		nanos  int64
		micros uint32
		rest   int64
	}{
		{0, 0, 0},
		{-5, 0, 0},
		{1, 1, 0},
		{1000, 1, 0},
		{1001, 2, 0},
		{2500000, 2500, 0},
		{longest * 1000, longest, 0},
		{longest*1000 + 1, longest, 1},
		{2 * longest * 1000, longest, longest * 1000},
	} {
		micros, rest := cosmo.FutexWaitMicros(test.nanos)
		if micros != test.micros || rest != test.rest {
			t.Errorf("FutexWaitMicros(%d) = %d, %d, want %d, %d", test.nanos, micros, rest, test.micros, test.rest)
		}
	}
}
