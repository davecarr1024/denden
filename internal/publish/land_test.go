package publish_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

const ordinary = `{"landing": {"by": "denden"}, "approval": [{"effect": "none", "step": "rule", "files": ["docs/", "internal/"]}]}`

// opened starts with a project that has a setting, and brings a change to an open
// pull request.
func opened(t *testing.T, setting, command string, mayChange ...string) (office, *changev1.LandChangeRequest) {
	t.Helper()
	files := map[string]string{
		"internal/a/a_test.go": "package a\n\nfunc TestA(t *T) {}\n\nfunc TestB(t *T) {}\n",
		"docs/a.md":            "a\n", "docs/roadmap.md": "r\n", "docs/decisions.md": "d\n", "internal/publish/a.go": "package publish\n"}
	if setting != "" {
		files[".denden/project.json"] = setting
	}
	o := publishingTo(t, files)
	patch := o.patch(command)
	patch.Request.MayChange = mayChange
	o.request, o.wrote = patch.Request, patch
	head, err := o.publish("publish", patch)
	if err != nil {
		t.Fatal(err)
	}
	o.hub.Finish(head.Branch, "success")
	pull, err := worktest.Await(o.Office, worktest.Ask(o.Office, "open", publish.OpenChange, &changev1.OpenChangeRequest{
		Patch: patch, Checked: &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED},
	}))
	if err != nil {
		t.Fatal(err)
	}
	o.hub.LetIn()
	o.Worker("first", review.Implementations(reviewer("codex/a"), "plan", review.Repositories{Local: o.hub.Repositories})...).Start()
	o.Worker("second", review.Second(reviewer("claude-code/b"), "plan")).Start()
	o.Worker("explainer", work.Implement(judge.ExplainChange, "claude-code/c", "1", explains)).Start()
	return o, &changev1.LandChangeRequest{Patch: patch, PullRequest: pull}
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

// round stands in for the step that has a head reviewed twice, and then goes on. A
// landing that it asks for is a child of the same task as the reviews.
func (o office) round(key, head string, then func(*work.Plan)) {
	o.t.Helper()
	o.begin(key, head, &changev1.DevelopChangeRequest{Request: o.request}, then)
}

func (o office) begin(key, head string, request *changev1.DevelopChangeRequest, then func(*work.Plan)) {
	o.t.Helper()
	change := &reviewv1.Change{Repository: githubtest.Name, Base: o.hub.Base, Head: head}
	step := work.Implement(develop.NextStep, "round", "1", func(ctx context.Context, t *work.Task, _ *changev1.NextStepRequest) (result work.Result[*changev1.Developed], err error) {
		p := work.NewPlan(ctx, t)
		material := work.Step(p, "prepare", review.Prepare, &reviewv1.PrepareReviewRequest{Change: change})
		first := work.Step(p, "review", review.ReviewChange, &reviewv1.ReviewChangeRequest{Change: change})
		second := work.Step(p, "second", review.SecondOpinion, &reviewv1.SecondOpinionRequest{}, work.Bind("material", material))
		_, firstErr := work.Outcome(p, first)
		_, secondErr := work.Outcome(p, second)
		if err := errors.Join(firstErr, secondErr); err != nil {
			return result, err
		}
		then(p)
		// What it returns does not matter here.
		return result, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "done"}
	})
	begin := work.Implement(develop.DevelopChange, "round", "1", func(ctx context.Context, t *work.Task, _ *changev1.DevelopChangeRequest) (work.Result[*changev1.Developed], error) {
		p := work.NewPlan(ctx, t)
		if _, err := work.Outcome(p, work.Step(p, "write", develop.WriteChange, &changev1.WriteChangeRequest{Request: o.wrote.Request})); err != nil {
			return work.Result[*changev1.Developed]{}, err
		}
		return work.HandOff(work.Step(p, "next", develop.NextStep, &changev1.NextStepRequest{}), p.Err)
	})
	write := work.Implement(develop.WriteChange, "round", "1", func(context.Context, *work.Task, *changev1.WriteChangeRequest) (work.Result[*changev1.Patch], error) {
		return work.Return(o.wrote)
	})
	worker := o.Worker(key, begin, write, step).Start()
	h, err := work.Submit(o.t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 1000}, key, develop.DevelopChange, request)
	if err != nil {
		o.t.Fatal(err)
	}
	// Two reviews and several landings, one after the other, take a busy machine longer than
	// the one step that worktest.Await waits for.
	if _, err := worktest.AwaitWithin(o.Office, 6*worktest.Limit, h); err == nil || !strings.HasSuffix(err.Error(), "done") {
		o.t.Fatal(err)
	}
	worker.Stop()
	worker.Wait()
}

