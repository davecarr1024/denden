package pages

import (
	"cmp"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

// annotation is a note, written after the fact, on one request. Its key is the
// repository with either the exact task or the number of the pull request.
type annotation struct {
	Repository, Task string
	Pull             int32
	// Name is what other annotations call the request.
	Name                           string
	Repeat, Abandoned, Coordinated bool
	Said                           string
	Planner                        string // Empty if no source identifies one.
	Related                        []string
}

// annotations are testimony from the roadmap about the five self-landings of
// 28 December 2026 and the other requests that they took. docs/watching.md
// tells the whole comparison. No source identifies a rescuer for any of them.
var annotations = []annotation{
	{
		Repository: "davecarr1024/denden", Task: "ask-8165893202", Name: "#104", Coordinated: true,
		Said: "A session held it back until the five self-landings were through, and its landing was a step by hand.",
	},
	{
		Repository: "davecarr1024/denden", Task: "ask-8166629969", Name: "the first try",
		Said:    "The first try at a wish opened no pull request and was asked again.",
		Related: []string{"#109", "#111"},
	},
	{
		Repository: "davecarr1024/denden", Task: "ask-8166665819", Name: "#109", Repeat: true, Abandoned: true,
		Said:    "The second try at that wish, dropped as #109: too large for a small problem.",
		Related: []string{"the first try", "#111"},
	},
	{
		Repository: "davecarr1024/denden", Pull: 111, Name: "#111", Repeat: true,
		Said:    "The third and simpler try at that wish. A session thought of the simpler one.",
		Planner: "a session",
		Related: []string{"the first try", "#109"},
	},
	{
		Repository: "davecarr1024/denden", Task: "ask-8166480581", Name: "#110", Abandoned: true,
		Said: "Dropped separately as #110: too much for a case that had not happened.",
	},
}

// tally is a count, told by the requests that make it up.
type tally struct {
	Name     string
	Requests []*taskv1.Task
}

// remark is an annotation on a request that was read.
type remark struct {
	annotation
	Request *taskv1.Task
	Links   []related
}

// related is another request that an annotation names. It has no task if that
// request was not read.
type related struct {
	Name string
	Task *taskv1.Task
}

// evidence sums up one reading of the requests for a change. A count of nothing
// is left out of Outcomes, and has no requests elsewhere, so that the page never
// says zero where it only knows of none.
type evidence struct {
	// Total counts the requests, each once.
	Total      int
	Outcomes   []tally
	Repair     []*taskv1.Task
	Documented []tally
	Remarks    []remark
}

// The outcomes, in the order in which they are shown.
const (
	outcomeSelfLanded = iota
	outcomeOpened
	outcomeStopped
	outcomeFailed
	outcomeCancelled
	outcomeUnfinished
	outcomeUnreadable
)

// tallyOf counts the rows of one reading.
func tallyOf(rows []changeRow) evidence {
	outcomes := []tally{
		outcomeSelfLanded: {Name: "Self-landed, as the request records"},
		outcomeOpened:     {Name: "Pull request opened, no landing recorded"},
		outcomeStopped:    {Name: "Stopped without a pull request"},
		outcomeFailed:     {Name: "Failed without a recorded pull request"},
		outcomeCancelled:  {Name: "Cancelled"},
		outcomeUnfinished: {Name: "Unfinished"},
		outcomeUnreadable: {Name: "Ended, but what came of it cannot be read"},
	}
	e := evidence{Documented: []tally{
		{Name: "Repeat requests"}, {Name: "Abandonments"}, {Name: "Outside coordination"},
	}}
	seen := map[string]bool{}
	found := map[string]*taskv1.Task{} // By the name of the annotation.
	for _, row := range rows {
		if seen[row.Task.Id] {
			continue
		}
		seen[row.Task.Id] = true
		e.Total++
		o := outcomeOf(row)
		outcomes[o].Requests = append(outcomes[o].Requests, row.Task)
		if row.RepairFailed != "" {
			e.Repair = append(e.Repair, row.Task)
		}
		repository := repositoryOf(row.Task)
		for _, a := range annotations {
			match := a.Repository == repository && (a.Task == row.Task.Id || (a.Pull != 0 && a.Pull == row.Pull.GetNumber()))
			if !match || found[a.Name] != nil {
				continue
			}
			found[a.Name] = row.Task
			for i, is := range []bool{a.Repeat, a.Abandoned, a.Coordinated} {
				if is {
					e.Documented[i].Requests = append(e.Documented[i].Requests, row.Task)
				}
			}
			e.Remarks = append(e.Remarks, remark{annotation: a, Request: row.Task})
		}
	}
	for i := range e.Remarks {
		for _, name := range e.Remarks[i].Related {
			e.Remarks[i].Links = append(e.Remarks[i].Links, related{Name: name, Task: found[name]})
		}
	}
	for _, o := range outcomes {
		if len(o.Requests) > 0 {
			e.Outcomes = append(e.Outcomes, o)
		}
	}
	return e
}

// outcomeOf says which one outcome a row records. A landing that was refused is
// no landing, and says nothing of what became of the pull request since.
func outcomeOf(row changeRow) int {
	switch {
	case !task.Final(row.Task.State):
		return outcomeUnfinished
	case row.Task.State == taskv1.State_STATE_CANCELLED:
		return outcomeCancelled
	case row.Task.State == taskv1.State_STATE_FAILED:
		return outcomeFailed
	case row.Landed != "":
		return outcomeSelfLanded
	case row.Pull != nil:
		return outcomeOpened
	case row.Stopped != "":
		return outcomeStopped
	}
	return outcomeUnreadable
}

// repositoryOf is the repository that a request for a change names, or nothing
// if that cannot be read.
func repositoryOf(t *taskv1.Task) string {
	in := &changev1.DevelopChangeRequest{}
	if cmp.Or(t.CompleteInput, t.Input).UnmarshalTo(in) != nil {
		return ""
	}
	return in.Request.GetRepository().GetName()
}
