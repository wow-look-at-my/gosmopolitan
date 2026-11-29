// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package test

import "testing"

// A test binary that an NT exception ends prints no reason of its own, so
// its status is the only reason the go command has to print.
func TestEndedByExceptionTellsAnExceptionFromAnExit(t *testing.T) {
	for _, status := range []uint32{0xc00000fd, 0xc0000005, 0xc0000409, 0x40010005} {
		// An int holds the status as it is, or as a negative number where an int is narrower.
		for _, code := range []int{int(status), int(int32(status))} {
			if !endedByException(code) {
				t.Errorf("status %#x is an NT exception code, and it reads as an exit", status)
			}
		}
	}
	for _, code := range []int{0, 1, 2, 3, 125, 255} {
		if endedByException(code) {
			t.Errorf("status %d is a code a program passes to exit, and it reads as an exception", code)
		}
	}
}
