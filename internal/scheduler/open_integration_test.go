//go:build integration

package scheduler_test

import (
	"fmt"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func approvals(s server) server {
	s.Service = scheduler.NewService(s.pool, s.logs.Logger(), scheduler.Options{
		Lease: lease, Human: func(name string) bool { return name == decision.Approve.Name },
	})
	return s
}

func question(repository, head string) tt.Work {
	return tt.Any(decision.Approve.Name, &decisionv1.ApproveRequest{
		Repository: repository, Head: head,
		Brief: &decisionv1.Brief{Options: []*decisionv1.Option{{Key: decision.No, Label: "No"}}},
	})
}

func TestOnlyOneOpenQuestionAcrossTrees(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left, right = approvals(left), approvals(right)
	head := strings.Repeat("a", 40)
	ask := question("owner/project", head)
	var owners [racers]*taskv1.Lease
	for i := range owners {
		id := fmt.Sprintf("job%d", i)
		left.submit(id, tt.Study(id))
		owners[i] = left.claim(id, offer(study))
	}

	results := race(left, right, func(s server, i int) (int, error) {
		_, err := s.trySubmit(ask.Request("approve", owners[i]))
		if connect.CodeOf(err) == connect.CodeFailedPrecondition && strings.Contains(err.Error(), "open question") {
			return -1, nil
		}
		return i, err
	})
	winner := -1
	for _, i := range results {
		if i != -1 {
			if winner != -1 {
				t.Fatalf("both %d and %d opened the same question", winner, i)
			}
			winner = i
		}
	}
	if winner == -1 {
		t.Fatal("no question opened")
	}

	// A lost reply may be retried. Another repository or head need not wait.
	owner := owners[winner]
	open := right.submitChild(owner, "approve", ask)
	if !proto.Equal(open, left.get(owner.Task+"/approve")) || open.State != tt.Ready {
		t.Fatalf("retry returned %v", open)
	}
	right.submitChild(owner, "elsewhere", question("owner/other", head))
	left.submitChild(owner, "newer", question("owner/project", strings.Repeat("b", 40)))

	other := owners[(winner+1)%racers]
	left.expectHistory(other.Task, other.Task+" blocked", other.Task+" ready", other.Task+" running")
	_, err := right.Answer(t.Context(), connect.NewRequest(&taskv1.AnswerRequest{
		Id: open.Id, ContractVersion: decision.Approve.Version, By: "owner",
		Value: tt.Pack(&decisionv1.Approval{Response: &decisionv1.Response{Choice: decision.No}}),
	}))
	if err != nil {
		t.Fatal(err)
	}
	again := left.submitChild(other, "approve", ask)
	if err := right.tryCancel(again.Id); err != nil {
		t.Fatal(err)
	}
	left.submitChild(owner, "finally", ask)
}

func TestOpenQuestionConflictKeepsExpiredSibling(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left, right = approvals(left), approvals(right)
	ask := question("owner/project", strings.Repeat("a", 40))

	left.submit("alpha", tt.Study("first"))
	firstOwner := left.claim("alpha", offer(study))
	left.submitChild(firstOwner, "approve", ask)

	left.submit("beta", tt.Study("second"))
	owner := left.claim("beta", offer(study))
	left.submitChild(owner, "expiring", tt.Study("sibling"))
	short := left.hasty()
	short.Service = scheduler.NewService(short.pool, short.logs.Logger(), scheduler.Options{
		Human: func(name string) bool { return name == decision.Approve.Name },
	})
	short.claim("beta/expiring", offer(study))

	_, err := right.trySubmit(ask.Request("approve", owner))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "open question") {
		t.Fatalf("duplicate question gave %v, want an open-question conflict", err)
	}

	got := right.get("beta/expiring")
	if got.State != tt.Ready || len(got.Attempts) != 1 || got.Attempts[0].State != taskv1.AttemptState_ATTEMPT_STATE_EXPIRED {
		t.Fatalf("expired sibling was not saved: state=%s attempts=%v", got.State, got.Attempts)
	}
	var count int
	if err := right.pool.QueryRow(t.Context(), "SELECT count(*) FROM tasks WHERE id = $1", "beta/approve").Scan(&count); err != nil || count != 0 {
		t.Fatalf("colliding question rows = %d, %v, want none", count, err)
	}
	left.expectHistory("beta", "beta blocked", "beta ready", "beta running",
		"beta/expiring blocked", "beta/expiring ready", "beta/expiring running", "beta/expiring ready")
}

func TestAnExclusiveQuestionNeedsAnOwnerAndCompleteInput(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left = approvals(left)
	left.submit("job", tt.Study("one"))
	owner := left.claim("job", offer(study))
	ask := question("owner/project", strings.Repeat("a", 40))
	for _, test := range []struct {
		s       server
		request *taskv1.SubmitRequest
		want    string
	}{
		{left, ask.Request("root", nil), "human child"},
		{right, ask.Request("machine", owner), "human child"},
		{left, ask.Fill("brief", "later").Request("bound", owner), "no bindings"},
		{left, question("", "").Request("missing", owner), "repository"},
		{left, question("owner/project", "abc").Request("short", owner), "commit ID"},
	} {
		if _, err := test.s.trySubmit(test.request); connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s gave %v, want an invalid request mentioning %q", test.request.Key, err, test.want)
		}
	}
}

func TestOpenQuestionSavepointFailuresSaveNothing(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left = approvals(left)
	left.submit("job", tt.Study("one"))
	owner := left.claim("job", offer(study))
	open := question("owner/project", strings.Repeat("a", 40))
	fresh := question("owner/project", strings.Repeat("b", 40))
	left.submitChild(owner, "first", open)
	before := contents(t, left.pool)

	for _, step := range []struct {
		name, statement, logged string
		ask                     tt.Work
	}{
		{"save", "SAVEPOINT open_question", "save open-question savepoint", fresh},
		{"release after insert", "RELEASE SAVEPOINT open_question", "release open-question savepoint", fresh},
		{"rollback", "ROLLBACK TO SAVEPOINT open_question", "recover open-question conflict", open},
		{"release after conflict", "RELEASE SAVEPOINT open_question", "release open-question savepoint", open},
	} {
		t.Run(step.name, func(t *testing.T) {
			broken := approvals(serve(t, dbtest.Breaking(t, left.pool, step.statement), lease))
			_, err := broken.trySubmit(step.ask.Request("second", owner))
			broken.expectHiddenFailure("submit", err, step.logged)
			left.in(t).expectContents(before)
		})
	}
	left.submitChild(owner, "second", fresh)
}

func TestAnUnrelatedUniqueViolationIsStillAStorageFailure(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left = approvals(left)
	if _, err := left.pool.Exec(t.Context(), "CREATE UNIQUE INDEX unrelated ON tasks (contract)"); err != nil {
		t.Fatal(err)
	}
	left.submit("job", tt.Study("one"))
	owner := left.claim("job", offer(study))
	left.submitChild(owner, "one", question("owner/project", strings.Repeat("a", 40)))
	_, err := left.trySubmit(question("owner/project", strings.Repeat("b", 40)).Request("two", owner))
	left.expectHiddenFailure("submit", err, "unrelated")
}
