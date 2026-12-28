package publish_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

const ordinary = `{"landing": {"by": "denden", "ordinary": ["docs/", "internal/"]}}`

// opened starts with a project that has a setting, and brings a change to an open
// pull request that nothing keeps from being landed but, perhaps, the setting.
func opened(t *testing.T, setting, command string, mayChange ...string) (office, *changev1.LandChangeRequest) {
	t.Helper()
	files := map[string]string{"docs/a.md": "a\n", "docs/roadmap.md": "r\n", "internal/publish/a.go": "package publish\n"}
	if setting != "" {
		files[".denden/project.json"] = setting
	}
	o := publishingTo(t, files)
	patch := o.patch(command)
	patch.Request.MayChange = mayChange
	head, err := o.publish("publish", patch)
	if err != nil {
		t.Fatal(err)
	}
	o.hub.Finish(head.Branch, "success")
	checked := &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED}
	pull, err := worktest.Await(o.Office, worktest.Ask(o.Office, "open", publish.OpenChange, &changev1.OpenChangeRequest{Patch: patch, Checked: checked}))
	if err != nil {
		t.Fatal(err)
	}
	o.hub.LetIn()
	in := &changev1.LandChangeRequest{Patch: patch, Checked: checked, PullRequest: pull}
	o.Worker("first", review.Implementations(reviewer("codex/a"), "plan", review.Repositories{Local: o.hub.Repositories})...).Start()
	o.Worker("second", review.Second(reviewer("claude-code/b"), "plan")).Start()
	in.Review, in.SecondOpinion = o.review("reviews", &reviewv1.Change{
		Repository: githubtest.Name, Base: o.hub.Base, Head: head.Repository.Commit,
	})
	return o, in
}

// reviewer finds nothing that is blocking, unless the change says "bad".
type reviewer string

func (r reviewer) Name() string         { return string(r) }
func (reviewer) MaxMicrodollars() int64 { return 1 }

func (r reviewer) Ask(_ context.Context, question, _ string) (model.Answer, error) {
	rank := "should_fix"
	if strings.Contains(question, "+bad "+string(r)) {
		rank = "blocking"
	}
	return model.Answer{Output: []byte(`{"findings": [{"rank": "` + rank + `", "file": "docs/a.md", "problem": "p"}]}`), Usage: &taskv1.Usage{}}, nil
}

// review has a change reviewed twice, by the children of one task as in the loop,
// and returns the two tasks.
func (o office) review(key string, change *reviewv1.Change) (first, second string) {
	o.t.Helper()
	reviews := work.Implement(worktest.Study, "loop", "1", func(ctx context.Context, t *work.Task, _ *testingv1.StudyRequest) (work.Result[*testingv1.Note], error) {
		p := work.NewPlan(ctx, t)
		one := work.Step(p, "review", review.ReviewChange, &reviewv1.ReviewChangeRequest{Change: change})
		material := work.Step(p, "prepare", review.Prepare, &reviewv1.PrepareReviewRequest{Change: change})
		two := work.Step(p, "second", review.SecondOpinion, &reviewv1.SecondOpinionRequest{}, work.Bind("material", material))
		_, oneErr := work.Outcome(p, one)
		_, twoErr := work.Outcome(p, two)
		if err := errors.Join(oneErr, twoErr); err != nil {
			return work.Result[*testingv1.Note]{}, err
		}
		return work.Return(worktest.Note("done"))
	})
	loop := o.Worker(key, reviews).Start()
	h, err := work.Submit(o.t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 1000}, key, worktest.Study, &testingv1.StudyRequest{})
	if err != nil {
		o.t.Fatal(err)
	}
	o.ExpectNote(h, "done")
	loop.Stop()
	loop.Wait()
	return key + "/review", key + "/second"
}

func (o office) land(key string, in *changev1.LandChangeRequest) (*changev1.Landing, error) {
	o.t.Helper()
	return worktest.Await(o.Office, worktest.Ask(o.Office, key, publish.LandChange, in))
}

func TestAnOrdinaryChangeLandsAsTheCommitThatWasChecked(t *testing.T) {
	t.Parallel()
	o, in := opened(t, ordinary, "echo b >> docs/a.md")
	commit := in.Checked.Head.Repository.Commit
	// The answer that main moved is lost, so another attempt has to see it.
	o.hub.LoseAnswers(1)
	got, err := o.land("land", in)
	if err != nil || got.Commit != commit || o.hub.Branches()["main"] != commit {
		t.Fatalf("got %v, %v, and main at %s", got, err, o.hub.Branches()["main"])
	}
	// Later changes on main do not make it look as if it had not landed.
	o.hub.Commit("docs/a.md", "c\n")
	if got, err := o.land("again", in); err != nil || got.Commit != commit {
		t.Errorf("asking again gave %v, %v", got, err)
	}
}