func landing(p *work.Plan, key string, in *changev1.LandChangeRequest) (*changev1.Landing, error) {
	return work.Outcome(p, work.Step(p, key, publish.LandChange, in))
}

// land has the change reviewed, and then asks for its landing after what may happen
// in between.
func (o office) land(in *changev1.LandChangeRequest, between func()) (got *changev1.Landing, err error) {
	o.t.Helper()
	in.Review, in.SecondOpinion = "round/next/review", "round/next/second"
	o.round("round", in.PullRequest.Head.Repository.Commit, func(p *work.Plan) {
		between()
		got, err = landing(p, "land", in)
	})
	return got, err
}

func TestAnOrdinaryChangeLandsAsTheCommitThatWasChecked(t *testing.T) {
	t.Parallel()
	for name, lost := range map[string]int{"at once": 0, "though the answer is lost": 1} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o, in := opened(t, ordinary, "echo b >> docs/a.md")
			commit := in.PullRequest.Head.Repository.Commit
			got, err := o.land(in, func() { o.hub.LoseAnswers(lost) })
			if err != nil || got.Commit != commit || o.hub.Branches()["main"] != commit {
				t.Errorf("got %v, %v, and main at %s", got, err, o.hub.Branches()["main"])
			}
		})
	}
}

func TestAStopHoldsALandingUntilDendenIsStarted(t *testing.T) {
	t.Parallel()
	o, in := opened(t, ordinary, "echo b >> docs/a.md")
	commit := in.PullRequest.Head.Repository.Commit
	var asked atomic.Int64
	got, err := o.land(in, func() {
		answer := func() (bool, error) {
			if o.hub.Branches()["main"] != o.hub.Base {
				t.Error("main moved before the answer that let it")
			}
			// More failures than a task has tries, none of which is one.
			switch n := asked.Add(1); {
			case n <= 5:
				return false, errors.New("no answer")
			case n == 6:
				return true, nil
			}
			return false, nil
		}
		o.stopped.Store(&answer)
	})
	if err != nil || got.Commit != commit || o.hub.Branches()["main"] != commit || asked.Load() != 7 {
		t.Errorf("got %v, %v after %d questions, and main at %s", got, err, asked.Load(), o.hub.Branches()["main"])
	}
}

func TestAHeldRequestsLandingDoesNotMoveMain(t *testing.T) {
	t.Parallel()
	o, in := opened(t, ordinary, "echo b >> docs/a.md")
	commit := in.PullRequest.Head.Repository.Commit
	var asked atomic.Int64
	o.first.Stop()
	o.first.Wait()
	o.Worker("holding", publish.Publisher{
		Hub: o.hub.Client(), Tasks: o.Tasks, Wait: 100 * time.Millisecond, Now: time.Now, LocalRepositories: o.hub.Repositories, Stopped: working,
		Held: func(_ context.Context, root string) (bool, error) {
			if root != "round" || o.hub.Branches()["main"] != o.hub.Base {
				t.Errorf("asked about %q with main at %s", root, o.hub.Branches()["main"])
			}
			// More failures than a task has tries, none of which is one.
			switch n := asked.Add(1); {
			case n <= 5:
				return false, errors.New("no answer")
			case n == 6:
				return true, nil
			}
			return false, nil
		},
	}.Implementations()...).Start()

	got, err := o.land(in, func() {})

	if err != nil || got.Commit != commit || o.hub.Branches()["main"] != commit || asked.Load() != 7 {
		t.Errorf("got %v, %v after %d questions, and main at %s", got, err, asked.Load(), o.hub.Branches()["main"])
	}
}

