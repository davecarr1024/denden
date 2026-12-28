// Package build says what this program was built from.
package build

import "cmp"

// Unknown is what a program says when it was not told its commit, as a
// development copy is not.
const Unknown = "unknown"

// commit is set by the linker, see the Dockerfile:
//
//	-ldflags "-X github.com/davecarr1024/denden/internal/build.commit=HASH"
var commit string

// Commit returns the commit that the program was built from, or Unknown.
func Commit() string { return cmp.Or(commit, Unknown) }
