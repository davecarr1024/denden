package decision_test

import (
	"errors"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/testkit/passkeytest"
)

func TestAResponseSaysOneThing(t *testing.T) {
	t.Parallel()
	brief, err := anypb.New(&decisionv1.DecideRequest{Brief: &decisionv1.Brief{Options: []*decisionv1.Option{{Key: "yes"}}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		response *decisionv1.Response
		wrong    string
	}{
		{&decisionv1.Response{Choice: "yes", Text: "gladly"}, ""},
		{&decisionv1.Response{Defer: true}, ""},
		{&decisionv1.Response{TellMore: true}, ""},
		{&decisionv1.Response{Text: "maybe"}, ""},
		{&decisionv1.Response{Choice: "maybe"}, "not one of the options"},
		{&decisionv1.Response{Choice: "yes", Defer: true}, "is one of"},
		{&decisionv1.Response{Text: " "}, "says nothing"},
		{&decisionv1.Response{Text: strings.Repeat("x", decision.MaxText+1)}, "longer than"},
	} {
		value, err := anypb.New(test.response)
		if err != nil {
			t.Fatal(err)
		}
		_, err = decision.Decide.CheckOutput(brief, value)
		if (err == nil) != (test.wrong == "") || err != nil && !strings.Contains(err.Error(), test.wrong) {
			t.Errorf("%v gave %v, want %q", test.response, err, test.wrong)
		}
	}
}

func TestAnOpenApprovalIsForOneRepositoryAndHead(t *testing.T) {
	t.Parallel()
	const repository = "a-team/.github"
	head := strings.Repeat("ab", 20)
	for _, test := range []struct {
		repo, commit, want string
	}{
		{repository, head, repository + "/" + head},
		{"other/repo", head, "other/repo/" + head},
		{"A-Team/.github", head, ""},
		{"a/.", head, ""},
		{"a/..", head, ""},
		{"a/b/c", head, ""},
		{"", head, ""},
		{repository, strings.ToUpper(head), ""},
		{repository, head[:12], ""},
		{repository, "", ""},
	} {
		in, err := anypb.New(&decisionv1.ApproveRequest{Repository: test.repo, Head: test.commit})
		if err != nil {
			t.Fatal(err)
		}
		got, err := decision.Approve.OpenKey(in)
		if got != test.want || (err == nil) != (test.want != "") {
			t.Errorf("approval for %q at %q gave %q, %v, want %q", test.repo, test.commit, got, err, test.want)
		}
	}
}

func TestOnlyTheOwnersYesNeedsASignature(t *testing.T) {
	t.Parallel()
	key := passkeytest.New(t)
	question := &decisionv1.ApproveRequest{
		Repository: "owner/project", Head: strings.Repeat("a", 40),
		Brief: &decisionv1.Brief{Title: "Go\u202eon", Summary: "All of it.", Options: []*decisionv1.Option{{Key: "yes"}, {Key: "no"}}},
		Owner: &decisionv1.Owner{Origin: passkeytest.Origin, Keys: [][]byte{key.Public()}},
	}
	const id = "change/next/approve"
	if got := decision.Statement(id, question); !strings.HasPrefix(got, "Yes to: Go\uFFFDon\nAll of it.\nThe whole question: ") {
		t.Errorf("the statement is %q", got)
	}
	question.Brief.Sections = []*decisionv1.Section{{
		Heading: "What the reviewers found",
		Details: []*decisionv1.Detail{{Title: "minor: docs/a.md", Text: "A link is broken."}},
	}}
	another := proto.CloneOf(question)
	another.Subject = &decisionv1.Subject{Digest: []byte("other")}
	otherHead := proto.CloneOf(question)
	otherHead.Head = strings.Repeat("b", 40)
	otherRepo := proto.CloneOf(question)
	otherRepo.Repository = "owner/other"
	otherFindings := proto.CloneOf(question)
	otherFindings.Brief.Sections[0].Details[0].Text = "A date is wrong."
	yes := key.Yes(id, question)
	said := func(r *decisionv1.Response) *decisionv1.Approval { return &decisionv1.Approval{Response: r} }
	for name, test := range map[string]struct {
		approval *decisionv1.Approval
		wrong    string
	}{
		"deferred task":    {key.Yes("change/next/answered/approve", question), "something else was signed"},
		"a signed yes":     {yes, ""},
		"an unsigned yes":  {said(yes.Response), "needs the owner's passkey"},
		"to another":       {key.Yes(id, another), "something else was signed"},
		"another head":     {key.Yes(id, otherHead), "something else was signed"},
		"another project":  {key.Yes(id, otherRepo), "something else was signed"},
		"other findings":   {key.Yes(id, otherFindings), "something else was signed"},
		"by someone else":  {passkeytest.New(t).Yes(id, question), "none of the owner's passkeys"},
		"with a condition": {&decisionv1.Approval{Response: &decisionv1.Response{Choice: "yes", Text: "if"}, Signature: yes.Signature}, "exactly what was asked"},
		"no":               {said(&decisionv1.Response{Choice: "no", Text: "never"}), ""},
		"a signed no":      {&decisionv1.Approval{Response: &decisionv1.Response{Choice: "no"}, Signature: yes.Signature}, "only a yes is signed"},
		"words":            {said(&decisionv1.Response{Text: "Rather blue."}), ""},
		"later":            {said(&decisionv1.Response{Defer: true}), ""},
		"tell more":        {said(&decisionv1.Response{TellMore: true}), "on the page"},
		"nothing":          {said(nil), "says nothing"},
		"an empty answer":  {said(&decisionv1.Response{}), "says nothing"},
	} {
		in, inErr := anypb.New(question)
		out, outErr := anypb.New(test.approval)
		if err := errors.Join(inErr, outErr); err != nil {
			t.Fatal(err)
		}
		if name == "a signed yes" {
			if _, err := decision.Approve.CheckOutput(in, out); err == nil {
				t.Error("accepted a signature without a task")
			}
		}
		_, err := decision.Approve.CheckTaskOutput(id, in, out)
		if (err == nil) != (test.wrong == "") || err != nil && !strings.Contains(err.Error(), test.wrong) {
			t.Errorf("%s gave %v, want %q", name, err, test.wrong)
		}
	}
}

func TestABriefHasWhatADecisionNeeds(t *testing.T) {
	t.Parallel()
	yes := []*decisionv1.Option{{Key: "yes", Label: "Yes"}}
	link := func(url string) []*decisionv1.Link {
		return []*decisionv1.Link{{Target: &decisionv1.Link_Url{Url: url}}, {Target: &decisionv1.Link_Task{Task: "a"}}}
	}
	for _, test := range []struct {
		brief *decisionv1.Brief
		wrong string
	}{
		{&decisionv1.Brief{Title: "t", Summary: "s", Options: yes, Links: link("https://a.example/b")}, ""},
		{&decisionv1.Brief{Title: "t", Options: yes}, "needs a title"},
		{&decisionv1.Brief{Title: "t", Summary: "s", Options: append(yes, yes...)}, "key of its own"},
		{&decisionv1.Brief{Title: "t", Summary: "s", Options: yes, Links: link("javascript:alert(1)")}, "no https address"},
	} {
		err := decision.Complete(test.brief)
		if (err == nil) != (test.wrong == "") || err != nil && !strings.Contains(err.Error(), test.wrong) {
			t.Errorf("%v gave %v, want %q", test.brief, err, test.wrong)
		}
	}
}