// A publisher that cannot ask about a stop must not take a landing as allowed.
func TestNothingLandsWithoutAWayToAskAboutAStop(t *testing.T) {
	t.Parallel()
	o, in := opened(t, ordinary, "echo b >> docs/a.md")
	o.first.Stop()
	o.first.Wait()
	o.Worker("deaf", publish.Publisher{
		Hub: o.hub.Client(), Tasks: o.Tasks, Now: time.Now, LocalRepositories: o.hub.Repositories, Held: unheld,
	}.Implementations()...).Start()

	got, err := o.land(in, func() {})

	if err == nil || o.hub.Branches()["main"] != o.hub.Base {
		t.Errorf("got %v, %v, and main at %s", got, err, o.hub.Branches()["main"])
	}
}

// Nor may one that cannot ask about a hold.
func TestNothingLandsWithoutAWayToAskAboutAHold(t *testing.T) {
	t.Parallel()
	o, in := opened(t, ordinary, "echo b >> docs/a.md")
	o.first.Stop()
	o.first.Wait()
	o.Worker("unasking", publish.Publisher{
		Hub: o.hub.Client(), Tasks: o.Tasks, Now: time.Now, LocalRepositories: o.hub.Repositories, Stopped: working,
	}.Implementations()...).Start()

	got, err := o.land(in, func() {})

	if err == nil || !strings.Contains(err.Error(), "no way to ask whether the request is held") || o.hub.Branches()["main"] != o.hub.Base {
		t.Errorf("got %v, %v, and main at %s", got, err, o.hub.Branches()["main"])
	}
}

func TestWhatKeepsAChangeFromLanding(t *testing.T) {
	t.Parallel()
	const (
		edit    = "echo b >> docs/a.md"
		unready = "the pull request is not open and ready to bring this commit to main"
		blocked = "a reviewer found something that is blocking"
	)
	leave := func(office) {}
	pull := func(change func(*github.Pull)) func(office) {
		return func(o office) { o.hub.ChangePull(1, change) }
	}
	for name, test := range map[string]struct {
		setting, command string
		mayChange        []string
		between          func(office)
		want             string
	}{
		"no setting":                {"", edit, nil, leave, "the project has no .denden/project.json"},
		"a file lost, no setting":   {"", "rm docs/a.md", nil, leave, "the project has no .denden/project.json; a model has to approve it: it deletes docs/a.md"},
		"no valid setting":          {`{}`, edit, nil, leave, ".denden/project.json is not a valid setting"},
		"a person lands":            {strings.Replace(ordinary, "denden", "person", 1), edit, nil, leave, "the project has a person land every change"},
		"an unlisted file":          {ordinary, edit + "; mkdir cmd; echo x > cmd/x", nil, leave, "a person has to approve it: cmd/x: it holds the rules of approval, or what enforces them"},
		"a guarded file":            {ordinary, edit + "; echo // >> internal/publish/a.go", []string{"internal/publish/a.go"}, leave, "a person has to approve it: internal/publish/a.go: it holds the rules of approval, or what enforces them"},
		"the writer's program":      {ordinary, edit + "; mkdir internal/develop; echo // | tee internal/develop/write.go >internal/develop/develop.go", nil, leave, "a person has to approve it: internal/develop/write.go: it holds logins, secrets, or what confines a program"},
		"a deleted file":            {ordinary, "rm docs/a.md", nil, leave, "a model has to approve it: it deletes docs/a.md"},
		"a test that is gone":       {ordinary, edit + "; sed -i '/TestB/d' internal/a/a_test.go", []string{"internal/a/a_test.go"}, leave, "a model has to approve it: it takes a.TestB out of internal/a/a_test.go"},
		"a test in another folder":  {ordinary, edit + "; sed -i /TestB/d internal/a/a_test.go; mkdir internal/b; printf 'package b\n\nfunc TestB(t *T) {}\n' >internal/b/b_test.go", []string{"internal/a/a_test.go"}, leave, "a model has to approve it: it takes a.TestB out of internal/a/a_test.go"},
		"a large change":            {ordinary, edit + "; seq 400 >docs/b.md; touch docs/empty.md", nil, leave, "a model has to approve it: it changes 401 lines, which is more than 400"},
		"main moved":                {ordinary, edit, nil, func(o office) { o.hub.Commit("docs/a.md", "c\n") }, "main is no longer at the base of the change"},
		"main is open to all":       {ordinary, edit, nil, func(o office) { o.hub.Unguard(true) }, "no ruleset restricts updates of main"},
		"a closed pull request":     {ordinary, edit, nil, pull(func(p *github.Pull) { p.State = "closed" }), unready},
		"a draft":                   {ordinary, edit, nil, pull(func(p *github.Pull) { p.Draft = true }), unready},
		"another commit":            {ordinary, edit, nil, pull(func(p *github.Pull) { p.Head.SHA = "other" }), unready},
		"another branch":            {ordinary, edit, nil, pull(func(p *github.Pull) { p.Base.Ref = "other" }), unready},
		"the first review blocks":   {ordinary, "echo bad codex/a >> docs/a.md", nil, leave, blocked},
		"the second opinion blocks": {ordinary, "echo bad claude-code/b >> docs/a.md", nil, leave, blocked},
		"a second run that failed": {ordinary, edit, nil, func(o office) {
			branches := o.hub.Branches()
			for name, commit := range branches {
				if strings.HasPrefix(name, "presubmit/") {
					if err := o.hub.Client().CreateBranch(t.Context(), "presubmit/other", commit); err != nil {
						t.Error(err)
					}
				}
			}
			o.hub.Finish("presubmit/other", "failure")
		}, "GitHub's check has not passed every time that it ran on this commit"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o, in := opened(t, test.setting, test.command, test.mayChange...)
			var main string
			got, err := o.land(in, func() { test.between(o); main = o.hub.Branches()["main"] })
			if err != nil || got.Commit != "" || strings.Join(got.Reasons, "; ") != test.want || o.hub.Branches()["main"] != main {
				t.Errorf("got %v, %v, want main left alone because %q", got, err, test.want)
			}
		})
	}
}

