// Copyright The Go Authors. All rights reserved. Use of this source code is
// governed by a BSD-style license that can be found in the LICENSE file.

// callmark.go names the symbol that marks an unanswered call, and the ID of the table in calls.go.

package cosmoape

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"sync"
)

// DarwinUnansweredPrefix starts the name of the symbol that marks a Linux call with no answer on a macOS host.
const DarwinUnansweredPrefix = "go:cosmo.darwin.unanswered."

// DarwinUnansweredID answers an ID of the table DarwinUnanswered. Only a
// compile for cosmo/arm64 reads the table. The go command puts this ID in the
// key of each such compile, and leaves calls.go out of each tool ID. A change
// to the table then moves the keys of that one target only.
var DarwinUnansweredID = sync.OnceValue(func() string { return tableID(DarwinUnanswered) })

// tableID hashes a table by its entries in number order.
func tableID(table map[int64]string) string {
	numbers := make([]int64, 0, len(table))
	for number := range table {
		numbers = append(numbers, number)
	}
	slices.Sort(numbers)
	hash := sha256.New()
	for _, number := range numbers {
		fmt.Fprintf(hash, "%d %s\n", number, table[number])
	}
	return hex.EncodeToString(hash.Sum(nil))
}
