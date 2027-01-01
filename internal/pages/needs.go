package pages

import (
	"context"
	"sync"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/show"
	"github.com/davecarr1024/denden/internal/trouble"
)

// needLimit is how long a page waits for each part of what needs the owner.
const needLimit = time.Second

// Needs reads what needs the owner: what For you lists as waiting, and the cases
// of the Trouble page. Without noticed, nothing is noticed. Requests held for long
// are among what waits, if holdings says which are held.
func Needs(tasks taskv1connect.TaskServiceClient, noticed func(context.Context) (trouble.Report, error), holdings ...ReadHoldings) show.ReadNeeds {
	var read ReadHoldings
	if len(holdings) > 0 {
		read = holdings[0]
	}
	return func(ctx context.Context) show.Needs {
		needs := show.Needs{CasesUnknown: noticed == nil}
		limited, cancel := context.WithTimeout(ctx, needLimit)
		defer cancel()
		// Both at once, so that a page waits for one limit and not for two. Each
		// sets fields of its own.
		var noticing sync.WaitGroup
		if noticed != nil {
			noticing.Go(func() {
				report, err := noticed(limited)
				for _, c := range report.Cases {
					if c.NeedsOwner {
						needs.Cases++
					}
				}
				// As on the Trouble page, no case says nothing if nobody looked
				// lately, and those that are listed may be out of date.
				needs.CasesUnknown = err != nil || report.Stale && needs.Cases == 0
				needs.CasesStale = report.Stale && needs.Cases > 0
			})
		}
		waiting, err := tasks.List(limited, connect.NewRequest(&taskv1.ListRequest{WaitingForPerson: true}))
		if err != nil {
			needs.QuestionsUnknown = true
		} else {
			needs.Questions = len(waiting.Msg.Tasks)
		}
		held, err := longHolds(limited, tasks, read)
		if err != nil {
			needs.QuestionsUnknown = true
		}
		needs.Questions += len(held)
		noticing.Wait()
		return needs
	}
}

// untabbed are the pages that have no tab: what the bar calls each, and the tab
// that it belongs to, if any.
var untabbed = map[string]struct{ title, tab string }{
	"overview": {"Overview", "bootstrap"}, "changes": {"Changes", "bootstrap"}, "tasks": {"Tasks", "execution"},
	"views": {"Views", "knowledge"}, "trouble": {"Trouble", "for-you"}, "plan": {"The plan", "world"},
	"task": {title: "Task"}, "item": {title: "Item"}, "view": {title: "View"}, "decision": {title: "Decision"}, "passkey": {title: "Passkey"},
}

// Header is what the top of the page shows.
func (p page) Header() show.Header {
	here, marked := p.Name, p.Name
	if other, ok := untabbed[p.Name]; ok {
		here, marked = other.title, other.tab
	}
	for _, tab := range show.Tabs {
		if tab.Name == p.Name {
			here = tab.Title
		}
	}
	if p.Problem != "" {
		here = p.Title
	}
	header := show.Header{Tab: marked, Here: here, Reader: p.Reader, Live: true, Instance: p.Instance, Needs: p.Needs, RequestKey: p.RequestKey, From: p.From}
	if p.ReadAt != nil {
		header.ReadAt = clock(p.ReadAt)
	}
	return header
}