func TestWhatStillLandsByItself(t *testing.T) {
	t.Parallel()
	for name, command := range map[string]string{
		"a change of just the size":  "seq 399 >docs/b.md; touch docs/empty.md",
		"a test that moved":          "sed -i /TestB/d internal/a/a_test.go; printf 'package a\n\nfunc TestB(t *T) {}\n' >internal/a/b_test.go",
		"a test that says otherwise": "sed -i 's/TestB(t .T) {/&\\n\\tt.Log()\\n/' internal/a/a_test.go",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o, in := opened(t, ordinary, "echo b >> docs/a.md; "+command, "internal/a/a_test.go")
			if got, err := o.land(in, func() {}); err != nil || got.Commit == "" {
				t.Errorf("got %v, %v", got, err)
			}
		})
	}
}

func TestAPatchForAnotherRequestDoesNotLand(t *testing.T) {
	t.Parallel()
	const unanswered = "the patch does not answer the request that it began with"
	for name, test := range map[string]struct {
		change func(*changev1.ChangeRequest)
		want   string
	}{
		"it may change more":  {func(r *changev1.ChangeRequest) { r.MayChange = nil }, unanswered},
		"it says otherwise":   {func(r *changev1.ChangeRequest) { r.Text = "Say c" }, unanswered},
		"its base is another": {func(r *changev1.ChangeRequest) { r.Repository.Commit = strings.Repeat("0", 40) }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o, in := opened(t, ordinary, "echo b >> docs/a.md", "internal/a/a_test.go")
			o.request = proto.CloneOf(o.request)
			test.change(o.request)
			if got, err := o.land(in, func() {}); err != nil || strings.Join(got.Reasons, "; ") != test.want {
				t.Errorf("got %v, %v, want %q", got, err, test.want)
			}
		})
	}
}

