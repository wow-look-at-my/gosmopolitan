// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

// cosmocalls.go names the Linux calls a cosmo program reaches that a macOS host does not answer.

package ld

import (
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"

	"cmd/internal/cosmoape"
	"cmd/internal/objabi"
	"cmd/internal/sys"
	"cmd/link/internal/loader"
)

// xsysCallPackage is the package of golang.org/x/sys that issues calls.
const xsysCallPackage = "golang.org/x/sys/unix"

// cosmoUnansweredCalls prints a warning for each Linux call the program can
// reach that a macOS host does not answer. The macOS host runs the arm64 code
// of a program, so only that link reports.
func cosmoUnansweredCalls(ctxt *Link) {
	if ctxt.HeadType != objabi.Hcosmo || ctxt.Arch.Family != sys.ARM64 || *flagNoDarwin {
		return
	}
	for _, line := range unansweredCallWarnings(ctxt.loader) {
		fmt.Fprintln(os.Stderr, line)
	}
}

// unansweredCallWarnings returns the warnings of a program. A function gets
// one when it issues a marked call. It also gets one when it calls a function
// of package syscall or of golang.org/x/sys/unix that issues a marked call.
// Code of the standard library gets none: it answers for its own calls.
func unansweredCallWarnings(ldr *loader.Loader) []string {
	issues := map[loader.Sym][]string{}
	var text []loader.Sym
	for s := loader.Sym(1); s < loader.Sym(ldr.NSym()); s++ {
		if !ldr.AttrReachable(s) || !ldr.SymType(s).IsText() {
			continue
		}
		text = append(text, s)
		relocs := ldr.Relocs(s)
		for i := 0; i < relocs.Count(); i++ {
			r := relocs.At(i)
			if r.Type() != objabi.R_KEEP {
				continue
			}
			if call, isMark := strings.CutPrefix(ldr.SymName(r.Sym()), cosmoape.DarwinUnansweredPrefix); isMark {
				issues[s] = append(issues[s], call)
			}
		}
	}
	if len(issues) == 0 {
		return nil
	}

	// The packages whose exported functions wrap one call each.
	entry := func(s loader.Sym) bool {
		pkg := ldr.SymPkg(s)
		return pkg == "syscall" || pkg == xsysCallPackage || strings.HasSuffix(pkg, "/"+xsysCallPackage)
	}
	for changed := true; changed; {
		changed = false
		for _, s := range text {
			if !entry(s) {
				continue
			}
			relocs := ldr.Relocs(s)
			for i := 0; i < relocs.Count(); i++ {
				target := relocs.At(i).Sym()
				if target == 0 || target == s || len(issues[target]) == 0 || ldr.SymPkg(target) != ldr.SymPkg(s) {
					continue
				}
				for _, call := range issues[target] {
					if !slices.Contains(issues[s], call) {
						issues[s] = append(issues[s], call)
						changed = true
					}
				}
			}
		}
	}

	// Code of the standard library and of golang.org/x/sys/unix is not what a warning is about.
	quiet := func(s loader.Sym) bool {
		pkg := ldr.SymPkg(s)
		return ldr.SymStd(s) || pkg == xsysCallPackage || strings.HasSuffix(pkg, "/"+xsysCallPackage)
	}
	const unanswered = "a macOS host does not answer that call"
	seen := map[string]bool{}
	var lines []string
	add := func(s loader.Sym, text string) {
		line := unansweredCallPosition(ldr, s) + "portability warning: " + ldr.SymName(s) + " " + text + ", and " + unanswered
		if !seen[line] {
			seen[line] = true
			lines = append(lines, line)
		}
	}
	for _, s := range text {
		if quiet(s) {
			continue
		}
		for _, call := range issues[s] {
			add(s, "issues the Linux call "+call)
		}
		relocs := ldr.Relocs(s)
		for i := 0; i < relocs.Count(); i++ {
			target := relocs.At(i).Sym()
			if target == 0 || target == s || !entry(target) {
				continue
			}
			for _, call := range issues[target] {
				add(s, "calls "+ldr.SymName(target)+", which issues the Linux call "+call)
			}
		}
	}
	sort.Strings(lines)
	return lines
}

// unansweredCallPosition returns the file and the first line of a function,
// in the form that starts a diagnostic. It is empty for a function with no
// record of them.
func unansweredCallPosition(ldr *loader.Loader, s loader.Sym) string {
	info := ldr.FuncInfo(s)
	unit := ldr.SymUnit(s)
	if !info.Valid() || unit == nil {
		return ""
	}
	info.Preload()
	if info.NumFile() == 0 {
		return ""
	}
	index := int(info.File(0))
	if index >= len(unit.FileTable) {
		return ""
	}
	return fmt.Sprintf("%s:%d: ", expandFile(unit.FileTable[index]), info.StartLine())
}
