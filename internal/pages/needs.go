package pages

import (
	"context"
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
// of the Trouble page. Without noticed, nothing is noticed.
func Needs(tasks taskv1connect.TaskServiceClient, noticed func(context.Context) (trouble.Report, error)) show.ReadNeeds {
	return func(ctx context.Context) show.Needs {
		var needs show.Needs
		limited, cancel := context.WithTimeout(ctx, needLimit)
		defer cancel()
		waiting, err := tasks.List(limited, connect.NewRequest(&taskv1.ListRequest{WaitingForPerson: true}))
		if err != nil {
			needs.QuestionsUnknown = true
		} else {
			needs.Questions = len(waiting.Msg.Tasks)
		}
		if noticed == nil {
			needs.CasesUnknown = true
			return needs
		}
		again, stop := context.WithTimeout(ctx, needLimit)
		defer stop()
		report, err := noticed(again)
		needs.Cases = len(report.Cases)
		// As on the Trouble page, no case says nothing if nobody looked lately.
		needs.CasesUnknown = err != nil || report.Stale && needs.Cases == 0
		return needs
	}
}

// pageNames are what the bar calls the pages that have no tab.
var pageNames = map[string]string{"task": "Task", "item": "Item", "view": "View", "decision": "Decision", "passkey": "Passkey"}

// Header is what the top of the page shows.
func (p page) Header() show.Header {
	here := pageNames[p.Name]
	for _, tab := range show.Tabs {
		if tab.Name == p.Name {
			here = tab.Title
		}
	}
	if p.Problem != "" {
		here = p.Title
	}
	header := show.Header{Tab: p.Name, Here: here, Live: true, Instance: p.Instance, Needs: p.Needs, RequestKey: p.RequestKey}
	if p.ReadAt != nil {
		header.ReadAt = clock(p.ReadAt)
	}
	return header
}
