package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/work"
)

// quotaLimit is how long the program may take to say how full the plan is.
const quotaLimit = time.Minute

// replyLimit is how many bytes of the server's replies are read.
const replyLimit = 4 << 20

// weeklyName ends the name of every window that is a week long, and unknownName
// of every window whose length the program does not say.
const weeklyName, unknownName = "weekly", "window"

// readQuota asks the program's app server how full the plan is. It asks no
// model, so it uses none of the plan.
const readQuota = `{"id":1,"method":"initialize","params":{"clientInfo":{"name":"denden","version":"1"}}}
{"method":"initialized"}
{"id":2,"method":"account/rateLimits/read"}
`

type window struct {
	Minutes     *int   `json:"windowDurationMins"`
	UsedPercent *int   `json:"usedPercent"`
	ResetsAt    *int64 `json:"resetsAt"`
}

type limit struct {
	Primary   *window `json:"primary"`
	Secondary *window `json:"secondary"`
	// Reached and SpendControlReached say that the plan is used up, whatever
	// its windows say.
	Reached             *string `json:"rateLimitReachedType"`
	SpendControlReached *bool   `json:"spendControlReached"`
}

// usedUp reports whether the limit says that the plan is used up.
func (l limit) usedUp() bool {
	return l.Reached != nil || l.SpendControlReached != nil && *l.SpendControlReached
}

type reply struct {
	ID    int `json:"id"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Result struct {
		Allowed *bool            `json:"ordinaryUsageAllowed"`
		Limit   *limit           `json:"rateLimits"`
		ByID    map[string]limit `json:"rateLimitsByLimitId"`
	} `json:"result"`
}

// Quota returns how full each window of the ChatGPT plan is, as the program
// reports it. It counts everything that uses the plan, not only Denden. It works
// only with a ChatGPT login.
//
// If the program cannot say, the error is a *work.Postponement, unless the
// context ended.
func (c CLI) Quota(ctx context.Context) ([]model.Window, error) {
	limited, cancel := context.WithTimeout(ctx, quotaLimit)
	defer cancel()
	answer, err := c.askAppServer(limited)
	switch {
	case ctx.Err() != nil:
		return nil, context.Cause(ctx)
	case err == nil && answer.Error == nil:
		windows := answer.windows()
		if c.Report != nil && len(windows) > 0 {
			c.Report(context.WithoutCancel(ctx), windows)
		}
		return windows, nil
	case err == nil:
		if refusal := refused(answer.Error.Message); refusal != nil {
			return nil, refusal
		}
		err = errors.New(clean(answer.Error.Message))
	}
	// Why it failed is not part of what a task waits for.
	return nil, fmt.Errorf("read the plan's usage: %w: %w", err,
		&work.Postponement{Unavailable: true, Delay: limitDelay, WaitingFor: "Codex to say how full the ChatGPT plan is"})
}

// askAppServer runs the program's app server for one request.
func (c CLI) askAppServer(ctx context.Context) (reply, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	command := c.command(ctx, "/", "app-server", "--disable", "apps", "--disable", "plugins")
	input, noInput := command.StdinPipe()
	output, noOutput := command.StdoutPipe()
	if err := errors.Join(noInput, noOutput, command.Start()); err != nil {
		return reply{}, fmt.Errorf("start Codex: %w", err)
	}
	// The server runs until it is stopped, and drops what it has not answered
	// if its input ends first.
	defer func() { stop(); _ = command.Wait() }()
	// A program that ends before it reads this gives no answer, which says enough.
	_, _ = io.WriteString(input, readQuota)
	lines := bufio.NewScanner(io.LimitReader(output, replyLimit))
	lines.Buffer(nil, replyLimit)
	for lines.Scan() {
		var answer reply
		if json.Unmarshal(lines.Bytes(), &answer) == nil && answer.ID == 2 {
			return answer, nil
		}
	}
	return reply{}, errors.New("the program ended without an answer")
}

// name says how long a window is.
func (w window) name() string {
	switch {
	case w.Minutes == nil:
		return unknownName
	case *w.Minutes == 5*60:
		return "5-hour"
	case *w.Minutes == 7*24*60:
		return weeklyName
	default:
		return strconv.Itoa(*w.Minutes) + "-minute"
	}
}

// windows returns every window of every limit. A plan that says it is used up
// has one that is full. Otherwise, if a window that is there has no number, how
// full the plan is is not known, and no window is returned. A limit need not
// have both windows.
func (r reply) windows() []model.Window {
	limits := r.Result.ByID
	if len(limits) == 0 && r.Result.Limit != nil {
		limits = map[string]limit{"": *r.Result.Limit}
	}
	var windows []model.Window
	// What rateLimits says counts even if its windows are not taken.
	usedUp := r.Result.Allowed != nil && !*r.Result.Allowed || r.Result.Limit != nil && r.Result.Limit.usedUp()
	unknown := false
	for _, id := range slices.Sorted(maps.Keys(limits)) {
		l := limits[id]
		usedUp = usedUp || l.usedUp()
		for _, w := range []*window{l.Primary, l.Secondary} {
			if w == nil {
				continue
			}
			if w.UsedPercent == nil {
				unknown = true
				continue
			}
			known := model.Window{Name: w.name(), UsedPercent: *w.UsedPercent}
			if len(limits) > 1 && id != "codex" {
				known.Name = id + " " + known.Name
			}
			if w.ResetsAt != nil {
				known.Resets = time.Unix(*w.ResetsAt, 0)
			}
			windows = append(windows, known)
		}
	}
	switch {
	case usedUp:
		windows = append(windows, model.Window{Name: "limit reached", UsedPercent: 100})
	case unknown:
		return nil
	}
	return windows
}
