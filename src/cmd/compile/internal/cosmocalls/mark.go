// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

// Package cosmocalls marks each function that issues a Linux call with no
// answer on a macOS host.
//
// A cosmo program is built once and runs on every host. A call that a macOS
// host does not answer returns ENOSYS there, and nothing says so before the
// program runs on a Mac. The mark lets cmd/link name such a call when the
// program is built.
package cosmocalls

import (
	"go/constant"
	"internal/buildcfg"
	"strings"

	"cmd/compile/internal/base"
	"cmd/compile/internal/ir"
	"cmd/compile/internal/objw"
	"cmd/compile/internal/types"
	"cmd/internal/cosmoape"
	"cmd/internal/obj"
	"cmd/internal/objabi"
)

// entries is the functions that take the number of a call as their first
// argument.
var entries = map[string]bool{
	"Syscall":            true,
	"Syscall6":           true,
	"RawSyscall":         true,
	"RawSyscall6":        true,
	"SyscallNoError":     true,
	"RawSyscallNoError":  true,
	"rawSyscallNoError":  true,
	"AllThreadsSyscall":  true,
	"AllThreadsSyscall6": true,
}

// xsysPath is the package of golang.org/x/sys that issues calls. A vendored copy has a longer path with the same end.
const xsysPath = "golang.org/x/sys/unix"

// EntryPackage reports whether the functions of entries in the package at
// path issue calls.
func EntryPackage(path string) bool {
	return path == "syscall" || path == xsysPath || strings.HasSuffix(path, "/"+xsysPath)
}

// Mark points fn at the mark of each call it issues that a macOS host does
// not answer. The macOS host runs the arm64 code of a program, so a build
// for another architecture marks nothing. Mark reads the body after
// inlining, so a wrapper that the compiler inlined marks its caller.
func Mark(fn *ir.Func) {
	if buildcfg.GOOS != "cosmo" || buildcfg.GOARCH != "arm64" || fn.LSym == nil {
		return
	}
	var marked map[string]bool
	ir.VisitList(fn.Body, func(n ir.Node) {
		name, found := unanswered(n)
		if !found || marked[name] {
			return
		}
		if marked == nil {
			marked = map[string]bool{}
		}
		marked[name] = true
		fn.LSym.AddRel(base.Ctxt, obj.Reloc{Type: objabi.R_KEEP, Sym: mark(name)})
	})
}

// unanswered returns the name of the call that n issues, when n is a call
// to a function of entries with a constant number. That number is one
// that a macOS host does not answer.
func unanswered(n ir.Node) (string, bool) {
	if n.Op() != ir.OCALLFUNC {
		return "", false
	}
	call := n.(*ir.CallExpr)
	callee := ir.StaticCalleeName(call.Fun)
	if callee == nil || len(call.Args) == 0 {
		return "", false
	}
	sym := callee.Sym()
	if sym == nil || sym.Pkg == nil || !entries[sym.Name] {
		return "", false
	}
	path := sym.Pkg.Path
	if sym.Pkg == types.LocalPkg {
		path = base.Ctxt.Pkgpath
	}
	if !EntryPackage(path) || !ir.IsConst(call.Args[0], constant.Int) {
		return "", false
	}
	name, found := cosmoape.DarwinUnanswered[ir.Int64Val(call.Args[0])]
	return name, found
}

// mark returns the symbol that marks the call with that name. Every package
// that issues the call defines the symbol, and the linker keeps one.
func mark(name string) *obj.LSym {
	sym := base.Ctxt.Lookup(cosmoape.DarwinUnansweredPrefix + name)
	if !sym.OnList() {
		objw.Uint8(sym, 0, 0)
		objw.Global(sym, 1, obj.DUPOK|obj.RODATA)
	}
	return sym
}
