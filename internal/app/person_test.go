package app_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/app"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// scheduler is a server without tasks. It passes on what a worker offers.
type scheduler struct {
	taskv1connect.UnimplementedTaskServiceHandler
	offered func([]*taskv1.Offer)
}

func (s scheduler) Claim(_ context.Context, req *connect.Request[taskv1.ClaimRequest]) (*connect.Response[taskv1.ClaimResponse], error) {
	s.offered(slices.Concat(req.Msg.Offers, req.Msg.Registrations))
	return connect.NewResponse(&taskv1.ClaimResponse{}), nil
}

func (scheduler) List(context.Context, *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	return connect.NewResponse(&taskv1.ListResponse{}), nil
}

func (s scheduler) start(t *testing.T) string {
	t.Helper()
	_, handler := taskv1connect.NewTaskServiceHandler(s)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server.URL
}

// environment returns settings, with the secret of servertest unless they have one.
func environment(values map[string]string) func(string) string {
	return func(key string) string {
		if value, set := values[key]; set || key != config.WorkerSecret {
			return value
		}
		return servertest.Secret
	}
}

func TestSettingsChooseHowAWorkerCompares(t *testing.T) {
	t.Parallel()
	for setting, want := range map[string][]string{
		"":                   {"Compare by rules", "Judge by rules"},
		"rules":              {"Compare by rules", "Judge by rules"},
		"rules-per-project":  {"Compare by per-project", "Judge by rules"},
		"claude":             {"Compare by claude-code/haiku", "Judge by claude-code/haiku"},
		"claude-per-project": {"Compare by per-project", "Judge by claude-code/haiku"},
		"none":               nil,
	} {
		t.Run(setting, func(t *testing.T) {
			t.Parallel()
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			offers := make(chan []*taskv1.Offer, 1)
			url := scheduler{offered: func(o []*taskv1.Offer) {
				select {
				case offers <- o:
				default:
				}
				stop()
			}}.start(t)

			code := app.Run(ctx, []string{"work"}, environment(map[string]string{
				config.ServerURL: url, config.Compare: setting, config.ClaudeModel: "haiku",
				config.ClaudeQuota: "claude-plan",
			}), &bytes.Buffer{}, &bytes.Buffer{})

			if code != 0 {
				t.Errorf("exit code is %d, want 0", code)
			}
			var compares []string
			others := 0
			for _, o := range <-offers {
				name := o.Contract[strings.LastIndex(o.Contract, ".")+1:]
				// Only Claude draws on its plan, and only when it is asked.
				if plan := o.Quota; plan != "" != strings.HasPrefix(o.Implementation, "claude-code/") {
					t.Errorf("%s by %s draws on %q", name, o.Implementation, plan)
				}
				if name == "Compare" || name == "Judge" {
					compares = append(compares, name+" by "+o.Implementation)
				} else {
					others++
				}
			}
			if slices.Sort(compares); !slices.Equal(compares, want) || others != 11 {
				t.Errorf("the worker offers %q and %d others, want %q and 11", compares, others, want)
			}
		})
	}
}

func TestAWorkerThatWritesDoesNothingElse(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	offers := make(chan []*taskv1.Offer, 1)
	url := scheduler{offered: func(o []*taskv1.Offer) {
		select {
		case offers <- o:
		default:
		}
		stop()
	}}.start(t)

	code := app.Run(ctx, []string{"work"}, environment(map[string]string{
		config.ServerURL: url, config.Write: "claude", config.ClaudeModel: "haiku", config.JudgeModel: "judge", config.ClaudeBudget: "4",
	}), &bytes.Buffer{}, &bytes.Buffer{})

	if code != 0 {
		t.Errorf("exit code is %d, want 0", code)
	}
	var got []string
	for _, o := range <-offers {
		got = append(got, fmt.Sprintf("%s by %s for %d", o.Contract[strings.LastIndex(o.Contract, ".")+1:], o.Implementation, o.MaxMicrodollars))
	}
	slices.Sort(got)
	if want := []string{
		"AvailableOpinion by claude-code/haiku for 4000000", "AvailableProjectDefects by claude-code/haiku for 1000000",
		"ChooseParts by claude-code/haiku for 1000000",
		"DraftProposal by claude-code/haiku for 1000000",
		"ExplainChange by claude-code/judge for 1000000",
		"FindSimplifications by claude-code/haiku for 1000000",
		"FixChange by claude-code/haiku for 4000000",
		"JudgeAlignment by claude-code/judge for 2000000", "JudgeChange by claude-code/judge for 1000000",
		"JudgePiece by claude-code/judge for 2000000",
		"PickNext by claude-code/judge for 2000000",
		"SecondOpinion by claude-code/haiku for 4000000", "WordChange by claude-code/haiku for 2000000", "WriteChange by claude-code/haiku for 4000000",
	}; !slices.Equal(got, want) {
		t.Errorf("the worker offers %q, want %q", got, want)
	}
}

