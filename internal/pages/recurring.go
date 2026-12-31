package pages

// Below what was learned, the page Knowledge says what keeps going wrong: the
// findings that the latest choice of next work with a record of them was given.
// It also says how many lessons are kept. Both are read from what is recorded, and no model
// is asked.

import (
	"context"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/task"
)

const (
	// recurringListed is how many of the latest choices and their changes are
	// looked through.
	recurringListed = 100
	// findingsSince is the first version of ChooseNext that is told of findings.
	// An older choice without any was not told that there are none.
	findingsSince = 2
	// What the name of a choice begins with, and what that of its change adds to
	// it. The desk names them so.
	choicePrefix, choiceChange = "next-", "-change"
)

// recurringBoard is what the page says of what keeps going wrong.
type recurringBoard struct {
	// Problem says why there is nothing to show.
	Problem string
	// Choice is the ID of the choice that was told this, made At, and Change
	// that of the change that it led to, or "".
	Choice, Change string
	At             *timestamppb.Timestamp
	Findings       []recurringLine
}

// recurringLine is one finding, in how many requests it was, and whether the
// choice took it up.
type recurringLine struct {
	What     string
	Requests int
	Took     string
}

// recurring reads the findings of the latest choice that has a record of them,
// which may be that there are none. One list of tasks has both the choices and
// their changes, so no task is read alone.
func (p pages) recurring(ctx context.Context) recurringBoard {
	// A reader would get no words, and every finding under the same hidden name.
	if authority.Reader(ctx) {
		return recurringBoard{Problem: "Only who may act here sees what keeps going wrong."}
	}
	listed, err := p.list(ctx, &taskv1.ListRequest{Roots: true, LastChangedFirst: true, Limit: recurringListed, IdPrefix: choicePrefix})
	if err != nil {
		// The error itself may hold an address.
		p.log.ErrorContext(ctx, "the choices of next work could not be read", "code", connect.CodeOf(err))
		return recurringBoard{Problem: "Denden cannot read its choices of next work now."}
	}
	var latest *taskv1.Task
	var findings []*planningv1.Finding
	for _, t := range listed.Tasks {
		asked := &planningv1.ChooseNextRequest{}
		if t.Contract != planning.ChooseNext.Name || t.Input.UnmarshalTo(asked) != nil ||
			t.ContractVersion < findingsSince && len(asked.Record.GetFindings()) == 0 {
			continue
		}
		if latest == nil || t.SubmittedAt.AsTime().After(latest.SubmittedAt.AsTime()) {
			latest, findings = t, asked.Record.GetFindings()
		}
	}
	if latest == nil {
		return recurringBoard{Problem: "No choice of next work among the latest has such a record yet."}
	}
	board := recurringBoard{Choice: latest.Id, At: latest.SubmittedAt}
	if slices.ContainsFunc(listed.Tasks, func(t *taskv1.Task) bool {
		return t.Id == latest.Id+choiceChange && t.Contract == develop.DevelopChange.Name
	}) {
		board.Change = latest.Id + choiceChange
	}
	choice := &planningv1.Choice{}
	picked := latest.Outcome.GetValue().UnmarshalTo(choice) == nil
	for _, f := range findings {
		took := "Not taken up by this choice."
		switch {
		case !task.Final(latest.State):
			took = "The choice has not ended."
		case !picked:
			took = "The choice ended without picking anything."
		case choice.Pick.GetPiece().GetFinding() == f.Id:
			took = "Taken up by this choice."
		}
		board.Findings = append(board.Findings, recurringLine{What: f.What, Requests: len(f.Requests), Took: took})
	}
	return board
}

// lessonCount counts the lessons that are kept, as Bootstrap lists them. It
// reports false if they cannot be read.
func (p pages) lessonCount(ctx context.Context) (int, bool) {
	listed, err := p.Knowledge.ListItems(ctx, connect.NewRequest(&knowledgev1.ListItemsRequest{Prefix: lessonPrefix, Type: lessonType}))
	if err != nil {
		p.log.ErrorContext(ctx, "the lessons could not be counted", "code", connect.CodeOf(err))
		return 0, false
	}
	count := 0
	for _, summary := range listed.Msg.Items {
		if strings.HasPrefix(summary.GetRef().GetItem(), lessonPrefix) && summary.Type == lessonType {
			count++
		}
	}
	return count, true
}
