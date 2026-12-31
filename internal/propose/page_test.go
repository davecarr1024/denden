package propose_test

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/propose"
)

func TestPageAtKeepsOnlyAPageOfDenAndWhatItNames(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		address string
		want    *proposalv1.Page
	}{
		{"/", &proposalv1.Page{Address: "/", Title: "World"}},
		{"/world?id=job", &proposalv1.Page{Address: "/world", Title: "World"}},
		{"/for-you?sent=wish-a", &proposalv1.Page{Address: "/for-you", Title: "For you"}},
		{"/for-you?id=plan%2Fask&secret=x", &proposalv1.Page{Address: "/for-you?id=plan%2Fask", Title: "Decision", Subject: "plan/ask"}},
		{"/decision?id=job", &proposalv1.Page{Address: "/decision?id=job", Title: "Decision", Subject: "job"}},
		{"/task?id=job&token=x#part", &proposalv1.Page{Address: "/task?id=job", Title: "Task", Subject: "job"}},
		{"/item?name=notes%2Fbell&version=2", &proposalv1.Page{Address: "/item?name=notes%2Fbell", Title: "Item", Subject: "notes/bell"}},
		{"/task?id=Do+this+now", &proposalv1.Page{Address: "/task", Title: "Task"}},
		{"/task?id=" + strings.Repeat("a", 501), &proposalv1.Page{Address: "/task", Title: "Task"}},
		{"/view?id=7", &proposalv1.Page{Address: "/view", Title: "View"}},
		{"/acts", &proposalv1.Page{Address: "/acts", Title: "Who did what"}},
		{"", nil},
		{"task?id=job", nil},
		{"/nowhere?id=job", nil},
		{"//elsewhere.example/task?id=job", nil},
		{"https://elsewhere.example/task", nil},
		{"mailto:/task", nil},
		{"/task%zz", nil},
		{"/task?id=" + strings.Repeat("a", 2000), nil},
	} {
		if got := propose.PageAt(test.address); !proto.Equal(got, test.want) {
			t.Errorf("PageAt(%.60q) = %v, want %v", test.address, got, test.want)
		}
	}
}

func TestAPageTakesTheShortNameOfItsTask(t *testing.T) {
	t.Parallel()
	brief := &decisionv1.Brief{Title: "Ring by night?"}
	for name, test := range map[string]struct {
		input proto.Message
		want  string
	}{
		"a decision":           {&decisionv1.DecideRequest{Brief: brief}, "Ring by night?"},
		"the owner's decision": {&decisionv1.ApproveRequest{Brief: brief}, "Ring by night?"},
		"a request":            {&proposalv1.ProposeRequest{Wish: "A quieter ring.\nBy night."}, "A quieter ring."},
		"a long request":       {&proposalv1.ProposeRequest{Wish: strings.Repeat("é", 81)}, strings.Repeat("é", 80) + "…"},
		"a change":             {&changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{Text: "Ring."}}, "Ring."},
		"anything else":        {&changev1.Repository{}, "Develop"},
	} {
		input, err := anypb.New(test.input)
		if err != nil {
			t.Fatal(err)
		}
		page := propose.PageAt("/task?id=job")
		propose.NamePage(page, &taskv1.Task{Id: "job", Contract: "a.Service.Develop", Input: input})
		if page.Name != test.want {
			t.Errorf("%s is named %q, want %q", name, page.Name, test.want)
		}
	}
	// Another task names nothing, and neither does a page that is none.
	page := propose.PageAt("/task?id=job")
	propose.NamePage(page, &taskv1.Task{Id: "other", Contract: "a.Service.Develop"})
	propose.NamePage(nil, &taskv1.Task{Id: "job"})
	if page.Name != "" {
		t.Errorf("another task named the page %q", page.Name)
	}
}
