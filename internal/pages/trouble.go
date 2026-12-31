package pages

import (
	"context"
	"net/http"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/davecarr1024/denden/internal/trouble"
)

// troubles is what the Trouble page shows.
type troubles struct {
	trouble.Report
	// Since is when the tasks were last looked at, or nil if never.
	Since *timestamppb.Timestamp
}

// Needing returns the open cases that need the owner.
func (t troubles) Needing() []trouble.Open { return t.open(true) }

// Others returns the open cases that are Denden's to handle.
func (t troubles) Others() []trouble.Open { return t.open(false) }

func (t troubles) open(needsOwner bool) []trouble.Open {
	var cases []trouble.Open
	for _, c := range t.Cases {
		if c.NeedsOwner == needsOwner {
			cases = append(cases, c)
		}
	}
	return cases
}

func (p pages) trouble(ctx context.Context, _ *http.Request) (page, error) {
	content := troubles{Report: trouble.Report{Stale: true}}
	if p.Trouble != nil {
		report, err := p.Trouble(ctx)
		if err != nil {
			return page{}, err
		}
		content.Report = report
		if !report.Looked.IsZero() {
			content.Since = timestamppb.New(report.Looked)
		}
	}
	// The facts are as old as the look that found them.
	return page{Title: "Trouble", ReadAt: content.Since, Name: "trouble", Content: content}, nil
}
