// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package test

// endedByException reports whether code is the status of a process that an
// NT exception ended, such as a stack overflow or an access violation. NT
// has no signals: that process exits with the exception code, which is above
// every code a program passes to exit. A unix process ends by a signal in
// that case, and the caller prints that status already.
func endedByException(code int) bool {
	return code < 0 || code > 0xff
}
