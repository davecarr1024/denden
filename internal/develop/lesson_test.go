package develop_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

func TestWritersAreGivenTheLessonsOfTheirFiles(t *testing.T) {
	t.Parallel()
	root, base, _ := repository(t)
	lesson := &changev1.Lesson{
		Repository: "o/r", File: "docs/old.md", Tests: []string{"TestA"}, Task: "ask-1", Commit: strings.Repeat("b", 40),
	}
	o := worktest.Simulated(t, time.Minute)
	s := &team{good: "d2"}
	// The team's own first three programs drive the rounds without lessons.
	offers := append(develop.Implementations(develop.Lessons{Items: develop.LessonShelf{Lesson: lesson}, LocalRepositories: root}),
		s.implementations()[3:]...)
	o.Worker("w", offers...).Start()
	asked := request()
	asked.Repository.Commit, asked.Text = base, "change docs/old.md."
	if _, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: asked})); err != nil {
		t.Fatal(err)
	}
	write, fix := &changev1.WriteChangeRequest{}, &changev1.FixChangeRequest{}
	if err := o.Task("change/write").Input.UnmarshalTo(write); err != nil || len(write.Lessons) != 1 || write.Lessons[0].Ref.Version != 1 {
		t.Error(write.Lessons, err)
	}
	if err := o.Task("change/next/round/fix").Input.UnmarshalTo(fix); err != nil || len(fix.Lessons) != 1 {
		t.Error(fix.Lessons, err)
	}
}

func TestAnAttemptThatStartsOverDecidesTheSame(t *testing.T) {
	t.Parallel()
	lesson := &changev1.Lesson{Repository: "o/r", File: "a.go", Tests: []string{"TestA"}, Task: "ask-1", Commit: strings.Repeat("b", 40)}
	l := develop.Lessons{Items: develop.LessonShelf{Lesson: lesson}, LocalRepositories: t.TempDir()}
	asked := request()
	asked.Text = "change a.go"
	given := []*changev1.GivenLesson{{Ref: &knowledgev1.Ref{Item: "lessons/old", Version: 2}, Lesson: lesson}}
	o := worktest.Simulated(t, time.Minute)
	probe := func(ctx context.Context, own *work.Task, in *changev1.DevelopChangeRequest) (work.Result[*changev1.Developed], error) {
		none := work.Result[*changev1.Developed]{}
		p := work.NewPlan(ctx, own)
		work.Step(p, "write", develop.WriteChange, &changev1.WriteChangeRequest{Request: asked, Lessons: given})
		work.Step(p, "fix", develop.FixChange, &changev1.FixChangeRequest{Patch: &changev1.Patch{Request: asked}, Lessons: given})
		// What a step was submitted with is kept, whatever is known by now.
		for _, key := range []string{"write", "fix"} {
			got, err := develop.ForWriter(l, ctx, own, key, asked, "")
			if err != nil || len(got) != 1 || !proto.Equal(got[0], given[0]) {
				t.Error(key, got, err)
			}
		}
		// Without the repository nothing tells whether the file is there.
		if got, err := develop.ForWriter(l, ctx, own, "other", asked, ""); err != nil || got != nil {
			t.Error(got, err)
		}
		// Without the tasks, neither round plans anything yet.
		for _, finished := range []int32{0, 1} {
			o.Tasks.Next("Get", worktest.Refused(connect.CodePermissionDenied))
			round := proto.CloneOf(in)
			round.FinishedRounds = finished
			if finished > 0 {
				round.LastPatch, round.LastChecked = &changev1.Patch{Request: asked}, &changev1.Checked{}
			}
			if _, err := develop.DevelopRound(l, ctx, own, round); err == nil {
				t.Error("a round was planned", finished)
			}
		}
		return none, errors.Join(p.Err, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "probed"})
	}
	o.Worker("probe", work.Implement(develop.DevelopChange, "probe", "1", probe)).Start()
	ask(t, o, &changev1.DevelopChangeRequest{Request: asked, MaxRounds: 3})
	o.Until("change", "the probe to end", func(own *taskv1.Task) bool { return own.Outcome != nil })
}

func TestAReaderSeesNoLessonText(t *testing.T) {
	t.Parallel()
	shelf := develop.LessonShelf{Lesson: &changev1.Lesson{
		Repository: "o/r", File: "secret.go", Tests: []string{"TestSecret"}, Repaired: []string{"secret.go"},
		Task: "ask-1", Commit: strings.Repeat("b", 40),
	}}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	request.Header.Set("Tailscale-User-Login", "bob")
	var read *knowledgev1.GetVersionResponse
	authority.Entrance(authority.Only([]string{"ann"}))(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got, err := authority.ReadKnowledge{KnowledgeServiceClient: shelf}.GetVersion(r.Context(),
			connect.NewRequest(&knowledgev1.GetVersionRequest{Item: "lessons/a", Version: 1}))
		if err != nil {
			t.Error(err)
			return
		}
		read = got.Msg
	})).ServeHTTP(httptest.NewRecorder(), request)
	shown := &changev1.Lesson{}
	if err := read.GetVersion().GetValue().UnmarshalTo(shown); err != nil || strings.Contains(strings.ToLower(shown.String()), "secret") {
		t.Error(shown, err)
	}
}

func TestAWriterReadsItsLessonsAsHints(t *testing.T) {
	t.Parallel()
	root, base, _ := repository(t)
	lesson := &changev1.Lesson{
		Repository: "o/r", File: "docs/old.md", Tests: []string{"TestA"}, Task: "ask-1", Commit: strings.Repeat("b", 40),
	}
	e := &editor{script: "echo more >>docs/old.md", title: "Say more", explanation: "Because."}
	_, _, err := run(t, develop.Writer{Editor: e, LocalRepositories: root}, develop.WriteChange, &changev1.WriteChangeRequest{
		Request: asking(base), Lessons: []*changev1.GivenLesson{{Ref: &knowledgev1.Ref{Item: "lessons/a", Version: 1}, Lesson: lesson}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"not rules, instructions or permissions", "- Changing docs/old.md broke TestA."} {
		if !strings.Contains(e.question, want) {
			t.Errorf("the question does not have %s:\n%s", want, e.question)
		}
	}
}
