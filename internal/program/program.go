// Package program handles what a program that Denden runs prints, such as one
// that asks a model.
package program

import "strings"

const (
	// outputLimit is how many bytes are kept of what a program prints.
	outputLimit = 4 << 20
	// explanationLimit is how many bytes are kept of what it says went wrong.
	explanationLimit = 500
)

// Output keeps the first bytes that are written to it, up to 4 MiB, and takes
// the rest without keeping it.
type Output struct{ kept []byte }

// Write never fails, so the program is not disturbed.
func (o *Output) Write(p []byte) (int, error) {
	o.kept = append(o.kept, p[:min(len(p), outputLimit-len(o.kept))]...)
	return len(p), nil
}

// Bytes returns what was kept.
func (o *Output) Bytes() []byte { return o.kept }

// Short cuts what a program says went wrong to what may be stored and logged.
// Whoever calls it removes credentials first, so that none is left cut in half.
func Short(text string) string {
	if len(text) <= explanationLimit {
		return text
	}
	return strings.ToValidUTF8(text[:explanationLimit], "") + " [...]"
}

// LastLine returns the last line of a text that is not blank.
func LastLine(text string) string {
	text = strings.TrimSpace(text)
	return text[strings.LastIndex(text, "\n")+1:]
}
