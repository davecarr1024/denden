package project

import (
	"path"
	"regexp"
	"strings"
)

// Piece is a section of a Markdown document.
type Piece struct {
	// Name is the one that stands right above the heading, or "".
	Name string
	// Heading is the heading without its #, or "" for the text before the first one.
	Heading string
	// Text is all of the section, from the line of its name up to the next section.
	Text string
	// Links are the sections that it links to.
	Links []Link
}

// Link is where a section is: the path of its document and its name.
type Link struct{ Path, Name string }

var (
	pieceName    = regexp.MustCompile(`^<a name="([^"]+)"></a>$`)
	pieceHeading = regexp.MustCompile(`^#{1,6}\s+(.+?)(?:\s+#+)?\s*$`)
	pieceFence   = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
	pieceCode    = regexp.MustCompile("`[^`]*`")
	pieceLink    = regexp.MustCompile(`\]\(([^()\s#]*)#([^()\s#]+)\)`)
)

// Pieces cuts the Markdown document at that path into its sections. Their texts,
// joined again, are the document.
func Pieces(file, document string) []Piece {
	var all []Piece
	var now Piece
	var text strings.Builder
	end := func() {
		if text.Len() > 0 {
			now.Text = text.String()
			all = append(all, now)
			text.Reset()
		}
	}
	// A line with a name waits to see whether a heading follows it.
	held, name, fence := "", "", ""
	for line := range strings.Lines(document) {
		bare := strings.TrimRight(line, "\r\n")
		if fence == "" {
			if given := pieceName.FindStringSubmatch(bare); given != nil {
				text.WriteString(held)
				held, name = line, given[1]
				continue
			}
			if heading := pieceHeading.FindStringSubmatch(bare); heading != nil {
				end()
				now = Piece{Name: name, Heading: heading[1]}
			}
		}
		text.WriteString(held + line)
		held, name = "", ""
		if mark := pieceFence.FindStringSubmatch(bare); mark != nil && (fence == "" || strings.HasPrefix(mark[1], fence)) {
			if fence == "" {
				fence = mark[1]
			} else {
				fence = ""
			}
			continue
		}
		if fence == "" {
			now.Links = append(now.Links, links(file, bare)...)
		}
	}
	text.WriteString(held)
	end()
	return all
}

// links returns the sections that a line of the document at that path links to.
func links(file, line string) []Link {
	var all []Link
	for _, found := range pieceLink.FindAllStringSubmatch(pieceCode.ReplaceAllString(line, ""), -1) {
		to := file
		switch {
		case strings.Contains(found[1], ":"):
			continue
		case found[1] != "":
			to = path.Join(path.Dir(file), found[1])
		}
		all = append(all, Link{to, found[2]})
	}
	return all
}
