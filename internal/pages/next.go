package pages

// Below what is happening now, the page of changes says what comes next and why.
// It is read from the numbered list of one section of one project document:
// there is no second list here.

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const nextSection = "What Comes First"

var numberedItem = regexp.MustCompile(`^[0-9]+\.\s`)

// next reads what comes next.
func (p pages) next(ctx context.Context) titledReading {
	read := p.document(ctx, outsidePath)
	if read.Problem != "" {
		return titledReading{Problem: read.Problem}
	}
	lines, found := sectionOf(strings.Split(read.Text, "\n"), nextSection, true)
	if !found {
		return titledReading{Problem: outsidePath + " has no “" + nextSection + "” section."}
	}
	list, single := numberedList(lines)
	entries, titled := titledList(list)
	// Each title has a reason, which says more than marks.
	unexplained := slices.ContainsFunc(entries, func(e titledEntry) bool { return strings.IndexFunc(e.Rest, unicode.IsLetter) < 0 })
	if !single || !titled || len(entries) == 0 || unexplained {
		return titledReading{Problem: "The “" + nextSection + "” section of " + outsidePath + " does not hold one numbered list whose entries begin with a title in bold and go on with the reason."}
	}
	return titledReading{Entries: entries, Revision: read.Revision, ReadAt: read.RecordedAt}
}

// numberedList returns the lines of the numbered list of a section, among the
// text around it. An entry goes on in indented lines. It reports false if there
// is a second such list, or if an entry goes on in a line that is not indented,
// so that nothing is left out unnoticed.
func numberedList(lines []string) ([]string, bool) {
	var list []string
	fenced, ended, blank := false, false, false
	for _, line := range lines {
		said := strings.TrimSpace(line)
		indented := strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")
		inList := list != nil && !ended
		switch {
		case inList && (said == "" || indented):
			list = append(list, line)
		case fences(line):
			fenced, ended = !fenced, list != nil
		case fenced || said == "":
		case numberedItem.MatchString(line):
			if ended {
				return nil, false
			}
			list = append(list, line)
		case inList && !blank:
			return nil, false
		default:
			ended = list != nil
		}
		blank = said == ""
	}
	return list, true
}
