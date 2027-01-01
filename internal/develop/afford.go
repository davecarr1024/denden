package develop

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/work"
)

// cappedSince is the number of the first version that starts no repair that the
// request's cap cannot pay for.
const cappedSince = 18

// overCap says why what is left of the request's cap cannot pay for the repair of a
// further round. It returns "" if it can, or if that cannot be told.
//
// The price is the least that an attempt to write or to fix has set aside for this
// request. What is left is the cap less what attempts have reported that they cost,
// and less what was set aside for one that ended without saying. What is set aside
// for one that still runs is not taken off, because it can come back.
//
// taken is the key of the step that is submitted only if the cap can pay. If it is
// there, an earlier attempt found that it can. before holds the keys of the steps
// that the task may have submitted when it first decides. If it has another one, an
// earlier attempt went on without the repair, and this one does too, also if a late
// report of a cost has since left more of the cap. What such a step cost does not
// count.
//
// The reason does not say what is left, which can still change. An attempt that
// starts over may have to submit the reason again, unchanged.
func overCap(ctx context.Context, t *work.Task, taken string, before ...string) (string, error) {
	if older, err := begunBefore(ctx, t, cappedSince); err != nil || older {
		return "", err
	}
	if _, err := t.Get(ctx, t.ID+"/"+taken); connect.CodeOf(err) != connect.CodeNotFound {
		return "", err
	}
	// Where the first writer cost nothing, nothing else needs to be read.
	first, err := firstWrite(ctx, t)
	free := func(a *taskv1.Attempt) bool { return a.ReservedMicrodollars == 0 }
	if err != nil || len(first.GetAttempts()) == 0 || slices.ContainsFunc(first.GetAttempts(), free) {
		return "", err
	}
	root, _, _ := strings.Cut(t.ID, "/")
	tasks, err := t.List(ctx, root)
	if err != nil {
		return "", err
	}
	var limit, spent int64
	var prices []int64
	wentOn := false
	for _, one := range tasks {
		if one.Id == root {
			limit = one.CapMicrodollars
		}
		if below, own := strings.CutPrefix(one.Id, t.ID+"/"); own {
			step, _, _ := strings.Cut(below, "/")
			if !slices.Contains(before, step) {
				wentOn = true
				continue
			}
		}
		writes := one.Contract == WriteChange.Name || one.Contract == FixChange.Name
		for _, attempt := range one.Attempts {
			charged := attempt.Usage.GetMicrodollars()
			if attempt.Usage == nil && attempt.State != taskv1.AttemptState_ATTEMPT_STATE_ACTIVE {
				charged = attempt.ReservedMicrodollars
			}
			spent += charged
			if writes {
				prices = append(prices, attempt.ReservedMicrodollars)
			}
		}
	}
	if len(prices) == 0 || !wentOn && slices.Min(prices) <= limit-spent {
		return "", nil
	}
	return fmt.Sprintf("no repair was started, because less is left of the cap than %s, the least that an attempt to write or fix has set aside for this request",
		dollars(slices.Min(prices))), nil
}

// firstWrite returns the task that first wrote the change of a request, or nil if
// there is none above the given task.
func firstWrite(ctx context.Context, t *work.Task) (*taskv1.Task, error) {
	parts := strings.Split(t.ID, "/")
	for i := range parts {
		write, err := t.Get(ctx, strings.Join(parts[:i+1], "/")+"/write")
		if connect.CodeOf(err) != connect.CodeNotFound {
			return write, err
		}
	}
	return nil, nil
}

// dollars writes an amount of millionths of a dollar, which is not negative.
func dollars(microdollars int64) string {
	return fmt.Sprintf("$%d.%06d", microdollars/1_000_000, microdollars%1_000_000)
}
