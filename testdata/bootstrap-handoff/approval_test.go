package publish_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/approval"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/passkeytest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
	"github.com/davecarr1024/denden/internal/work"
	"google.golang.org/protobuf/proto"
)

func TestOneOpenApprovalPerHead(t *testing.T) {
	mine := passkeytest.New(t)
	o, in := opened(t, ownedBy(mine), decided)
	head := in.PullRequest.Head.Repository.Commit
	ctx := t.Context()
	pool := dbtest.New(t)
	opts := scheduler.Options{Lease: time.Minute, Human: func(name string) bool { return name == decision.Approve.Name }}
	servers := []*scheduler.Service{scheduler.NewService(pool, slog.Default(), opts), scheduler.NewService(dbtest.Another(t, pool), slog.Default(), opts)}
	var requests []*taskv1.SubmitRequest
	keys := []string{"alpha", "beta"}
	var questions []*decisionv1.ApproveRequest
	for _, key := range keys {
		var q *decisionv1.ApproveRequest
		o.round(key, head, func(p *work.Plan) {
			a, err := work.Outcome(p, work.Step(p, "ask-owner", publish.AskOwner, &changev1.AskOwnerRequest{Patch: in.Patch, Head: head, Review: key + "/next/review", SecondOpinion: key + "/next/second"}))
			if err != nil {
				t.Error(err)
				return
			}
			q = a.Question
		})
		if q.GetSubject().GetRequest() != key {
			t.Fatalf("missing question for %s", key)
		}
		links := q.Brief.Links
		if len(links) == 0 || !strings.HasSuffix(links[len(links)-1].GetUrl(), "..."+head) {
			t.Fatal("different head")
		}
		questions = append(questions, q)
	}
	for i, key := range keys {
		requests = append(requests, approvalChild(t, o, servers[i], key, questions[i]))
	}
	start := make(chan struct{})
	type result struct {
		i   int
		err error
	}
	done := make(chan result, 2)
	for i, s := range servers {
		go func() {
			<-start
			_, err := s.Submit(ctx, connect.NewRequest(proto.CloneOf(requests[i])))
			done <- result{i, err}
		}()
	}
	close(start)
	results := []result{<-done, <-done}
	var open []string
	winner := -1
	for _, r := range results {
		id := keys[r.i] + "/approve"
		s := servers[1-r.i]
		got, err := s.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: id}))
		if r.err != nil {
			if connect.CodeOf(r.err) != connect.CodeFailedPrecondition || !strings.Contains(r.err.Error(), "open question") || connect.CodeOf(err) != connect.CodeNotFound {
				t.Fatalf("unexpected refusal %v, read %v", r.err, err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		task := got.Msg.Task
		if !task.Human || task.State != taskv1.State_STATE_READY || !proto.Equal(task.CompleteInput, requests[r.i].Input) {
			t.Fatalf("unexpected task %s", id)
		}
		replay, err := s.Submit(ctx, connect.NewRequest(requests[r.i]))
		if err != nil || replay.Msg.Task.GetId() != id {
			t.Fatalf("replay %s: %v", id, err)
		}
		open = append(open, id)
		winner = r.i
	}
	ui := pages.Handler(pages.API{Tasks: servers[0]}, "denden", "trial", slog.Default())
	checkPage := func(ids ...string) {
		t.Helper()
		response := httptest.NewRecorder()
		ui.ServeHTTP(response, httptest.NewRequest("GET", "/for-you", nil))
		html := response.Body.String()
		if response.Code != 200 || !strings.Contains(html, fmt.Sprintf("(%d) For you", len(ids))) {
			t.Fatalf("unexpected queue with %d expected questions, HTTP %d", len(ids), response.Code)
		}
		for _, id := range ids {
			if !strings.Contains(html, "/decision?id="+url.QueryEscape(id)) {
				t.Fatalf("missing link for %s", id)
			}
		}
		t.Logf("For you links to %v", ids)
	}
	checkPage(open...)
	if len(open) == 2 {
		yes := mine.Yes(keys[0]+"/approve", questions[0])
		answer := func(i int) error {
			_, err := servers[i].Answer(ctx, connect.NewRequest(&taskv1.AnswerRequest{Id: keys[i] + "/approve", By: "test", ContractVersion: decision.Approve.Version, Value: tt.Pack(yes)}))
			return err
		}
		if err := answer(1); err == nil || !strings.Contains(err.Error(), "something else was signed") {
			t.Fatalf("wrong-request response: %v", err)
		}
		checkPage(open...)
		if err := answer(0); err != nil {
			t.Fatal(err)
		}
		checkPage("beta/approve")
		t.Log("simulated signature rejected for beta, accepted for alpha")
	}
	if len(open) != 1 {
		t.Fatalf("head %s has %d ready owner questions %v, want 1", head, len(open), open)
	}
	// A fresh server must still exclude a second question when the findings
	// differ and an invalid signature has failed to answer the first.
	other := 1 - winner
	fresh := scheduler.NewService(dbtest.Another(t, pool), slog.Default(), opts)
	answer := func(a *decisionv1.Approval) error {
		_, err := fresh.Answer(ctx, connect.NewRequest(&taskv1.AnswerRequest{Id: open[0], By: "test", ContractVersion: decision.Approve.Version, Value: tt.Pack(a)}))
		return err
	}
	if err := answer(mine.Yes(keys[other]+"/approve", questions[other])); err == nil || !strings.Contains(err.Error(), "something else was signed") {
		t.Fatalf("wrong signature: %v", err)
	}
	changed := proto.CloneOf(questions[other])
	for _, section := range changed.Brief.Sections {
		if section.Heading == "What the reviewers found" && len(section.Details) > 0 {
			section.Details[0].Text = "A different finding."
			break
		}
	}
	if proto.Equal(changed, questions[other]) {
		t.Fatal("no finding changed")
	}
	retry := proto.CloneOf(requests[other])
	retry.Input = tt.Pack(changed)
	if _, err := fresh.Submit(ctx, connect.NewRequest(retry)); connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "open question") {
		t.Fatalf("second finding: %v", err)
	}
	checkPage(open...)
	if err := answer(&decisionv1.Approval{Response: &decisionv1.Response{Defer: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := fresh.Submit(ctx, connect.NewRequest(retry)); err != nil {
		t.Fatal(err)
	}
	checkPage(keys[other] + "/approve")
	t.Log("the new service refused another finding until the first question was deferred")

}

func approvalChild(t *testing.T, o office, s *scheduler.Service, key string, q *decisionv1.ApproveRequest) *taskv1.SubmitRequest {
	t.Helper()
	ctx := t.Context()
	_, err := work.Submit(ctx, work.Client{Tasks: s}, key, develop.DevelopChange, &changev1.DevelopChangeRequest{Request: o.request})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := s.Claim(ctx, connect.NewRequest(&taskv1.ClaimRequest{Worker: key, Offers: []*taskv1.Offer{{Contract: develop.DevelopChange.Name, ContractVersion: develop.DevelopChange.Version, Implementation: "probe", ImplementationVersion: "1"}}}))
	if err != nil || claim.Msg.Task.GetId() != key {
		t.Fatalf("claim %s: %v", key, err)
	}
	return &taskv1.SubmitRequest{Owner: claim.Msg.Lease, Key: "approve", Contract: decision.Approve.Name, ContractVersion: decision.Approve.Version, Input: tt.Pack(q)}
}

// TestRestoredOwnerAnswer trusts the original test project and patch independently
// of the database. Verification itself runs after both scheduler pools close.
func TestRestoredOwnerAnswer(t *testing.T) {
	ctx := t.Context()
	mine := passkeytest.New(t)
	settings := ownedBy(mine)
	standards, ok := approval.Parse(settings)
	if !ok || len(standards.Owner.Keys) == 0 {
		t.Fatal("invalid test project")
	}
	trusted := &decisionv1.Owner{Origin: standards.Owner.Origin, Keys: standards.Owner.Keys}
	o, in := opened(t, settings, decided)
	var q *decisionv1.ApproveRequest
	o.askingOwner(in, func(_ *work.Plan, question *decisionv1.ApproveRequest) { q = question })
	if q == nil {
		t.Fatal("publisher did not ask")
	}
	const id = "round/approve"
	expected := publish.Subject("round", in.Patch)
	opts := scheduler.Options{Lease: time.Minute, Human: func(name string) bool { return name == decision.Approve.Name }}
	src := dbtest.New(t)
	server := scheduler.NewService(src, slog.Default(), opts)
	if _, err := server.Submit(ctx, connect.NewRequest(approvalChild(t, o, server, "round", q))); err != nil {
		t.Fatal(err)
	}
	signed, err := server.Answer(ctx, connect.NewRequest(&taskv1.AnswerRequest{Id: id, By: "test", ContractVersion: decision.Approve.Version, Value: tt.Pack(mine.Yes(id, q))}))
	if err != nil {
		t.Fatal(err)
	}
	name := src.Config().ConnConfig.Database
	src.Close()
	db := os.Getenv("DENDEN_DB_CONTAINER")
	dump := exec.CommandContext(ctx, "docker", "exec", db, "pg_dump", "-U", "postgres", "-Fc", name)
	dump.Stderr = os.Stderr
	data, err := dump.Output()
	if err != nil {
		t.Fatal(err)
	}
	dst := dbtest.Empty(t)
	restore := exec.CommandContext(ctx, "docker", "exec", "-i", db, "pg_restore", "-U", "postgres", "-d", dst.Config().ConnConfig.Database, "--no-owner", "--exit-on-error", "--single-transaction")
	restore.Stdin = bytes.NewReader(data)
	restore.Stderr = os.Stderr
	if err := restore.Run(); err != nil {
		t.Fatal(err)
	}
	restored := scheduler.NewService(dst, slog.Default(), opts)
	got, err := restored.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: id}))
	dst.Close()
	if err != nil {
		t.Fatal(err)
	}
	record := got.Msg.Task
	if !proto.Equal(record, signed.Msg.Task) {
		t.Fatal("approval changed during recovery")
	}
	verify := func(task *taskv1.Task) error {
		if task.Id != id || !task.Human || task.Contract != decision.Approve.Name || task.ContractVersion != decision.Approve.Version || task.State != taskv1.State_STATE_SUCCEEDED {
			return fmt.Errorf("unexpected task")
		}
		question := &decisionv1.ApproveRequest{}
		answer := &decisionv1.Approval{}
		if err := task.CompleteInput.UnmarshalTo(question); err != nil {
			return err
		}
		if err := task.Outcome.GetValue().UnmarshalTo(answer); err != nil {
			return err
		}
		if answer.GetResponse().GetChoice() != decision.Yes {
			return fmt.Errorf("not a yes")
		}
		if !proto.Equal(question.Owner, trusted) {
			return fmt.Errorf("different owner")
		}
		if !proto.Equal(question.Subject, expected) {
			return fmt.Errorf("different subject")
		}
		_, err := decision.Approve.CheckTaskOutput(id, task.CompleteInput, task.Outcome.GetValue())
		return err
	}
	if err := verify(record); err != nil {
		t.Fatal(err)
	}
	t.Log("restored signed yes verified against the original project and patch after closing both pools")
	reject := func(task *taskv1.Task, reason string) {
		t.Helper()
		if err := verify(task); err == nil || !strings.Contains(err.Error(), reason) {
			t.Fatalf("want rejection %q, got %v", reason, err)
		}
		t.Log("rejected:", reason)
	}
	changed := proto.CloneOf(record)
	altered := proto.CloneOf(q)
	altered.Brief.Summary += " changed"
	changed.CompleteInput = tt.Pack(altered)
	reject(changed, "something else was signed")
	other := passkeytest.New(t)
	altered = proto.CloneOf(q)
	altered.Owner.Keys = [][]byte{other.Public()}
	changed.CompleteInput = tt.Pack(altered)
	if err := changed.Outcome.GetValue().MarshalFrom(other.Yes(id, altered)); err != nil {
		t.Fatal(err)
	}
	if _, err := decision.Approve.CheckTaskOutput(id, changed.CompleteInput, changed.Outcome.GetValue()); err != nil {
		t.Fatal(err)
	}
	reject(changed, "different owner")
	changed = proto.CloneOf(record)
	if err := changed.Outcome.GetValue().MarshalFrom(&decisionv1.Approval{Response: &decisionv1.Response{Defer: true}}); err != nil {
		t.Fatal(err)
	}
	reject(changed, "not a yes")
}
