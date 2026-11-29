// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

//go:build cosmo

// memfd_cosmo_amd64.go holds sysMemfdCreate.

package syscall

// sysMemfdCreate is the number of memfd_create, which the table of this architecture does not carry.
const sysMemfdCreate = 319
