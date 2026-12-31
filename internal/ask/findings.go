package ask

import (
	"cmp"
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/planning"
)

const (
	// often is in how many requests something has to go wrong to be a finding. Changes to
	// the same page can break the same test twice.
	often = 3
	// maxFindings is how many findings a choice is shown.
	maxFindings = 5
	// manyTests is how many tests one broken change can fail at once. More say nothing
	// about any of them.
	manyTests = 5
	// givenUp begins the name of a proposal on a finding.
	givenUp = "unrepaired-"
	// maxWhat is the most letters that say what went wrong.
	maxWhat = 160
)

var (
	failedTest = regexp.MustCompile(`(?m)^\s*--- FAIL: (Test\w+) `)
	// varying is what differs from one time to the next.
	varying = regexp.MustCompile(`"[^"]*"|'[^']*'|\S*[0-9/]\S*`)
)

// findings says what went wrong in several of these requests, which come with the latest
// first. Repaired holds the commit of the last repair of each finding that is on main. A
// request that began without it says nothing about the repair.
func (d Desk) findings(ctx context.Context, requests []*taskv1.Task, repaired map[string]string) ([]*planningv1.Finding, error) {
	found := map[string]*planningv1.Finding{}
	for _, request := range requests {
		asked := &changev1.DevelopChangeRequest{}
		_ = request.Input.UnmarshalTo(asked) // mine has read it already.
		base := asked.Request.Repository.GetCommit()
		listed, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Root: request.Id}))
		if err != nil {
			return nil, err
		}
		for _, t := range listed.Msg.Tasks {
			for what, said := range wrong(t) {
				id := findingID(what)
				if fix := repaired[id]; fix != "" {
					common, err := d.Hub.MergeBase(ctx, fix, base)
					if err != nil {
						return nil, err
					}
					if common != fix {
						continue
					}
				}
				f := found[id]
				if f == nil {
					f = &planningv1.Finding{Id: id, What: what, Latest: said}
					found[id] = f
				}
				if name := shownName(request.Id); !slices.Contains(f.Requests, name) {
					f.Requests = append(f.Requests, name)
				}
			}
		}
	}
	var all []*planningv1.Finding
	for _, f := range found {
		if len(f.Requests) >= often {
			all = append(all, f)
		}
	}
	slices.SortFunc(all, func(a, b *planningv1.Finding) int {
		return cmp.Or(cmp.Compare(len(b.Requests), len(a.Requests)), cmp.Compare(a.Id, b.Id))
	})
	return all[:min(len(all), maxFindings)], nil
}

// giveUp takes the findings out of a record that enough repairs did not end, and has a
// proposal made for one of them, once, so that the owner hears of it and decides. Asked
// says that another proposal goes on or waits for an answer, and then it asks for none.
func (d Desk) giveUp(ctx context.Context, base string, record *planningv1.Record, asked bool) error {
	var left []*planningv1.Finding
	for _, f := range record.Findings {
		key := givenUp + f.Id
		// The repairs may be too long ago for the record.
		known, err := d.find(ctx, key)
		if err != nil {
			return err
		}
		if known == nil && planning.Repairs(record, f.Id) < planning.MaxRepairs {
			left = append(left, f)
			continue
		}
		if known != nil || asked {
			continue
		}
		asked = true
		if _, err := d.run(ctx, byDenden, []string{"propose", "-key", key, "-cap", strconv.Itoa(proposalCap), d.Hub.Repository + "@" + base, fmt.Sprintf(
			`End something that goes wrong again and again. Denden found it in its own record, and %d repairs of its own did not end it. Find out why they did not, and propose what would, or say that it is better left. No test may be skipped or check less, and no limit loosened.

What goes wrong: %s, in %s. The last time it said:
%s`, planning.MaxRepairs, f.What, strings.Join(f.Requests, ", "), f.Latest)}); err != nil {
			return err
		}
	}
	record.Findings = left
	return nil
}

// findingID names what went wrong. It is short, because a model has to repeat it.
func findingID(what string) string { return fmt.Sprintf("f-%x", sha256.Sum256([]byte(what)))[:10] }

// wrong says what went wrong in one task, and what was said about it.
func wrong(t *taskv1.Task) map[string]string {
	all := map[string]string{}
	checked := &changev1.Checked{}
	if returned(t, checked) && checked.Result == changev1.Checked_RESULT_FAILED {
		tests := map[string]string{}
		for _, at := range failedTest.FindAllStringSubmatchIndex(checked.Log, -1) {
			tests[checked.Log[at[2]:at[3]]] = short(checked.Log[at[0]:])
		}
		if len(tests) <= manyTests {
			for name, said := range tests {
				all["GitHub's check failed on "+name] = said
			}
		}
	}
	f := t.Outcome.GetFailure()
	if f.GetCause() != "" || f.GetReason() == taskv1.Reason_REASON_CANCELLED {
		return all // It is found in the task that caused it, or a person wanted it.
	}
	failed := func(explanation string) {
		all[strings.TrimPrefix(t.Contract, "denden.")+" failed: "+cause(explanation)] = short(explanation)
	}
	for _, a := range t.Attempts {
		if a.State == taskv1.AttemptState_ATTEMPT_STATE_FAILED {
			failed(a.Explanation)
		}
	}
	if f != nil {
		failed(f.Explanation)
	}
	return all
}

// cause is what an explanation says, without what differs from one time to the next.
func cause(explanation string) string {
	said := []rune(strings.Join(strings.Fields(varying.ReplaceAllString(short(explanation), "…")), " "))
	return string(said[:min(len(said), maxWhat)])
}
