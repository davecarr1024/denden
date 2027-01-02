package review

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	"github.com/davecarr1024/denden/internal/project"
)

// longDocuments are the rule files of which a review is shown only the sections that
// concern the change.
var longDocuments = []string{"docs/design.md", "docs/developing.md", "docs/watching.md"}

var (
	fencedBlock = regexp.MustCompile("(?ms)^ {0,3}(?:```.*?^ {0,3}```|~~~.*?^ {0,3}~~~)")
	quotedCode  = regexp.MustCompile("`[^`]+`")
	codeWord    = regexp.MustCompile(`[A-Za-z0-9_]+`)
)

// leftNotice begins the words that follow a cut document and name the rest of it.
const leftNotice = "\n[This document also has these sections, which are not shown here: "

// withoutNotice returns the text of a piece without those words, which material that is
// already cut has after its last section.
func withoutNotice(text string) string {
	if i := strings.LastIndex(text, leftNotice); i >= 0 && strings.HasSuffix(text, "]\n") {
		return text[:i]
	}
	return text
}

// shownRules returns the text of each rule file as a review that is shown it reads it, by
// its path. A long document whose sections have no names stays whole.
func shownRules(m *reviewv1.Material) map[string]string {
	shown := map[string]string{}
	cut := map[string][]project.Piece{}
	for _, rule := range m.GetRules() {
		shown[rule.Path] = rule.Text
		if !slices.Contains(longDocuments, rule.Path) {
			continue
		}
		pieces := project.Pieces(rule.Path, rule.Text)
		if slices.ContainsFunc(pieces, func(p project.Piece) bool { return p.Name != "" }) {
			cut[rule.Path] = pieces
		}
	}
	keep := concerning(m, cut)
	for file, pieces := range cut {
		var text strings.Builder
		var left []string
		for i, piece := range pieces {
			switch {
			case keep[file][i]:
				text.WriteString(piece.Text)
			case piece.Heading != "":
				left = append(left, piece.Heading)
			case strings.TrimSpace(piece.Text) != "":
				left = append(left, "what stands before the first heading")
			}
		}
		if len(left) > 0 {
			fmt.Fprintf(&text, leftNotice+"%s]\n", strings.Join(left, "; "))
		}
		shown[file] = text.String()
	}
	return shown
}

// keepShown takes out of the material what no reviewer is shown, so that it does not count
// against the limit. The question about what is left is the same as about all of it. A
// change to what is kept raises the version of PrepareReview.
func keepShown(m *reviewv1.Material) {
	shown := shownRules(m)
	for _, rule := range m.GetRules() {
		pieces := project.Pieces(rule.Path, shown[rule.Path])
		// Links are followed only from a document with named sections. One that would lose
		// all of its names and still links somewhere stays whole.
		if slices.ContainsFunc(pieces, func(p project.Piece) bool { return p.Name != "" }) ||
			!slices.ContainsFunc(pieces, func(p project.Piece) bool { return len(p.Links) > 0 }) {
			rule.Text = shown[rule.Path]
		}
	}
	for _, commit := range m.GetCommits() {
		commit.Patch = shownPatch(commit, m)
	}
}

// concerning says which pieces of the documents concern the change: those that name what
// it changes or that it alters, and those that one of these links to.
func concerning(m *reviewv1.Material, documents map[string][]project.Piece) map[string]map[int]bool {
	var paths []string
	head := map[string]string{}
	for _, file := range m.GetFiles() {
		paths = append(paths, file.Path)
		head[file.Path] = file.Text
	}
	paths = append(paths, m.GetUnshown()...)
	named, changed := namingAny(paths), changedWords(m.GetDifference())

	keep := map[string]map[int]bool{}
	var linked []project.Link
	for file, pieces := range documents {
		keep[file] = map[int]bool{}
		var after []string
		for _, piece := range project.Pieces(file, head[file]) {
			after = append(after, strings.TrimSpace(piece.Text))
		}
		touched := slices.Contains(paths, file)
		for i, piece := range pieces {
			own := withoutNotice(piece.Text)
			if named != nil && named.MatchString(own) || namesCode(own, changed) ||
				touched && !slices.Contains(after, strings.TrimSpace(own)) {
				keep[file][i] = true
				linked = append(linked, piece.Links...)
			}
		}
	}
	for file, pieces := range documents {
		for i, piece := range pieces {
			if slices.Contains(linked, project.Link{Path: file, Name: piece.Name}) {
				keep[file][i] = true
			}
		}
	}
	return keep
}

// namingAny matches a text that names one of the files, or the folder of one under
// internal/ or cmd/. It is nil if there are no files.
func namingAny(paths []string) *regexp.Regexp {
	var names []string
	for _, file := range paths {
		// No text names it, and no expression can hold it. Encoding the material refuses it.
		if !utf8.ValidString(file) {
			continue
		}
		names = append(names, regexp.QuoteMeta(file))
		if folder := path.Dir(file); strings.HasPrefix(folder, "internal/") || strings.HasPrefix(folder, "cmd/") {
			names = append(names, regexp.QuoteMeta(folder))
		}
	}
	if len(names) == 0 {
		return nil
	}
	// A name stands on its own, or after the way up from a document.
	return regexp.MustCompile(`(?:^|[^\w./-]|\.\./|\./)(?:` + strings.Join(names, "|") + `)/?\.?(?:$|[^\w./-])`)
}

// changedWords returns the words on the lines that a difference adds or takes away.
func changedWords(difference string) map[string]bool {
	words := map[string]bool{}
	hunk := false
	for line := range strings.Lines(difference) {
		switch {
		case strings.HasPrefix(line, "diff --git "):
			hunk = false
		case strings.HasPrefix(line, "@@"):
			hunk = true
		case hunk && (line[0] == '+' || line[0] == '-'):
			for _, word := range codeWord.FindAllString(line, -1) {
				words[word] = true
			}
		}
	}
	return words
}

// namesCode reports whether a code span of the text has a name of code among the words.
func namesCode(text string, words map[string]bool) bool {
	for _, span := range quotedCode.FindAllString(fencedBlock.ReplaceAllString(text, ""), -1) {
		for _, word := range codeWord.FindAllString(span, -1) {
			// A name of code is told from a word by a capital inside or an underscore.
			if words[word] && len(word) >= 4 && (strings.Contains(word, "_") || strings.IndexFunc(word[1:], unicode.IsUpper) >= 0) {
				return true
			}
		}
	}
	return false
}