func TestWhatKeepsAChangeFromLanding(t *testing.T) {
	t.Parallel()
	const edit = "echo b >> docs/a.md"
	leave := func(office, *changev1.LandChangeRequest) {}
	pull := func(change func(*github.Pull)) func(office, *changev1.LandChangeRequest) {
		return func(o office, _ *changev1.LandChangeRequest) { o.hub.ChangePull(1, change) }
	}
	for name, test := range map[string]struct {
		setting, command string
		mayChange        []string
		change           func(office, *changev1.LandChangeRequest)
		want             string
	}{
		"no setting":                {"", edit, nil, leave, "the project has no .denden/project.json"},
		"a person lands":            {`{"landing": {"by": "person", "ordinary": ["docs/a.md"]}}`, edit, nil, leave, "the project has a person land every change"},
		"nobody is named":           {`{}`, edit, nil, leave, `.denden/project.json cannot be read: "" cannot land a change`},
		"an unknown word":           {`{"land": {}}`, edit, nil, leave, `.denden/project.json cannot be read: json: unknown field "land"`},
		"two settings":              {ordinary + `{}`, edit, nil, leave, ".denden/project.json cannot be read: something follows the setting"},
		"an unlisted file":          {ordinary, edit + "; mkdir cmd; echo x > cmd/x", nil, leave, "a change to cmd/x is not ordinary"},
		"part of a name":            {strings.Replace(ordinary, "docs/", "docs/a", 1), edit, nil, leave, "a change to docs/a.md is not ordinary"},
		"a guarded file":            {ordinary, edit + "; echo // >> internal/publish/a.go", []string{"internal/publish/a.go"}, leave, "a change to internal/publish/a.go is not ordinary"},
		"main moved":                {ordinary, edit, nil, func(o office, _ *changev1.LandChangeRequest) { o.hub.Commit("docs/a.md", "c\n") }, "main is no longer at the base of the change"},
		"a closed one":              {ordinary, edit, nil, pull(func(p *github.Pull) { p.State = "closed" }), "the pull request is not open and ready at this commit"},
		"a draft":                   {ordinary, edit, nil, pull(func(p *github.Pull) { p.Draft = true }), "the pull request is not open and ready at this commit"},
		"another commit":            {ordinary, edit, nil, pull(func(p *github.Pull) { p.Head.SHA = "other" }), "the pull request is not open and ready at this commit"},
		"the first review blocks":   {ordinary, "echo bad codex/a >> docs/a.md", nil, leave, "a reviewer found something that is blocking"},
		"the second opinion blocks": {ordinary, "echo bad claude-code/b >> docs/a.md", nil, leave, "a reviewer found something that is blocking"},
		"what tells reviewers":      {ordinary, edit + "; echo b >> docs/design.md", nil, leave, "a change to docs/design.md is not ordinary"},
		"a second run that failed": {ordinary, edit, nil, func(o office, in *changev1.LandChangeRequest) {
			if err := o.hub.Client().CreateBranch(t.Context(), "presubmit/other", in.Checked.Head.Repository.Commit); err != nil {
				t.Error(err)
			}
			o.hub.Finish("presubmit/other", "failure")
		}, "a run on GitHub for this commit did not succeed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o, in := opened(t, test.setting, test.command, test.mayChange...)
			test.change(o, in)
			main := o.hub.Branches()["main"]
			got, err := o.land("land", in)
			if err != nil || got.Commit != "" || strings.Join(got.Reasons, "; ") != test.want || o.hub.Branches()["main"] != main {
				t.Errorf("got %v, %v, want main left alone because %q", got, err, test.want)
			}
		})
	}
}