func TestOnlyWhatTheWriterMadeLands(t *testing.T) {
	t.Parallel()
	const foreign = "no writer in the work that asks made this patch"
	o, in := opened(t, ordinary, "echo b >> docs/a.md")
	// Earlier patches, the last one before the one that is to land.
	earlier := func(title string) *changev1.Patch {
		patch := proto.CloneOf(in.Patch)
		patch.Title = title
		return patch
	}
	one, two := earlier("one"), earlier("two")
	headOf := func(patch *changev1.Patch) *changev1.Head {
		return &changev1.Head{Branch: "one branch", Repository: &changev1.Repository{Commit: patch.Title}}
	}
	done := func(contract string, from proto.Message, to proto.Message) *taskv1.Task {
		input, inputErr := anypb.New(from)
		value, valueErr := anypb.New(to)
		if err := errors.Join(inputErr, valueErr); err != nil {
			t.Fatal(err)
		}
		return &taskv1.Task{
			Contract: contract, State: taskv1.State_STATE_SUCCEEDED, CompleteInput: input,
			Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: value}},
		}
	}
	write := func(to *changev1.Patch) *taskv1.Task {
		return done(develop.WriteChange.Name, &changev1.WriteChangeRequest{}, to)
	}
	update := func(from, to *changev1.Patch) *taskv1.Task {
		return done(publish.UpdateChange.Name, &changev1.UpdateChangeRequest{Patch: from}, to)
	}
	fix := func(from, to *changev1.Patch) *taskv1.Task {
		return done(develop.FixChange.Name, &changev1.FixChangeRequest{Patch: from, Checked: &changev1.Checked{Head: headOf(from)}}, to)
	}
	published := func(patch *changev1.Patch, head *changev1.Head) *taskv1.Task {
		return done(publish.PublishChange.Name, &changev1.PublishChangeRequest{Patch: patch}, head)
	}
	failed := write(in.Patch)
	failed.State = taskv1.State_STATE_FAILED
	o.round("round", in.PullRequest.Head.Repository.Commit, func(p *work.Plan) {
		in.Review, in.SecondOpinion = "round/next/review", "round/next/second"
		for _, test := range []struct {
			key, want string
			tasks     []*taskv1.Task
		}{
			{"nobody", foreign, nil},
			{"a-writer-who-failed", foreign, []*taskv1.Task{failed}},
			{"another-kind-of-task", foreign, []*taskv1.Task{done(develop.DevelopChange.Name, &changev1.DevelopChangeRequest{}, in.Patch)}},
			{"an-update-of-a-foreign-one", foreign, []*taskv1.Task{update(one, in.Patch), write(two)}},
			{"a-repair-of-itself", foreign, []*taskv1.Task{fix(in.Patch, in.Patch), published(in.Patch, headOf(in.Patch)), update(in.Patch, in.Patch), write(one)}},
			{"a-repair-of-an-unknown-head", foreign, []*taskv1.Task{fix(one, in.Patch), write(one)}},
			{"a-repair-of-a-foreign-head", foreign, []*taskv1.Task{fix(one, in.Patch), published(two, headOf(one)), published(one, headOf(two)), write(one)}},
			// Last, because a change lands only once.
			{"repaired-and-updated-twice", "", []*taskv1.Task{update(two, in.Patch), update(in.Patch, in.Patch), fix(one, two), update(one, one), published(one, headOf(one)), write(one)}},
		} {
			o.Tasks.Alter(func(response any) {
				if listed, ok := response.(*taskv1.ListResponse); ok {
					listed.Tasks = append(slices.DeleteFunc(listed.Tasks, func(t *taskv1.Task) bool { return t.Contract == develop.WriteChange.Name }), test.tasks...)
				}
			})
			if got, err := landing(p, test.key, in); err != nil || strings.Join(got.Reasons, "; ") != test.want {
				t.Errorf("%s gave %v, %v", test.key, got, err)
			}
		}
	})
}

func TestACommitIsReviewedOnlyOnce(t *testing.T) {
	t.Parallel()
	o, in := opened(t, ordinary, "echo b >> docs/a.md")
	commit := in.PullRequest.Head.Repository.Commit
	in.Review, in.SecondOpinion = "round/next/review", "round/next/second"
	o.round("round", commit, func(p *work.Plan) {
		// Reviews of another commit are part of the same work, and do not count.
		for n, head := range []string{o.hub.Base, commit} {
			change := &reviewv1.Change{Repository: githubtest.Name, Base: o.hub.Base, Head: head}
			if _, err := work.Outcome(p, work.Step(p, fmt.Sprint("again", n), review.ReviewChange, &reviewv1.ReviewChangeRequest{Change: change})); err != nil && head == commit {
				t.Error(err)
			}
		}
		if got, err := landing(p, "land", in); err != nil || strings.Join(got.Reasons, "; ") != "this commit was reviewed 3 times, and not twice" {
			t.Errorf("got %v, %v", got, err)
		}
	})
}

