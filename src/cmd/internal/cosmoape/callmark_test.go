// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

package cosmoape

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// No tool ID reads calls.go, because the compile keys carry the table it
// holds. Code in that file would change the compiler with no key to say so.
func TestCallsFileDeclaresTheTableAlone(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "calls.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(file.Imports) != 0 {
		t.Errorf("calls.go imports %d packages, and it must declare the table alone", len(file.Imports))
	}
	var names []string
	for _, decl := range file.Decls {
		general, isGeneral := decl.(*ast.GenDecl)
		if !isGeneral || general.Tok != token.VAR {
			t.Errorf("calls.go holds a declaration at %v that is not the table", decl.Pos())
			continue
		}
		for _, spec := range general.Specs {
			for _, name := range spec.(*ast.ValueSpec).Names {
				names = append(names, name.Name)
			}
		}
	}
	if len(names) != 1 || names[0] != "DarwinUnanswered" {
		t.Errorf("calls.go declares %v, want DarwinUnanswered alone", names)
	}
}

// The ID names what the table holds. The order a map hands its entries out in
// is not in it.
func TestTableIDFollowsTheEntries(t *testing.T) {
	table := map[int64]string{}
	for number := int64(0); number < 64; number++ {
		table[number] = "call" + string(rune('a'+number%26))
	}
	first := tableID(table)
	for range 8 {
		if again := tableID(table); again != first {
			t.Fatalf("one table has two IDs, %s and %s", first, again)
		}
	}
	table[64] = "added"
	if tableID(table) == first {
		t.Error("the table gained a call and its ID stayed")
	}
	delete(table, 64)
	table[3] = "renamed"
	if tableID(table) == first {
		t.Error("a call of the table changed its name and the ID stayed")
	}
	if DarwinUnansweredID() != tableID(DarwinUnanswered) {
		t.Error("DarwinUnansweredID is not the ID of DarwinUnanswered")
	}
}
