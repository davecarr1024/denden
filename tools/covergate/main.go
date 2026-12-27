// Command covergate fails unless every statement of the given packages is
// covered.
//
// Usage: covergate <profile> <package>...
package main

import (
	"fmt"
	"io"
	"os"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout))
}

func run(args []string, out io.Writer) int {
	if len(args) < 2 {
		_, _ = fmt.Fprintln(out, "usage: covergate <profile> <package>...")
		return 2
	}
	profile, err := os.Open(args[0])
	if err != nil {
		_, _ = fmt.Fprintln(out, err)
		return 2
	}
	defer func() { _ = profile.Close() }()
	r, err := measure(profile, args[1:])
	if err != nil {
		_, _ = fmt.Fprintln(out, err)
		return 2
	}
	r.write(out)
	if !r.passed() {
		return 1
	}
	return 0
}