func TestOnlyTheReviewsOfTheSameWorkCount(t *testing.T) {
	t.Parallel()
	const (
		unreviewed = "no reviews of this commit by two providers are recorded for the work that asks"
	)
	const undeveloped = "it did not begin with a request to develop a change"
	o, in := opened(t, ordinary, "echo b >> docs/a.md")
	commit := in.PullRequest.Head.Repository.Commit
	o.begin("own-patch", commit, &changev1.DevelopChangeRequest{FinishedRounds: 1, LastPatch: in.Patch}, func(p *work.Plan) {
		in.Review, in.SecondOpinion = "own-patch/next/review", "own-patch/next/second"
		if got, err := landing(p, "land", in); err != nil || strings.Join(got.Reasons, "; ") != undeveloped {
			t.Errorf("a patch that somebody handed in gave %v, %v", got, err)
		}
	})
	o.round("elsewhere", commit, func(*work.Plan) {})
	// Anyone may ask, and say what they like.
	in.Review, in.SecondOpinion = "elsewhere/next/review", "elsewhere/next/second"
	got, err := worktest.Await(o.Office, worktest.Ask(o.Office, "anyone", publish.LandChange, in))
	if err != nil || strings.Join(got.Reasons, "; ") != undeveloped+"; "+unreviewed {
		t.Errorf("a landing that anyone asked for gave %v, %v", got, err)
	}
	o.round("other", o.hub.Base, func(p *work.Plan) {
		in.Review, in.SecondOpinion = "other/next/review", "other/next/second"
		if got, err := landing(p, "land", in); err != nil || strings.Join(got.Reasons, "; ") != unreviewed {
			t.Errorf("reviews of another commit gave %v, %v", got, err)
		}
	})
	o.round("round", commit, func(p *work.Plan) {
		for key, test := range map[string]struct{ first, second string }{
			"none":                 {"", ""},
			"others":               {"elsewhere/next/review", "elsewhere/next/second"},
			"a-mixture":            {"round/next/review", "elsewhere/next/second"},
			"no-such-task":         {"round/next/none", "round/next/second"},
			"another-kind-of-task": {"round/next/prepare", "round/next/second"},
			"no-second-opinion":    {"round/next/review", "round/next/none"},
			"one-provider-twice":   {"round/next/review", "round/next/review"},
		} {
			in.Review, in.SecondOpinion = test.first, test.second
			if got, err := landing(p, key, in); err != nil || !strings.HasPrefix(strings.Join(got.Reasons, "; "), unreviewed) {
				t.Errorf("%s gave %v, %v", key, got, err)
			}
		}
		if main := o.hub.Branches()["main"]; main != o.hub.Base {
			t.Errorf("main moved to %s", main)
		}
		in.Review, in.SecondOpinion = "round/next/review", "round/next/second"
		if got, err := landing(p, "both", in); err != nil || got.Commit != commit {
			t.Errorf("both reviews gave %v, %v", got, err)
		}
	})
}

func TestAPullRequestSaysWhatItsReviewersFound(t *testing.T) {
	t.Parallel()
	o, _ := opened(t, ordinary, "echo b >> docs/a.md")
	patch := o.patch("echo bad codex/a >> docs/a.md")
	head, err := o.publish("again", patch)
	if err != nil {
		t.Fatal(err)
	}
	o.hub.Finish(head.Branch, "success")
	in := &changev1.OpenChangeRequest{
		Patch: patch, Checked: &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED},
		Review: "round/next/review", SecondOpinion: "round/next/second",
	}
	o.round("round", head.Repository.Commit, func(p *work.Plan) {
		if _, err := work.Outcome(p, work.Step(p, "open", publish.OpenChange, in)); err != nil {
			t.Error(err)
		}
	})
	_, bodies := o.hub.Pulls()
	for _, want := range []string{"codex, in task round/next/review, found:\n\n- **blocking**, docs/a.md: ", "claude-code, in task round/next/second, found:\n\n- **should fix**, docs/a.md: "} {
		if !strings.Contains(bodies[2], want) {
			t.Errorf("%q is not in %q", want, bodies[2])
		}
	}
}

