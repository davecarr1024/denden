//go:build integration

package propose_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

type earlierWish struct {
	taskv1connect.TaskServiceClient
	task    *taskv1.Task
	readErr error
}

func (*earlierWish) Submit(context.Context, *connect.Request[taskv1.SubmitRequest]) (*connect.Response[taskv1.SubmitResponse], error) {
	return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("key in use"))
}

func (e *earlierWish) Get(context.Context, *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	if err := e.readErr; err != nil {
		e.readErr = nil
		return nil, err
	}
	return connect.NewResponse(&taskv1.GetResponse{Task: e.task}), nil
}

func TestWishRetryChecksTheEarlierTask(t *testing.T) {
	t.Parallel()
	key, wish := propose.NewWishKey(), "A quieter ring."
	input, err := anypb.New(&proposalv1.ProposeRequest{Wish: wish, Repository: &changev1.Repository{Name: project.Repository, Commit: wishedAt}})
	if err != nil {
		t.Fatal(err)
	}
	logs := &servertest.Logs{}
	prior := &earlierWish{task: &taskv1.Task{Id: key, Input: input, Contract: propose.Propose.Name, ContractVersion: propose.Propose.Version, CapMicrodollars: 2_000_000}}
	handler := propose.WishHandler(prior, strings.Repeat("f", 40), logs.Logger())
	form := wishForm(key, wish)
	prior.readErr = connect.NewError(connect.CodeUnavailable, errors.New("read interrupted"))
	if status, _, said := send(t, handler, "same-origin", form); status != http.StatusServiceUnavailable || !strings.Contains(said, "Reload this page") {
		t.Fatalf("unconfirmed wish gave %d: %s", status, said)
	}
	if status, to, said := send(t, handler, "same-origin", form); status != http.StatusSeeOther || to != "/for-you" {
		t.Fatalf("same form after recovery gave %d to %q: %s", status, to, said)
	}

	// A task that does not exist is refused too, but nobody can say that its form was
	// sent before.
	prior.readErr = connect.NewError(connect.CodeNotFound, errors.New("missing"))
	if status, _, said := send(t, handler, "same-origin", form); status != http.StatusConflict || !strings.Contains(said, "started nothing") || strings.Contains(said, "sent before") {
		t.Errorf("missing gave %d: %s", status, said)
	}

	for name, change := range map[string]func(){
		"cap":      func() { prior.task.CapMicrodollars++ },
		"contract": func() { prior.task.Contract = "another" },
		"version":  func() { prior.task.ContractVersion++ },
	} {
		prior.task.CapMicrodollars = 2_000_000
		prior.task.Contract = propose.Propose.Name
		prior.task.ContractVersion = propose.Propose.Version
		change()
		if status, _, said := send(t, handler, "same-origin", form); status != http.StatusConflict || !strings.Contains(said, "sent before") {
			t.Errorf("%s gave %d: %s", name, status, said)
		}
	}
}
