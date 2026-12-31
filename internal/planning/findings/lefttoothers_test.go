package findings_test

import (
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/planning/findings"
)

func leftPacked(t *testing.T, value proto.Message) *anypb.Any {
	t.Helper()
	packed, err := anypb.New(value)
	if err != nil {
		t.Fatal(err)
	}
	return packed
}

// leftTask is a request that ended with this result.
func leftTask(t *testing.T, id string, asked *changev1.DevelopChangeRequest, result proto.Message) *taskv1.Task {
	t.Helper()
	return &taskv1.Task{
		Id: id, State: taskv1.State_STATE_SUCCEEDED, Input: leftPacked(t, asked),
		Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: leftPacked(t, result)}},
	}
}

func leftNotLanded(reasons ...string) *changev1.Developed {
	return &changev1.Developed{
		End:     &changev1.Developed_PullRequest{PullRequest: &changev1.PullRequest{Number: 1}},
		Landing: &changev1.Landing{Reasons: reasons},
	}
}

func leftStop(why changev1.Developed_Stopped) *changev1.Developed {
	return &changev1.Developed{End: &changev1.Developed_Stopped_{Stopped: why}}
}

func TestWhatIsLeftToOthersAgainAndAgain(t *testing.T) {
	t.Parallel()
	const moved = "main is no longer at the base of the change"
	review := &changev1.DevelopChangeRequest{}
	unreviewed := &changev1.DevelopChangeRequest{WithoutReview: true}
	// thrice is three requests that ended the same way, the latest first.
	thrice := func(asked *changev1.DevelopChangeRequest, result *changev1.Developed) []*taskv1.Task {
		return []*taskv1.Task{leftTask(t, "c", asked, result), leftTask(t, "b", asked, result), leftTask(t, "a", asked, result)}
	}
	finding := func(what, latest string) *planningv1.Finding {
		return &planningv1.Finding{What: what, Latest: latest, Requests: []string{"c", "b", "a"}}
	}
	repairs := func(why ...string) []*taskv1.Task {
		var tasks []*taskv1.Task
		for i, one := range why {
			result := leftNotLanded()
			result.RepairFailed = one
			tasks = append(tasks, leftTask(t, []string{"c", "b", "a"}[i], review, result))
		}
		return tasks
	}
	long := strings.Repeat("é", 2000)
	cancelled := thrice(review, leftStop(changev1.Developed_STOPPED_ROUND_LIMIT))
	for _, one := range cancelled {
		one.State = taskv1.State_STATE_CANCELLED
		one.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Reason: taskv1.Reason_REASON_CANCELLED}}}
	}
	var unreadable []*taskv1.Task
	for _, id := range []string{"c", "b", "a"} {
		unreadable = append(unreadable, leftTask(t, id, review, &changev1.Landing{Reasons: []string{moved}}))
	}

	for name, test := range map[string]struct {
		ended []*taskv1.Task
		want  []*planningv1.Finding
	}{
		"stopped at the last round": {
			thrice(review, leftStop(changev1.Developed_STOPPED_ROUND_LIMIT)),
			[]*planningv1.Finding{finding("stopped: the last round that was allowed still failed the check",
				"the last round that was allowed still failed the check")},
		},
		"stopped for a reason that is not known": {
			thrice(review, leftStop(changev1.Developed_STOPPED_UNSPECIFIED)),
			[]*planningv1.Finding{finding("stopped: for a reason that this program does not know",
				"for a reason that this program does not know")},
		},
		"not landed": {
			thrice(review, leftNotLanded(moved)),
			[]*planningv1.Finding{finding("not landed: "+moved, moved)},
		},
		"a repair failed": {
			repairs("no luck", "no luck", "no luck"),
			[]*planningv1.Finding{finding("repair failed: no luck", "no luck")},
		},
		"a reason twice in one request": {
			[]*taskv1.Task{
				leftTask(t, "c", review, leftNotLanded(moved, moved)),
				leftTask(t, "b", review, leftNotLanded(moved)),
			},
			nil,
		},
		"a reason twice counts once": {
			thrice(review, leftNotLanded(moved, moved)),
			[]*planningv1.Finding{finding("not landed: "+moved, moved)},
		},
		"two requests are too few": {thrice(review, leftNotLanded(moved))[:2], nil},
		"an approval alone": {
			thrice(review, leftNotLanded("a person has to approve it: cmd/x: it runs",
				"the project has a person land every change", "no signed yes may cover cmd/x")),
			nil,
		},
		"without a review": {thrice(unreviewed, leftNotLanded(moved)), nil},
		"without a review, stopped": {
			thrice(unreviewed, leftStop(changev1.Developed_STOPPED_NOTHING_CHANGED)),
			[]*planningv1.Finding{finding("stopped: the fix of a failed check changed nothing",
				"the fix of a failed check changed nothing")},
		},
		"only what differs is different": {
			repairs(
				"GitHub's answer about 4f2a9c1 in internal/a/a.go:\n'x y' and \"z\" at README.md",
				"GitHub's answer about 9b00e12 in cmd/b:\n'u' and \"v \\\" w\" at AGENTS.md",
				"GitHub's answer about 77aa in docs/c.md:\n`t` and \"\" at go.mod",
			),
			[]*planningv1.Finding{finding("repair failed: GitHub's answer about … in … … and … at …",
				"GitHub's answer about 4f2a9c1 in internal/a/a.go:\n'x y' and \"z\" at README.md")},
		},
		"the name of the request": {
			[]*taskv1.Task{
				leftTask(t, "fix-the-box", review, leftNotLanded("fix-the-box, was refused")),
				leftTask(t, "add-a-door", review, leftNotLanded("add-a-door, was refused")),
				leftTask(t, "mend-it", review, leftNotLanded("mend-it, was refused")),
			},
			[]*planningv1.Finding{{
				What: "not landed: … was refused", Latest: "fix-the-box, was refused",
				Requests: []string{"fix-the-box", "add-a-door", "mend-it"},
			}},
		},
		"long words are cut at a letter": {
			repairs(long, long, long),
			[]*planningv1.Finding{finding("repair failed: "+long[:2*160], long[:2*1500])},
		},
		"nothing said":      {thrice(review, leftNotLanded(" ")), nil},
		"cancelled":         {cancelled, nil},
		"unreadable":        {unreadable, nil},
		"nothing was ended": {nil, nil},
		"the most frequent first, then by their words": {
			append(thrice(review, leftNotLanded("z", "y")), leftTask(t, "0", review, leftNotLanded("z"))),
			[]*planningv1.Finding{
				{What: "not landed: z", Latest: "z", Requests: []string{"c", "b", "a", "0"}},
				finding("not landed: y", "y"),
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// The order must not depend on that of a map.
			for range 10 {
				got := findings.LeftToOthers(slices.Clone(test.ended))
				if !slices.EqualFunc(got, test.want, func(a, b *planningv1.Finding) bool { return proto.Equal(a, b) }) {
					t.Fatalf("findings = %v, want %v", got, test.want)
				}
			}
		})
	}
}
