package pages_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/propose"
)

// heldTasks answers Get with the tasks that it holds, and nothing else.
type heldTasks struct {
	taskv1connect.TaskServiceClient
	held map[string]*taskv1.Task
}

func (h heldTasks) Get(_ context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	found, ok := h.held[r.Msg.Id]
	if !ok {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("not read"))
	}
	return connect.NewResponse(&taskv1.GetResponse{Task: found}), nil
}

func TestAnOpenProposalSaysWhoCanReadItsNote(t *testing.T) {
	t.Parallel()
	const note = `<p class="why">Development agents can only see GitHub, not this page. A note beside Yes goes into every change request. Anyone can read it on the pull request. Leave out private details.</p>`
	// Every question reads the same, so only who asks can tell them apart.
	brief := &decisionv1.Brief{Title: "Hear about decisions", Options: []*decisionv1.Option{{Key: "yes", Label: "Yes, build it"}, {Key: "no", Label: "No"}}}
	held := map[string]*taskv1.Task{}
	hold := func(id, contract string, input proto.Message) {
		task := &taskv1.Task{Id: id, Contract: contract, Human: true}
		if input != nil {
			value, err := anypb.New(input)
			if err != nil {
				t.Fatal(err)
			}
			task.CompleteInput = value
		}
		held[id] = task
	}
	ask := func(id string) {
		hold(id, decision.Decide.Name, &decisionv1.DecideRequest{Brief: brief})
	}
	hold("first", propose.Propose.Name, nil)
	ask("first/decide")
	hold("later/follow-up", propose.FollowUp.Name, nil)
	ask("later/follow-up/decide")
	ask("alone")
	hold("other", "denden.test.v1.Other", nil)
	ask("other/decide")
	hold("first/approve", decision.Approve.Name, &decisionv1.ApproveRequest{Brief: brief})
	// The tasks that ask these are not held, so reading them fails: a proposal, and the
	// change of a proposal's first step.
	ask("lost/decide")
	ask("lost-step-1/decide")
	// Nothing can be typed beside an answer, so who asked it is not read.
	ask("gone/decide")
	answer, err := anypb.New(&decisionv1.Response{Choice: "yes"})
	if err != nil {
		t.Fatal(err)
	}
	held["gone/decide"].Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: answer}}
	handler := pages.Handler(pages.API{Tasks: heldTasks{held: held}}, "denden", "test", slog.New(slog.DiscardHandler))

	get := func(path string, want int) string {
		t.Helper()
		got := httptest.NewRecorder()
		handler.ServeHTTP(got, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if got.Code != want {
			t.Errorf("%s = %d, want %d:\n%s", path, got.Code, want, got.Body)
		}
		return got.Body.String()
	}
	// A phone alert opens /decision, and the map opens /for-you with the same ID.
	for _, path := range []string{
		"/decision?id=first%2Fdecide", "/for-you?id=first%2Fdecide", "/decision?id=later%2Ffollow-up%2Fdecide",
		"/decision?id=lost%2Fdecide", "/decision?id=lost-step-1%2Fdecide",
	} {
		body := get(path, http.StatusOK)
		if !strings.Contains(body, "<h1>Hear about decisions</h1>") || !strings.Contains(body, `value="yes">Yes, build it</button>`) {
			t.Errorf("%s does not show the question and its form:\n%s", path, body)
		}
		at, text := strings.Index(body, note), strings.Index(body, `<textarea name="text"`)
		if at < 0 || text < at || strings.Count(body[at:text], "<") != 3 {
			t.Errorf("%s does not say it next to the optional text:\n%s", path, body)
		}
	}
	for _, path := range []string{"/decision?id=alone", "/decision?id=other%2Fdecide", "/decision?id=first%2Fapprove"} {
		if body := get(path, http.StatusOK); !strings.Contains(body, `<textarea name="text"`) || strings.Contains(body, "Development agents") {
			t.Errorf("%s is not an open question without the note:\n%s", path, body)
		}
	}
	// A question that cannot be read itself fails the page.
	get("/decision?id=unread", http.StatusServiceUnavailable)
	if body := get("/decision?id=gone%2Fdecide", http.StatusOK); !strings.Contains(body, `<p class="said">Yes, build it</p>`) {
		t.Errorf("the recorded answer is not shown:\n%s", body)
	}
}
