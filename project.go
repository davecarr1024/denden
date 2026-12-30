// Package denden holds what this repository says about itself.
package denden

import _ "embed"

// Project is the project's configuration, as it was in the commit that a program was
// built from. A program that a person relies on is built only from main, where a change
// to it needs a person.
//
//go:embed .denden/project.json
var Project string

// Invariants are the rules that every change of the project is reviewed against, from the
// same commit. They are apart from the settings above, because a program that is older than
// main reads those from main, and refuses a name that it does not know.
//
//go:embed .denden/invariants.json
var Invariants string
