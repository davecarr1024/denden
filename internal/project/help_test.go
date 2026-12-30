package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/work"
)

type granted struct{}

func (granted) Token(context.Context) (string, error) { return "token", nil }

// sha is a full commit ID made of one character.
func sha(of string) string { return strings.Repeat(of, 40) }

// landings is a fake GitHub that knows what landed on main.
type landings struct {
	main     []string // oldest first
	pulls    map[string][]github.Pull
	commits  map[int][]github.Commit
	comments map[string]github.Comment
	// fail refuses every request whose path holds it.
	fail string
}

func (l *landings) client(t *testing.T) github.Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(l.serve))
	t.Cleanup(server.Close)
	return github.Client{HTTP: server.Client(), API: server.URL, Repository: repository, Tokens: granted{}}
}

func (l *landings) serve(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/repos/"+repository)
	answer := func(value any) { _ = json.NewEncoder(w).Encode(value) }
	switch {
	case l.fail != "" && strings.Contains(path+"?"+r.URL.RawQuery, l.fail):
		w.WriteHeader(http.StatusBadGateway)
	case path == "/git/ref/heads/main":
		answer(map[string]any{"object": map[string]string{"sha": l.main[len(l.main)-1]}})
	case strings.HasPrefix(path, "/compare/"):
		base, head, _ := strings.Cut(strings.TrimPrefix(path, "/compare/"), "...")
		from, to := slices.Index(l.main, base), slices.Index(l.main, head)
		if r.URL.Query().Get("page") == "" { // The merge base.
			common := base
			if from < 0 || to < 0 {
				common = l.main[0]
			} else if to < from {
				common = head
			}
			answer(map[string]any{"merge_base_commit": map[string]string{"sha": common}})
			return
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		size, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
		ahead := l.main[from+1 : to+1]
		var commits []github.Commit
		for _, id := range ahead[min((page-1)*size, len(ahead)):min(page*size, len(ahead))] {
			commits = append(commits, github.Commit{SHA: id})
		}
		answer(map[string]any{"total_commits": len(ahead), "commits": commits})
	case strings.HasPrefix(path, "/commits/"):
		all := l.pulls[strings.TrimSuffix(strings.TrimPrefix(path, "/commits/"), "/pulls")]
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		answer(all[min((page-1)*100, len(all)):min(page*100, len(all))])
	case strings.HasPrefix(path, "/issues/comments/"):
		comment, found := l.comments[strings.TrimPrefix(path, "/issues/comments/")]
		if !found {
			w.WriteHeader(http.StatusNotFound)
		}
		answer(comment)
	default:
		var number int
		_, _ = fmt.Sscanf(path, "/pulls/%d/commits", &number)
		answer(l.commits[number])
	}
}

// merged is a pull request into main that is merged.
func merged(number int, head, mergeCommit string) github.Pull {
	p := github.Pull{Number: number, State: "closed", MergedAt: time.Unix(1000, 0).UTC(), MergeCommit: mergeCommit}
	p.Head.SHA, p.Base.Ref = head, "main"
	return p
}

func made(id, message string) github.Commit {
	c := github.Commit{SHA: id}
	c.Commit.Message = message
	return c
}

// editions keeps every version, as Knowledge does. answers keeps only the latest.
type editions struct {
	answers
	all []*knowledgev1.Version
}

func (e *editions) GetVersion(ctx context.Context, req *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	n := int(req.Msg.Version)
	if n == 0 || e.readErr != nil {
		return e.answers.GetVersion(ctx, req)
	}
	if n > len(e.all) {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no version"))
	}
	return connect.NewResponse(&knowledgev1.GetVersionResponse{Version: e.all[n-1]}), nil
}

func (e *editions) PutVersion(ctx context.Context, req *connect.Request[knowledgev1.PutVersionRequest]) (*connect.Response[knowledgev1.PutVersionResponse], error) {
	got, err := e.answers.PutVersion(ctx, req)
	if err == nil {
		e.all = append(e.all, e.latest)
	}
	return got, err
}

// taskLog is a task service that holds the given tasks.
type taskLog struct {
	taskv1connect.TaskServiceClient
	tasks                    []*taskv1.Task
	submitted                []string
	inputs                   []*anypb.Any
	getErr, listErr, treeErr error
	submitErr                error
}

func (l *taskLog) Get(_ context.Context, req *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	for _, task := range l.tasks {
		if task.Id == req.Msg.Id {
			return connect.NewResponse(&taskv1.GetResponse{Task: task}), l.getErr
		}
	}
	if l.getErr != nil {
		return nil, l.getErr
	}
	return nil, connect.NewError(connect.CodeNotFound, errors.New("no task"))
}

func (l *taskLog) List(_ context.Context, req *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	err := l.listErr
	if req.Msg.Root != "" {
		err = l.treeErr
	}
	if err != nil {
		return nil, err
	}
	var found []*taskv1.Task
	for _, task := range l.tasks {
		root, _, below := strings.Cut(task.Id, "/")
		if req.Msg.Roots && !below || root == req.Msg.Root {
			found = append(found, task)
		}
	}
	return connect.NewResponse(&taskv1.ListResponse{Tasks: found}), nil
}

func (l *taskLog) Submit(_ context.Context, req *connect.Request[taskv1.SubmitRequest]) (*connect.Response[taskv1.SubmitResponse], error) {
	if l.submitErr != nil {
		return nil, l.submitErr
	}
	l.submitted = append(l.submitted, req.Msg.Key)
	l.inputs = append(l.inputs, req.Msg.Input)
	return connect.NewResponse(&taskv1.SubmitResponse{Task: &taskv1.Task{Id: req.Msg.Key}}), nil
}

func ended(t *testing.T, id, contract string, out proto.Message) *taskv1.Task {
	t.Helper()
	value, err := anypb.New(out)
	if err != nil {
		t.Fatal(err)
	}
	return &taskv1.Task{Id: id, Contract: contract, State: taskv1.State_STATE_SUCCEEDED,
		Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: value}}}
}