func TestOnlyReviewsOnRecordCount(t *testing.T) {
	t.Parallel()
	o, in := opened(t, ordinary, "echo b >> docs/a.md")
	first, second := in.Review, in.SecondOpinion
	otherFirst, otherSecond := o.review("others", &reviewv1.Change{Repository: githubtest.Name, Base: o.hub.Base, Head: o.hub.Base})
	// Anyone may ask for a second opinion, on whatever they say the change is.
	madeUp, err := work.Submit(t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 1000}, "made-up", review.SecondOpinion,
		&reviewv1.SecondOpinionRequest{Material: &reviewv1.Material{Files: []*reviewv1.File{{Path: "docs/a.md"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worktest.Await(o.Office, madeUp); err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct{ first, second string }{
		"none":                    {"", ""},
		"no-such-task":            {"none", second},
		"another-kind-of-task":    {"publish", second},
		"no-second-opinion":       {first, ""},
		"one-provider-twice":      {first, first},
		"a-review-of-another":     {otherFirst, second},
		"an-opinion-on-another":   {first, otherSecond},
		"an-opinion-on-a-fiction": {first, madeUp.ID},
	} {
		in.Review, in.SecondOpinion = test.first, test.second
		got, err := o.land(name, in)
		if err != nil || len(got.Reasons) != 1 || got.Reasons[0] != "no reviews of this commit by two providers are recorded" || o.hub.Branches()["main"] != o.hub.Base {
			t.Errorf("%s: got %v, %v", name, got, err)
		}
	}
	in.Review, in.SecondOpinion = first, second
	if got, err := o.land("both", in); err != nil || got.Commit == "" {
		t.Errorf("with both reviews it gave %v, %v", got, err)
	}
}

func TestALandingMustFitItsRequest(t *testing.T) {
	t.Parallel()
	in := &changev1.LandChangeRequest{Checked: &changev1.Checked{Head: &changev1.Head{Repository: &changev1.Repository{Commit: "a"}}}}
	for name, test := range map[string]struct {
		out  *changev1.Landing
		want string
	}{
		"landed":         {&changev1.Landing{Commit: "a"}, ""},
		"left":           {&changev1.Landing{Reasons: []string{"r"}}, ""},
		"neither":        {&changev1.Landing{}, "reasons why not"},
		"both":           {&changev1.Landing{Commit: "a", Reasons: []string{"r"}}, "reasons why not"},
		"another commit": {&changev1.Landing{Commit: "b"}, "another commit"},
	} {
		input, inErr := anypb.New(in)
		output, outErr := anypb.New(test.out)
		if err := errors.Join(inErr, outErr); err != nil {
			t.Fatal(err)
		}
		_, err := publish.LandChange.CheckOutput(input, output)
		if (err == nil) != (test.want == "") || err != nil && !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: got %v, want %q", name, err, test.want)
		}
	}
}

func TestGitHubHasTheLastWordOnLanding(t *testing.T) {
	t.Parallel()
	o, in := opened(t, ordinary, "echo b >> docs/a.md")
	other := publishingWith(t, o, before(func(r *http.Request) {
		if r.Method == http.MethodPatch {
			o.hub.Commit("docs/a.md", "c\n") // main moves at the last moment.
		}
	}))
	got, err := other.land("land", in)
	if err != nil || len(got.Reasons) != 1 || !strings.Contains(got.Reasons[0], "rule violations") {
		t.Errorf("got %v, %v, want what GitHub said", got, err)
	}
}

// forgetful cannot say anything about a task.
type forgetful struct {
	taskv1connect.TaskServiceClient
}

func (forgetful) Get(context.Context, *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("no answer"))
}

func TestLandingFailsIfItCannotReadTheReviewsOrTheSetting(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		setting string
		tasks   func(taskv1connect.TaskServiceClient) taskv1connect.TaskServiceClient
	}{
		"the reviews": {ordinary, func(c taskv1connect.TaskServiceClient) taskv1connect.TaskServiceClient { return forgetful{c} }},
		"the setting": {ordinary + strings.Repeat(" ", 64<<10), func(c taskv1connect.TaskServiceClient) taskv1connect.TaskServiceClient { return c }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o, in := opened(t, test.setting, "echo b >> docs/a.md")
			o.first.Stop()
			o.first.Wait()
			o.Worker("other", publish.Publisher{Hub: o.hub.Client(), Tasks: test.tasks(o.Tasks), Now: time.Now, LocalRepositories: o.hub.Repositories}.Implementations()...).Start()
			if got, err := o.land("land", in); err == nil {
				t.Errorf("got %v", got)
			}
		})
	}
}

func TestLandingFailsIfItCannotLook(t *testing.T) {
	t.Parallel()
	for name, broken := range map[string]failing{
		"main":             {method: "GET", path: "/git/ref/heads/main"},
		"how main moved":   {method: "GET", path: "/compare/"},
		"the pull request": {method: "GET", path: "/pulls/"},
		"the runs":         {method: "GET", path: "/actions/runs"},
		"moving main":      {method: "PATCH", path: "/git/refs/"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			broken.under = http.DefaultTransport
			o, in := opened(t, ordinary, "echo b >> docs/a.md")
			if name == "how main moved" {
				o.hub.Commit("docs/a.md", "c\n")
			}
			if got, err := publishingWith(t, o, broken).land("land", in); err == nil {
				t.Errorf("got %v", got)
			}
		})
	}
}

// publishingWith starts a second publisher for the same repository, whose requests
// go through the given transport.
func publishingWith(t *testing.T, o office, transport http.RoundTripper) office {
	t.Helper()
	client := o.hub.Client()
	client.HTTP = &http.Client{Transport: transport}
	o.first.Stop()
	o.first.Wait()
	o.Worker("other", publish.Publisher{Hub: client, Tasks: o.Tasks, Now: time.Now, LocalRepositories: o.hub.Repositories}.Implementations()...).Start()
	return o
}
