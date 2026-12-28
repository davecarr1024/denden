package decision_test

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/types/known/anypb"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	"github.com/davecarr1024/denden/internal/decision"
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
		{&decisionv1.Response{MoreContext: true}, ""},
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