func TestCommandsForPeople(t *testing.T) {
	t.Parallel()
	url := scheduler{}.start(t)
	for name, test := range map[string]struct {
		args []string
		url  string
		code int
		want string
	}{
		"success":         {[]string{"tasks"}, url, 0, "TASK"},
		"failure":         {[]string{"cancel", "a", "why"}, url, 1, "denden: unimplemented"},
		"wrong arguments": {[]string{"tasks", "please"}, url, 2, "usage: denden"},
		"no address":      {[]string{"tasks"}, "server", 1, "denden: set DENDEN_SERVER_URL"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, notes := &bytes.Buffer{}, &bytes.Buffer{}
			code := app.Run(t.Context(), test.args, environment(map[string]string{config.ServerURL: test.url}), out, notes)
			if code != test.code || !strings.HasPrefix(out.String(), test.want) {
				t.Errorf("exit code %d and output:\n%s\nwant %d and %q", code, out, test.code, test.want)
			}
			if used := "using " + url + "\n"; test.url == url && notes.String() != used {
				t.Errorf("noted %q, want %q", notes, used)
			}
		})
	}
}

func TestAWorkerRefusesAnUnknownWayToCompare(t *testing.T) {
	t.Parallel()
	for _, setting := range []string{"guess", "none-per-project"} {
		out := &bytes.Buffer{}
		code := app.Run(t.Context(), []string{"work"}, environment(map[string]string{
			config.ServerURL: "http://127.0.0.1:1", config.Compare: setting,
		}), out, out)
		if code != 1 || !strings.Contains(out.String(), "DENDEN_COMPARE must be") {
			t.Errorf("%s gave exit code %d and\n%s", setting, code, out)
		}
	}
}

func TestSettingsChooseHowAWorkerReviews(t *testing.T) {
	t.Parallel()
	for setting, want := range map[string]string{
		"": "", "none": "", "claude": "claude-code/sonnet", "codex": "codex/gpt-6.2-astra",
	} {
		t.Run(setting, func(t *testing.T) {
			t.Parallel()
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			offers := make(chan []*taskv1.Offer, 1)
			url := scheduler{offered: func(o []*taskv1.Offer) {
				select {
				case offers <- o:
				default:
				}
				stop()
			}}.start(t)

			code := app.Run(ctx, []string{"work"}, environment(map[string]string{
				config.ServerURL: url, config.Review: setting,
			}), &bytes.Buffer{}, &bytes.Buffer{})

			var defects string
			for _, o := range <-offers {
				if strings.HasSuffix(o.Contract, ".FindDefects") {
					defects = o.Implementation
				}
			}
			if code != 0 || defects != want {
				t.Errorf("exit code %d, defects found by %q, want %q", code, defects, want)
			}
		})
	}
}

func TestAWorkerRefusesAnUnknownReviewer(t *testing.T) {
	t.Parallel()
	out := &bytes.Buffer{}
	code := app.Run(t.Context(), []string{"work"}, environment(map[string]string{
		config.ServerURL: "http://127.0.0.1:1", config.Review: "guess",
	}), out, out)
	if code != 1 || !strings.Contains(out.String(), "DENDEN_REVIEW must be") {
		t.Errorf("exit code %d and\n%s", code, out)
	}
}

func TestAWorkerThatWritesDoesNotAlsoReview(t *testing.T) {
	t.Parallel()
	out := &bytes.Buffer{}
	code := app.Run(t.Context(), []string{"work"}, environment(map[string]string{
		config.ServerURL: "http://127.0.0.1:1", config.Write: "claude", config.Review: "codex",
		config.ClaudeQuota: "claude-plan",
	}), out, out)
	if code != 1 || !strings.Contains(out.String(), "does nothing else") {
		t.Errorf("exit code %d and\n%s", code, out)
	}
}