func TestALandingMustFitItsRequest(t *testing.T) {
	t.Parallel()
	in := &changev1.LandChangeRequest{PullRequest: &changev1.PullRequest{Head: &changev1.Head{Repository: &changev1.Repository{Commit: "a"}}}}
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
	client := o.hub.Client()
	client.HTTP = &http.Client{Transport: before(func(r *http.Request) {
		if r.Method == http.MethodPatch {
			o.hub.Commit("docs/a.md", "c\n") // main moves at the last moment.
		}
	})}
	o.replace(client, o.Tasks)
	got, err := o.land(in, func() {})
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

// unlisted cannot list tasks.
type unlisted struct {
	taskv1connect.TaskServiceClient
}

func (unlisted) List(context.Context, *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("no answer"))
}

func TestLandingFailsIfItCannotLook(t *testing.T) {
	t.Parallel()
	moved := func(o office) { o.hub.Commit("docs/a.md", "c\n") }
	leave := func(office) {}
	for name, test := range map[string]struct {
		broken  failing
		setting string
		between func(office)
	}{
		"main":             {failing{method: "GET", path: "/git/ref/heads/main"}, ordinary, leave},
		"how main moved":   {failing{method: "GET", path: "/compare/"}, ordinary, moved},
		"the pull request": {failing{method: "GET", path: "/pulls/"}, ordinary, leave},
		"the runs":         {failing{method: "GET", path: "/actions/runs"}, ordinary, leave},
		"moving main":      {failing{method: "PATCH", path: "/git/refs/"}, ordinary, leave},
		"the setting":      {failing{}, ordinary + strings.Repeat(" ", 64<<10), leave},
		"the tasks":        {failing{}, ordinary, leave},
		"the whole tree":   {failing{}, ordinary, leave},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o, in := opened(t, test.setting, "echo b >> docs/a.md")
			client := o.hub.Client()
			test.broken.under = http.DefaultTransport
			client.HTTP = &http.Client{Transport: denying(test.broken)}
			tasks := taskv1connect.TaskServiceClient(o.Tasks)
			switch name {
			case "the tasks":
				tasks = forgetful{tasks}
			case "the whole tree":
				tasks = unlisted{tasks}
			}
			o.replace(client, tasks)
			if got, err := o.land(in, func() { test.between(o) }); err == nil {
				t.Errorf("got %v", got)
			}
		})
	}
}

func TestALandingForAnotherPatchIsRefused(t *testing.T) {
	t.Parallel()
	o, in := opened(t, ordinary, "echo b >> docs/a.md")
	in.Patch = o.patch("echo c >> docs/a.md")
	_, other := worktest.Await(o.Office, worktest.Ask(o.Office, "other", publish.LandChange, in))
	in.Patch = o.patch("true")
	_, empty := worktest.Await(o.Office, worktest.Ask(o.Office, "empty", publish.LandChange, in))
	if other == nil || !strings.Contains(other.Error(), "not for this patch's head") || empty == nil {
		t.Errorf("got %v and %v", other, empty)
	}
}

// replace puts another publisher in the place of the first.
func (o office) replace(hub github.Client, tasks taskv1connect.TaskServiceClient) {
	o.t.Helper()
	o.first.Stop()
	o.first.Wait()
	o.Worker("other", publish.Publisher{
		Hub: hub, Tasks: tasks, Now: time.Now, LocalRepositories: o.hub.Repositories, Stopped: working, Held: unheld,
	}.Implementations()...).Start()
}

// working says that nobody has stopped Denden.
func working(context.Context) (bool, error) { return false, nil }

// unheld says that no request is held.
func unheld(context.Context, string) (bool, error) { return false, nil }
