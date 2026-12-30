//go:build integration

package ask_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestStatusWaitsForTheListAndTakesNoArguments(t *testing.T) {
	t.Parallel()
	o := open(t)
	o.tasks.unlisted.Store(true)
	o.hub.Comment(7, "/denden status")
	o.start()
	o.logged("no list")
	if said := o.hub.Said(); len(said) != 0 {
		t.Fatalf("answered without the list: %q", said)
	}
	o.tasks.unlisted.Store(false)
	expect(t, o.said(1), "<!-- denden outcome 1 -->", "Unfinished tasks: 0\nRead at ",
		"Use of the model plans:\nClaude: not known.\nCodex: not known.\n")
	for i, asked := range []string{"/denden status extra", "/denden status\nextra"} {
		o.hub.Comment(7, asked)
		expect(t, o.said(i+2), "<!-- denden outcome ", "starts with one of these lines", "/denden status")
	}
}

func TestStatusListsAFailedRequestFromTheBoxWithoutItsText(t *testing.T) {
	t.Parallel()
	o := open(t)
	ctx := t.Context()
	const name = "wish-abcdefghijklmnopqrstuvwx27"
	root := tt.Study("Private wish").Request(name, nil)
	if _, err := o.real.Tasks.Submit(ctx, connect.NewRequest(root)); err != nil {
		t.Fatal(err)
	}
	claim, err := o.real.Tasks.Claim(ctx, connect.NewRequest(&taskv1.ClaimRequest{
		Worker: "reader", Offers: []*taskv1.Offer{{Contract: root.Contract, ContractVersion: root.ContractVersion, Implementation: "reader", ImplementationVersion: "1"}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.real.Tasks.Finish(ctx, connect.NewRequest(&taskv1.FinishRequest{
		Lease: claim.Msg.Lease,
		Result: &taskv1.FinishRequest_Failure{Failure: &taskv1.Failure{
			Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "Private explanation",
		}},
	})); err != nil {
		t.Fatal(err)
	}

	o.start()
	o.hub.Comment(7, "/denden status")
	got := o.said(1)
	expect(t, got, "Unfinished tasks: 0\n", "Requests ended in the last 24 hours, newest first:\n"+name+", failed ", " ago: not possible\n")
	if strings.Contains(got, "Private") {
		t.Errorf("private details in %q", got)
	}
}

func TestStatusCountsChildrenAndOmitsFinishedWork(t *testing.T) {
	t.Parallel()
	o := open(t)
	ctx := t.Context()
	root := tt.Study("Private wish").Request("private-root", nil)
	if _, err := o.real.Tasks.Submit(ctx, connect.NewRequest(root)); err != nil {
		t.Fatal(err)
	}
	claim, err := o.real.Tasks.Claim(ctx, connect.NewRequest(&taskv1.ClaimRequest{
		Worker: "reader", Offers: []*taskv1.Offer{{Contract: root.Contract, ContractVersion: root.ContractVersion, Implementation: "reader", ImplementationVersion: "1"}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	child := tt.Look("Private wish").Request("child", claim.Msg.Lease)
	if _, err := o.real.Tasks.Submit(ctx, connect.NewRequest(child)); err != nil {
		t.Fatal(err)
	}

	o.start()
	o.hub.Comment(7, "/denden status")
	got := o.said(1)
	expect(t, got, "Unfinished tasks: 2\n", "ready: 1\nrunning: 1", "newest first:\nother, submitted ", " ago: running")
	if strings.Contains(got, "Private wish") || strings.Contains(got, "private-root") {
		t.Errorf("private details in %q", got)
	}
	if _, err := o.real.Tasks.Cancel(ctx, connect.NewRequest(&taskv1.CancelRequest{Id: root.Key, Reason: "done"})); err != nil {
		t.Fatal(err)
	}
	o.hub.Comment(7, "/denden status")
	expect(t, o.said(2), "Unfinished tasks: 0\n")
}