// developed are the tasks of a request that published a commit and opened a pull
// request, and landed it if so said.
func developed(t *testing.T, root string, number int32, id string, lands bool) []*taskv1.Task {
	t.Helper()
	head := &changev1.Head{Repository: &changev1.Repository{Name: repository, Commit: id}}
	tasks := []*taskv1.Task{
		{Id: root, Contract: developContract, State: taskv1.State_STATE_SUCCEEDED},
		ended(t, root+"/publish", publishContract, head),
		ended(t, root+"/open", openContract, &changev1.PullRequest{Number: number, Head: head}),
		{Id: root + "/running", Contract: landContract, State: taskv1.State_STATE_READY},
	}
	if lands {
		tasks = append(tasks, landing(t, root+"/land", repository, number, id))
	}
	return tasks
}

// landing is a LandChange task that succeeded.
func landing(t *testing.T, id, in string, number int32, commit string) *taskv1.Task {
	t.Helper()
	task := ended(t, id, landContract, &changev1.Landing{Commit: commit})
	task.Input = landRequest(t, in, number)
	return task
}

// landRequest is what a LandChange task is asked.
func landRequest(t *testing.T, in string, number int32) *anypb.Any {
	t.Helper()
	input, err := anypb.New(&changev1.LandChangeRequest{PullRequest: &changev1.PullRequest{
		Number: number, Head: &changev1.Head{Repository: &changev1.Repository{Name: in}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return input
}

// asked is the request that the watcher would submit now.
func asked(t *testing.T, items *editions, hub github.Client) *changev1.RecordHelpRequest {
	t.Helper()
	head, _, err := hub.Branch(t.Context(), "main")
	if err != nil {
		t.Fatal(err)
	}
	return &changev1.RecordHelpRequest{Commit: head, After: int32(len(items.all))}
}

// look records once, with a recorder that remembers nothing from before.
func look(t *testing.T, items *editions, tasks *taskLog, hub github.Client) *changev1.RecordHelpResponse {
	t.Helper()
	out, err := (recorder{items, tasks, hub, slog.New(slog.DiscardHandler)}).next(t.Context(), asked(t, items, hub))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// said writes a record's helps as "kind actor", in order.
func said(record *changev1.LandedPull) string {
	var all []string
	for _, h := range record.Helps {
		all = append(all, strings.ToLower(strings.TrimPrefix(h.Kind.String(), "KIND_")+" "+strings.TrimPrefix(h.Actor.String(), "ACTOR_")))
	}
	return strings.Join(all, ", ")
}

const box = "wish-abcdefghijklmnopqrstuvwx27"

func TestWhoHelpedIsRecordedFromWhatDendenCanRead(t *testing.T) {
	t.Parallel()
	hub := &landings{main: []string{sha("0")}, pulls: map[string][]github.Pull{}, commits: map[int][]github.Commit{}}
	items, tasks := &editions{}, &taskLog{}
	client := hub.client(t)
	if first := look(t, items, tasks, client); first.Since != sha("0") || len(first.Records) != 0 {
		t.Fatalf("first look = %v", first)
	}
	if again := look(t, items, tasks, client); again.Since != sha("0") || items.latest.Ref.Version != 1 {
		t.Fatalf("a main without anything new = %v", again)
	}

	// From the box and landed by Denden. Asked for by an agent, with an agent's
	// commit on Denden's branch, and landed by hand. Two steps in one merge, and
	// one that was squashed.
	hub.main = append(hub.main, sha("a"), sha("b"), sha("c"), sha("d"), sha("e"), sha("f"), sha("9"))
	hub.pulls = map[string][]github.Pull{
		// The pull request that counts is on the second page of GitHub's answer.
		sha("a"): append(slices.Repeat([]github.Pull{{State: "closed"}}, 100), merged(1, sha("a"), sha("a"))),
		sha("b"): {merged(2, sha("c"), sha("c"))},
		sha("c"): {merged(2, sha("c"), sha("c"))},
		sha("d"): {merged(3, sha("d"), sha("f"))},
		sha("e"): {merged(4, sha("e"), sha("f"))},
		sha("f"): {merged(3, sha("d"), sha("f")), merged(4, sha("e"), sha("f"))},
		sha("9"): {merged(5, sha("8"), sha("9")), {State: "closed"}},
	}
	closed := github.Pull{State: "closed"}
	closed.Base.Ref = "main"
	hub.pulls[sha("9")] = append(hub.pulls[sha("9")], closed)
	hub.commits = map[int][]github.Commit{
		1: {made(sha("a"), "Do it\n\nCo-Authored-By: Claude Opus <noreply@anthropic.com>")},
		2: {made(sha("b"), "Do it"), made(sha("c"), "Fix it\r\n\r\nClaude-Session: https://claude.ai/code/x\r\n")},
		3: {made(sha("d"), "Do it")},
		4: {made(sha("e"), "Do it\n\nCo-Authored-By: Claude Monet <monet@example.com>"), made(sha("a"), "Claude-Session: x")},
		5: {made(sha("8"), "Co-authored-by: Codex <codex@example.com>")},
	}
	at := time.Unix(5, 0)
	comment := github.Comment{Body: "/denden change\nDo it.\n\n---\n_Generated by [Claude Code](https://claude.ai/code/x)_\n"}
	comment.Created, comment.Updated = at, at
	plain := github.Comment{Body: "/denden propose\nSomething Generated by [Claude Code] said.", Created: at, Updated: at}
	hub.comments = map[string]github.Comment{"7": comment, "8": plain}
	tasks.tasks = slices.Concat(
		developed(t, box, 1, sha("a"), true),
		developed(t, "ask-7", 2, sha("b"), false),
		developed(t, "ask-8-step-1", 3, sha("d"), false),
		developed(t, "my own words", 5, sha("7"), false),
		[]*taskv1.Task{
			{Id: "docs-1", Contract: "other"},
			// The same commit landed in another repository says nothing about this one.
			landing(t, box+"/elsewhere", "owner/fork", 2, sha("c")),
		},
	)
	request := asked(t, items, client)
	got := look(t, items, tasks, client)
	// An attempt whose answer was lost is followed by one that returns the same.
	again, err := (recorder{items, tasks, client, slog.New(slog.DiscardHandler)}).next(t.Context(), request)
	if err != nil || !proto.Equal(again, got) || len(items.all) != 2 {
		t.Fatalf("asked again = %v, %v", again, err)
	}

	want := []struct {
		number        int32
		commit, helps string
		tasks         []string
	}{
		{1, sha("a"), "worded person, wrote denden, landed denden", []string{box}},
		{2, sha("c"), "worded agent, wrote denden, wrote agent, landed unknown", []string{"ask-7"}},
		{3, sha("d"), "worded denden, answered unknown, worded unknown, wrote denden, landed unknown", []string{"ask-8-step-1", "ask-8"}},
		{4, sha("e"), "worded unknown, wrote unknown, landed unknown", nil},
		{5, sha("9"), "worded unknown, wrote agent, landed unknown", nil},
	}
	if len(got.Records) != len(want) || got.Since != sha("9") || got.Until != "" {
		t.Fatalf("records = %v", got)
	}
	for i, w := range want {
		r := got.Records[i]
		if r.Number != w.number || r.Commit != w.commit || said(r) != w.helps || !slices.Equal(r.Tasks, w.tasks) || r.LandedAt.GetSeconds() != 1000 {
			t.Errorf("record %d = %v (%s)", i, r, said(r))
		}
	}
}

func TestARecordGoesOnFromTheLastInBatches(t *testing.T) {
	t.Parallel()
	hub := &landings{main: []string{sha("0")}}
	items, client := &editions{}, hub.client(t)
	look(t, items, &taskLog{}, client)
	for i := range helpBatch + 1 {
		hub.main = append(hub.main, fmt.Sprintf("%040d", i+1))
	}
	end := hub.main[len(hub.main)-1]
	if got := look(t, items, &taskLog{}, client); got.Since != sha("0") || got.Until != end || got.Pages != 1 {
		t.Fatalf("first batch = %v", got)
	}
	if revision := items.latest.Source.Revision; revision != end {
		t.Errorf("the batch was read at %s, not %s", end, revision)
	}
	// Main moves on between two looks.
	hub.main = append(hub.main, sha("a"))
	if got := look(t, items, &taskLog{}, client); got.Since != end || got.Until != "" || got.Pages != 0 {
		t.Fatalf("second batch = %v", got)
	}
	if got := look(t, items, &taskLog{}, client); got.Since != sha("a") {
		t.Fatalf("what came meanwhile = %v", got)
	}
}

func TestAFailedLookIsRepeated(t *testing.T) {
	t.Parallel()
	open := github.Pull{Number: 1, State: "open"}
	open.Head.SHA, open.Base.Ref = sha("a"), "main"
	running := &taskv1.Task{Id: "ask-7/again", Contract: landContract, State: taskv1.State_STATE_RUNNING,
		Input: landRequest(t, repository, 1)}
	for name, spoil := range map[string]func(*landings, *editions, *taskLog){
		"no main":       func(l *landings, _ *editions, _ *taskLog) { l.fail = "/git/ref" },
		"no knowledge":  func(_ *landings, a *editions, _ *taskLog) { a.readErr = errors.New("away") },
		"another value": func(_ *landings, a *editions, _ *taskLog) { a.latest.Value = &anypb.Any{} },
		"no ancestry":   func(l *landings, _ *editions, _ *taskLog) { l.fail = "/compare/" },
		"no comparison": func(l *landings, _ *editions, _ *taskLog) { l.fail = "page=1&per_page=50" },
		"no pulls":      func(l *landings, _ *editions, _ *taskLog) { l.fail = "/commits/" },
		"not yet merged": func(l *landings, _ *editions, _ *taskLog) {
			l.pulls[sha("a")] = []github.Pull{open}
		},
		"still landing": func(_ *landings, _ *editions, s *taskLog) { s.tasks = append(s.tasks, running) },
		"no merge base": func(l *landings, _ *editions, _ *taskLog) {
			l.pulls[sha("a")], l.fail = []github.Pull{merged(1, sha("b"), sha("a"))}, "..."+sha("b")
		},
		"no roots":        func(_ *landings, _ *editions, s *taskLog) { s.listErr = errors.New("away") },
		"no tree":         func(_ *landings, _ *editions, s *taskLog) { s.treeErr = errors.New("away") },
		"no comment":      func(l *landings, _ *editions, _ *taskLog) { l.fail = "/issues/" },
		"no pull commits": func(l *landings, _ *editions, _ *taskLog) { l.fail = "/pulls/1/commits" },
		"not saved":       func(_ *landings, a *editions, _ *taskLog) { a.writeErr = errors.New("away") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			hub := &landings{main: []string{sha("0")}, pulls: map[string][]github.Pull{sha("a"): {merged(1, sha("a"), sha("a"))}}}
			items, tasks := &editions{}, &taskLog{tasks: developed(t, "ask-99999999999999999999", 1, sha("a"), false)}
			tasks.tasks = append(tasks.tasks, developed(t, "ask-7", 1, sha("a"), false)...)
			client := hub.client(t)
			look(t, items, tasks, client)
			hub.main = append(hub.main, sha("a"))
			in := asked(t, items, client)
			spoil(hub, items, tasks)
			r := recorder{items, tasks, client, slog.New(slog.DiscardHandler)}
			_, err := r.record(t.Context(), nil, in)
			var later *work.Postponement
			if !errors.As(err, &later) {
				t.Fatalf("record = %v", err)
			}
		})
	}
}

func TestOnlyWhatGoesOnAlongMainIsRecorded(t *testing.T) {
	t.Parallel()
	hub := &landings{main: []string{sha("0")}}
	items, client := &editions{}, hub.client(t)
	look(t, items, &taskLog{}, client)
	hub.main = append(hub.main, sha("a"))
	look(t, items, &taskLog{}, client)
	r := recorder{items, &taskLog{}, client, slog.New(slog.DiscardHandler)}
	for name, in := range map[string]*changev1.RecordHelpRequest{
		"no commit":          {After: 2},
		"no such version":    {Commit: sha("a"), After: 5},
		"a negative version": {Commit: sha("a"), After: -1},
		"not on main":        {Commit: sha("7"), After: 2},
		"behind the records": {Commit: sha("0"), After: 2},
	} {
		_, err := r.record(t.Context(), nil, in)
		var failed *work.Failure
		if !errors.As(err, &failed) {
			t.Errorf("%s: record = %v", name, err)
		}
	}
	hub.fail = "/compare/"
	if _, err := r.next(t.Context(), &changev1.RecordHelpRequest{Commit: sha("0"), After: 2}); err == nil {
		t.Error("recorded without knowing that the commit is on main")
	}
	if len(items.all) != 2 {
		t.Errorf("%d versions", len(items.all))
	}
}

func TestTheWatcherAsksForOneRecordAtATime(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	hub := &landings{main: []string{sha("0")}}
	items, tasks, client := &editions{}, &taskLog{}, hub.client(t)
	observe := func() {
		t.Helper()
		if err := observeHelp(ctx, items, tasks, client); err != nil {
			t.Fatal(err)
		}
	}
	observe()
	tasks.tasks = []*taskv1.Task{{Id: "help-0-0", State: taskv1.State_STATE_READY}}
	observe()
	tasks.tasks[0].State = taskv1.State_STATE_FAILED
	observe()
	if !slices.Equal(tasks.submitted, []string{"help-0-0", "help-0-1"}) {
		t.Fatalf("submitted %v", tasks.submitted)
	}
	in := &changev1.RecordHelpRequest{}
	if err := tasks.inputs[1].UnmarshalTo(in); err != nil || in.Commit != sha("0") || in.After != 0 {
		t.Fatalf("asked %v, %v", in, err)
	}
	r := recorder{items, tasks, client, slog.New(slog.DiscardHandler)}
	if _, err := r.record(ctx, nil, in); err != nil {
		t.Fatal(err)
	}
	observe()
	if len(tasks.submitted) != 2 {
		t.Fatalf("asked without anything new: %v", tasks.submitted)
	}

	hub.main = append(hub.main, sha("a"))
	for _, spoil := range []func(){
		func() { tasks.submitErr = errors.New("away") },
		func() { tasks.getErr = errors.New("away") },
		func() { items.readErr = errors.New("away") },
		func() { hub.fail = "/git/ref" },
	} {
		spoil()
		if err := observeHelp(ctx, items, tasks, client); !errors.Is(err, errUnavailable) {
			t.Errorf("observe = %v", err)
		}
	}
}

func TestOnlyDendensOwnHelpIsWatched(t *testing.T) {
	t.Parallel()
	WatchHelp(t.Context(), nil, nil, github.Client{Repository: "elsewhere/denden"}, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	out := &stopOnLog{stop: cancel}
	hub := &landings{main: []string{sha("0")}, fail: "/git/ref"}
	WatchHelp(ctx, &answers{latest: &knowledgev1.Version{}}, &taskLog{}, hub.client(t), slog.New(slog.NewTextHandler(out, nil)))
	if !strings.Contains(out.String(), "recording help paused") {
		t.Errorf("log = %q", out)
	}
}
