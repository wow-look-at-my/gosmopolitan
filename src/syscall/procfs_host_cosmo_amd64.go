// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo && amd64

// procfs_host_cosmo_amd64.go holds procHostNow.

package syscall

// procHostNow has no host to answer for on amd64.
func procHostNow() procHost { return nil }
