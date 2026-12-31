package pages

// For you also shows what waits for the owner outside Den. It is read from one
// section of one project document: there is no second list here.

import (
	"context"
	"regexp"
	"strings"

	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	outsidePath    = "docs/standing.md"
	outsideSection = "What Waits For Me"
)

var boldTitle = regexp.MustCompile(`^\*\*(.+?)\*\*(.*)$`)

// titledReading is a list with titles in bold, as one version of the project
// documents holds it.
type titledReading struct {
	// Problem says why no entry is shown.
	Problem  string
	Entries  []titledEntry
	Revision string
	ReadAt   *timestamppb.Timestamp
}

type titledEntry struct{ Title, Rest string }

func (p pages) outside(ctx context.Context) titledReading {
	read := p.document(ctx, outsidePath)
	if read.Problem != "" {
		return titledReading{Problem: read.Problem}
	}
	lines, found := sectionOf(strings.Split(read.Text, "\n"), outsideSection, true)
	if !found {
		return titledReading{Problem: outsidePath + " has no “" + outsideSection + "” section."}
	}
	entries, listed := titledList(lines)
	switch {
	case !listed:
		return titledReading{Problem: "The “" + outsideSection + "” section of " + outsidePath + " is not a list whose entries begin with a title in bold."}
	case len(entries) == 0:
		return titledReading{Problem: "The “" + outsideSection + "” section of " + outsidePath + " is empty."}
	}
	return titledReading{Entries: entries, Revision: read.Revision, ReadAt: read.RecordedAt}
}

// titledList reads a list whose entries begin with a title in bold, and reports
// whether the lines are nothing but that. An entry goes on in indented lines.
func titledList(lines []string) ([]titledEntry, bool) {
	var items []string
	for _, line := range lines {
		said := strings.TrimSpace(line)
		indented := strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")
		marker := listMarker.FindString(line)
		switch {
		case said == "":
		case indented && len(items) > 0:
			items[len(items)-1] += " " + said
		case !indented && marker != "":
			items = append(items, strings.TrimSpace(line[len(marker):]))
		default:
			return nil, false
		}
	}
	var entries []titledEntry
	for _, item := range items {
		parts := boldTitle.FindStringSubmatch(item)
		if parts == nil || strings.TrimSpace(parts[1]) == "" {
			return nil, false
		}
		entries = append(entries, titledEntry{Title: plain(strings.TrimSpace(parts[1])), Rest: plain(strings.TrimSpace(parts[2]))})
	}
	return entries, true
}
