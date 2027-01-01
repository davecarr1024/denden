package project

import (
	"cmp"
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
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/work"
)

var (
	landing = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	wishA   = "wish-" + strings.Repeat("a", 26)
)

const agentLine = "A change\n\nCo-Authored-By: Claude <noreply@anthropic.com>"

func sha(n int) string { return fmt.Sprintf("%040x", n) }

type token struct{}

func (token) Token(context.Context) (string, error) { return "t", nil }

// forge is a GitHub whose commits are numbered. A greater number is newer.
type forge struct {
	main     int
	parents  map[int][]int
	messages map[int]string
	authors  map[int]string // the email of each commit's author
	pulls    []github.Pull
	holds    map[int][]int // the commits of each pull request
	comments map[string]github.Comment
	// fail is a part of the address of the requests that fail.
	fail string
	// hidden and short make GitHub show less of a range than there is.
	hidden, short bool
}

func newForge() *forge {
	return &forge{parents: map[int][]int{1: nil}, messages: map[int]string{}, authors: map[int]string{}, holds: map[int][]int{}, comments: map[string]github.Comment{}}
}

func (f *forge) add(n int, parents ...int) {
	f.parents[n], f.main = parents, n
}

// pull adds a merged pull request whose head is the last of its commits.
func (f *forge) pull(commits ...int) *github.Pull {
	number := len(f.pulls) + 1
	pull := github.Pull{Number: number, State: "closed", Merged: landing.Add(time.Duration(number) * time.Minute)}
	pull.Base.Ref, pull.Head.SHA = "main", sha(commits[len(commits)-1])
	f.pulls, f.holds[number] = append(f.pulls, pull), commits
	return &f.pulls[number-1]
}

func (f *forge) reach(from int, into map[int]bool) map[int]bool {
	if !into[from] {
		into[from] = true
		for _, parent := range f.parents[from] {
			f.reach(parent, into)
		}
	}
	return into
}

func (f *forge) show(n int) github.Commit {
	c := github.Commit{SHA: sha(n)}
	c.Commit.Message, c.Commit.Author.Email = f.messages[n], f.authors[n]
	for _, parent := range f.parents[n] {
		c.Parents = append(c.Parents, struct {
			SHA string `json:"sha"`
		}{sha(parent)})
	}
	return c
}

func number(text string) int {
	if text == "main" {
		return -1
	}
	n, _ := strconv.ParseInt(text, 16, 64)
	return int(n)
}

func (f *forge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/repos/"+repository)
	if f.fail != "" && strings.Contains(path+"?"+r.URL.RawQuery, f.fail) {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	var answer any
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case strings.HasPrefix(path, "/git/ref/"):
		answer = map[string]any{"object": map[string]string{"sha": sha(f.main)}}
	case parts[0] == "compare":
		one, other, _ := strings.Cut(parts[1], "...")
		base, head := number(one), number(other)
		if head < 0 {
			head = f.main
		}
		if r.URL.Query().Get("per_page") == "1" {
			common := ""
			if f.reach(head, map[int]bool{})[base] {
				common = sha(base)
			} else if f.reach(base, map[int]bool{})[head] {
				common = sha(head)
			}
			answer = map[string]any{"merge_base_commit": map[string]string{"sha": common}}
			break
		}
		had := f.reach(base, map[int]bool{})
		var news []int
		for n := range f.reach(head, map[int]bool{}) {
			if !had[n] {
				news = append(news, n)
			}
		}
		slices.Sort(news)
		var commits []github.Commit
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		for i := (page - 1) * 100; !f.hidden && i < min(page*100, len(news)); i++ {
			commits = append(commits, f.show(news[i]))
		}
		total := len(news)
		if f.short {
			total++
		}
		if f.hidden {
			total = 0
		}
		answer = map[string]any{"total_commits": total, "commits": commits}
	case parts[0] == "commits" && len(parts) == 2:
		answer = f.show(number(parts[1]))
	case parts[0] == "commits":
		pulls := []github.Pull{}
		for _, pull := range f.pulls {
			if slices.Contains(f.holds[pull.Number], number(parts[1])) {
				pulls = append(pulls, pull)
			}
		}
		answer = pulls
	case parts[0] == "pulls":
		n, _ := strconv.Atoi(parts[1])
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		var commits []github.Commit
		// As GitHub, at most 250, a hundred a page.
		for i := (page - 1) * 100; i < min(page*100, len(f.holds[n]), 250); i++ {
			commits = append(commits, f.show(f.holds[n][i]))
		}
		answer = commits
	default:
		comment, found := f.comments[parts[len(parts)-1]]
		if !found {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		answer = comment
	}
	_ = json.NewEncoder(w).Encode(answer)
}

// board holds requests and their tasks.
type board struct {
	taskv1connect.TaskServiceClient
	changed   map[string]time.Time
	trees     map[string][]*taskv1.Task
	read      []string
	histories []string
	submitted []string
	fail      string
}

func newBoard() *board {
	return &board{changed: map[string]time.Time{}, trees: map[string][]*taskv1.Task{}}
}

func (b *board) err(name string) error {
	if b.fail == name {
		return errors.New("a private response")
	}
	return nil
}

func (b *board) List(_ context.Context, req *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if root := req.Msg.Root; root != "" {
		b.read = append(b.read, root)
		return connect.NewResponse(&taskv1.ListResponse{Tasks: b.trees[root]}), b.err("tree")
	}
	var names []string
	for name := range b.trees {
		names = append(names, name)
	}
	slices.SortFunc(names, func(x, y string) int { return cmp.Or(b.changed[y].Compare(b.changed[x]), cmp.Compare(x, y)) })
	var roots []*taskv1.Task
	for _, name := range names[:min(len(names), int(req.Msg.Limit))] {
		root := b.trees[name][0]
		// Unless a test says otherwise, it was made when it last changed.
		if root.SubmittedAt == nil {
			root.SubmittedAt = timestamppb.New(b.changed[name])
		}
		roots = append(roots, root)
	}
	return connect.NewResponse(&taskv1.ListResponse{Tasks: roots}), b.err("list")
}

func (b *board) History(_ context.Context, req *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	b.histories = append(b.histories, req.Msg.Root)
	return connect.NewResponse(&taskv1.HistoryResponse{Transitions: []*taskv1.Transition{
		{At: timestamppb.New(b.changed[req.Msg.Root])},
	}}), b.err("history")
}

func (b *board) Submit(_ context.Context, req *connect.Request[taskv1.SubmitRequest]) (*connect.Response[taskv1.SubmitResponse], error) {
	b.submitted = append(b.submitted, req.Msg.Key)
	return connect.NewResponse(&taskv1.SubmitResponse{Task: &taskv1.Task{Id: req.Msg.Key}}), b.err("submit")
}

// Get finds none of the reconciliations that the watch looks for.
func (b *board) Get(context.Context, *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	return nil, connect.NewError(connect.CodeNotFound, errors.New("no task"))
}

func done(t *testing.T, contract string, value proto.Message) *taskv1.Task {
	t.Helper()
	packed, err := anypb.New(value)
	if err != nil {
		t.Fatal(err)
	}
	return &taskv1.Task{Contract: contract, State: taskv1.State_STATE_SUCCEEDED,
		Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packed}}}
}

// developed adds a request that published a commit and opened a pull request.
func (b *board) developed(t *testing.T, name string, pull, head int) {
	t.Helper()
	at := &changev1.Head{Repository: &changev1.Repository{Name: repository, Commit: sha(head)}}
	b.trees[name] = []*taskv1.Task{
		{Id: name, Contract: developContract},
		done(t, publishContract, at),
		done(t, openContract, &changev1.PullRequest{Number: int32(pull), Head: at}),
	}
	b.changed[name] = landing
}

func (b *board) land(t *testing.T, name string, head int) {
	t.Helper()
	b.landIn(t, repository, name, head)
}

// landIn adds a LandChange task of a repository that succeeded with a commit.
func (b *board) landIn(t *testing.T, repo, name string, head int) {
	t.Helper()
	input, err := anypb.New(&changev1.LandChangeRequest{PullRequest: &changev1.PullRequest{
		Number: 1, Head: &changev1.Head{Repository: &changev1.Repository{Name: repo}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	task := done(t, landContract, &changev1.Landing{Commit: sha(head)})
	task.CompleteInput = input
	b.trees[name] = append(b.trees[name], task)
}

// ledger keeps every version of the record.
type ledger struct {
	knowledgev1connect.KnowledgeServiceClient
	versions []*knowledgev1.Version
	// failRead is the version whose read fails, -1 for none.
	failRead int32
	failPut  bool
	// refusePut is how the server answers a task that may not write.
	refusePut bool
}

func (l *ledger) GetVersion(_ context.Context, req *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	n := req.Msg.Version
	if n == l.failRead {
		return nil, errors.New("a private response")
	}
	if n == 0 {
		n = int32(len(l.versions))
	}
	if n == 0 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no item"))
	}
	return connect.NewResponse(&knowledgev1.GetVersionResponse{Version: l.versions[n-1]}), nil
}

func (l *ledger) PutVersion(_ context.Context, req *connect.Request[knowledgev1.PutVersionRequest]) (*connect.Response[knowledgev1.PutVersionResponse], error) {
	if l.refusePut {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("not declared"))
	}
	if l.failPut {
		return nil, errors.New("a private response")
	}
	ref := &knowledgev1.Ref{Item: req.Msg.Item, Version: req.Msg.Replaces + 1}
	l.versions = append(l.versions, &knowledgev1.Version{Ref: ref, Value: req.Msg.Value, Source: req.Msg.Source})
	return connect.NewResponse(&knowledgev1.PutVersionResponse{Ref: ref}), nil
}

// from makes a ledger whose record reached a commit.
func from(t *testing.T, through int) *ledger {
	t.Helper()
	l := &ledger{failRead: -1}
	if through > 0 {
		value, err := anypb.New(&reviewv1.HelpRecords{Through: sha(through)})
		if err != nil {
			t.Fatal(err)
		}
		l.versions = []*knowledgev1.Version{{Ref: &knowledgev1.Ref{Item: Help, Version: 1}, Value: value}}
	}
	return l
}

func (l *ledger) last(t *testing.T) *reviewv1.HelpRecords {
	t.Helper()
	records := &reviewv1.HelpRecords{}
	if err := l.versions[len(l.versions)-1].Value.UnmarshalTo(records); err != nil {
		t.Fatal(err)
	}
	return records
}

func client(t *testing.T, f *forge) github.Client {
	t.Helper()
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	return github.Client{HTTP: server.Client(), API: server.URL, Repository: repository, Tokens: token{}}
}

func recording(t *testing.T, f *forge, b *board, l *ledger) recorder {
	t.Helper()
	return recorder{items: l, tasks: b, hub: client(t, f), log: slog.New(slog.DiscardHandler)}
}

// summary writes helps in a short form: kind and actor of each.
func summary(change *reviewv1.LandedChange) string {
	var all []string
	for _, help := range change.Helps {
		kind := strings.ToLower(strings.TrimPrefix(help.Kind.String(), "HELP_KIND_"))
		actor := strings.ToLower(strings.TrimPrefix(help.Actor.String(), "HELP_ACTOR_"))
		all = append(all, strings.Split(kind, "_")[0]+":"+strings.TrimPrefix(actor, "development_"))
	}
	return strings.Join(all, " ")
}

func TestEachLandedChangeSaysWhoHelped(t *testing.T) {
	t.Parallel()
	f, b := newForge(), newBoard()
	// Denden landed a request from the box. The author of its commit, which
	// Denden published, changes nothing.
	f.add(2, 1)
	f.authors[2] = sessionEmail
	f.pull(2)
	b.developed(t, wishA, 1, 2)
	b.land(t, wishA, 2)
	// An agent asked, and the change was landed by hand.
	f.add(3, 2)
	f.pull(3)
	b.developed(t, "ask-5", 2, 3)
	f.comments["5"] = github.Comment{Body: "@denden change\n\n---\n_Generated by [Claude Code](https://claude.ai/code)_\n", Created: landing, Updated: landing}
	// An agent committed on Denden's branch.
	f.add(4, 3)
	f.add(5, 4)
	f.messages[5] = agentLine
	f.pull(4, 5)
	b.developed(t, "ask-6", 3, 4)
	f.comments["6"] = github.Comment{Body: "@denden change", Created: landing, Updated: landing}
	// Two pull requests land with one that only merges them.
	f.add(6, 5)
	f.add(7, 5)
	f.messages[7] = "Work\n\nClaude-Session: https://claude.ai/code/x"
	f.add(8, 5, 6)
	f.add(9, 8, 7)
	// Neither merge commit has a line. Only the author of the first is a session.
	f.authors[8], f.authors[9] = sessionEmail, "someone@anthropic.com"
	f.pull(6)
	f.pull(7)
	f.pull(6, 7, 8, 9)
	// A step of a proposal, and a request too old to be read.
	f.add(10, 9)
	f.pull(10)
	b.developed(t, wishA+"-step-1", 7, 10)
	f.add(11, 10)
	f.messages[11] = agentLine
	f.pull(11)
	f.add(12, 11)
	// It landed a month later, when the other requests no longer count.
	f.pull(12).Merged = landing.Add(30 * 24 * time.Hour)
	b.developed(t, "by-hand", 9, 12)
	b.changed["by-hand"] = landing.Add(30 * 24 * time.Hour)
	old := "wish-" + strings.Repeat("o", 26)
	b.developed(t, old, 8, 11)
	b.land(t, old, 11)
	b.changed[old] = landing.Add(-30 * 24 * time.Hour)

	l := from(t, 1)
	r := recording(t, f, b, l)
	if _, err := r.record(t.Context(), nil, &reviewv1.RecordHelpRequest{Commit: sha(12), Version: 1}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"worded:person wrote:denden landed:denden",
		"worded:agent wrote:denden landed:unknown",
		"worded:unknown wrote:denden wrote:agent landed:unknown",
		"worded:unknown wrote:unknown landed:unknown",
		"worded:unknown wrote:agent landed:unknown",
		"worded:unknown wrote:agent wrote:unknown landed:unknown",
		"worded:denden worded:person answered:unknown wrote:denden landed:unknown",
		"worded:unknown wrote:agent landed:unknown",
		"worded:unknown wrote:denden landed:unknown",
	}
	records := l.last(t)
	if len(records.Changes) != len(want) {
		t.Fatalf("records = %v", records)
	}
	for i, change := range records.Changes {
		if change.Number != int32(i+1) || summary(change) != want[i] {
			t.Errorf("pull request %d: %s", change.Number, summary(change))
		}
	}
	if slices.Contains(b.read, old) {
		t.Error("an old request was read")
	}
	if source := l.versions[1].Source.Revision; source != sha(12) || records.Through != sha(12) {
		t.Errorf("source %s, through %s", source, records.Through)
	}

	// A stop between storing and finishing: the next attempt answers the same.
	for range 2 {
		ref, err := r.store(t.Context(), sha(12), 1)
		if err != nil || ref.Version != 2 || len(l.versions) != 2 {
			t.Fatalf("again: %v, %v", ref, err)
		}
	}
	// Another task that was to go on from the same version is overtaken, and
	// nothing is wrong.
	if _, err := r.record(t.Context(), nil, &reviewv1.RecordHelpRequest{Commit: sha(11), Version: 1}); err != nil || len(l.versions) != 2 {
		t.Errorf("overtaken: %v, %d versions", err, len(l.versions))
	}
	// A version that is not there yet is no place to go on from.
	var refused *work.Failure
	if _, err := r.record(t.Context(), nil, &reviewv1.RecordHelpRequest{Commit: sha(11), Version: 9}); !errors.As(err, &refused) {
		t.Errorf("from a version that is not there: %v", err)
	}
}

func TestNothingNewIsNeitherAskedForNorStored(t *testing.T) {
	t.Parallel()
	f, b := newForge(), newBoard()
	f.add(2, 1)
	l := from(t, 2)
	r := recording(t, f, b, l)
	if err := requestHelp(t.Context(), l, b, r.hub); err != nil || len(b.submitted) != 0 {
		t.Fatalf("submitted %v, %v", b.submitted, err)
	}
	for _, pin := range []string{sha(2), sha(1)} {
		if ref, err := r.store(t.Context(), pin, 1); err != nil || ref.Version != 1 || len(l.versions) != 1 {
			t.Fatalf("%v, %v", ref, err)
		}
	}
	f.add(3, 2)
	if err := requestHelp(t.Context(), l, b, r.hub); err != nil || !slices.Equal(b.submitted, []string{"help-" + sha(3) + "-1"}) {
		t.Fatalf("submitted %v, %v", b.submitted, err)
	}
}

func TestTheFirstRecordStartsAtTheNewestCommit(t *testing.T) {
	t.Parallel()
	f, b := newForge(), newBoard()
	f.add(2, 1)
	f.pull(2)
	f.add(3, 1)
	f.add(4, 2, 3)
	f.pull(3)
	l := from(t, 0)
	if _, err := recording(t, f, b, l).store(t.Context(), sha(4), 0); err != nil {
		t.Fatal(err)
	}
	// The one merged by the newest commit, and not the one before it.
	if changes := l.last(t).Changes; len(changes) != 1 || changes[0].Number != 2 {
		t.Errorf("changes = %v", changes)
	}
}

func TestTheFirstRecordBeginsAfterTheStart(t *testing.T) {
	t.Parallel()
	f := newForge()
	for n := 2; n <= 4; n++ {
		f.add(n, n-1)
		f.pull(n)
	}
	l := from(t, 0)
	r := recording(t, f, newBoard(), l)
	r.start = sha(2)
	if _, err := r.store(t.Context(), sha(4), 0); err != nil {
		t.Fatal(err)
	}
	// Those after it, and not the one that landed with it.
	if changes := l.last(t).Changes; len(changes) != 2 || changes[0].Number != 2 || changes[1].Number != 3 {
		t.Errorf("changes = %v", changes)
	}
}

func TestTheFirstRecordOfACommitWithoutParents(t *testing.T) {
	t.Parallel()
	f := newForge()
	f.add(1)
	f.pull(1)
	l := from(t, 0)
	if _, err := recording(t, f, newBoard(), l).store(t.Context(), sha(1), 0); err != nil {
		t.Fatal(err)
	}
	if changes := l.last(t).Changes; len(changes) != 1 {
		t.Errorf("changes = %v", changes)
	}
}

func TestEveryCommitOfAMergedBranchIsAskedAbout(t *testing.T) {
	t.Parallel()
	f := newForge()
	f.add(2, 1)
	f.add(3, 2)
	f.add(4, 1, 3)
	// One pull request holds only the first commit of another's branch.
	f.pull(2)
	f.pull(2, 3).MergeCommit = sha(4)
	l := from(t, 1)
	if _, err := recording(t, f, newBoard(), l).store(t.Context(), sha(4), 1); err != nil {
		t.Fatal(err)
	}
	changes := l.last(t).Changes
	if len(changes) != 2 || changes[0].Commit != sha(2) || changes[1].Commit != sha(4) {
		t.Errorf("changes = %v", changes)
	}
}

func TestAPullRequestLongerThanGitHubListsIsReadWhole(t *testing.T) {
	t.Parallel()
	f := newForge()
	var commits []int
	for n := 2; n <= 261; n++ {
		f.add(n, n-1)
		commits = append(commits, n)
	}
	// Merged, so that all of it comes with one commit of main.
	f.add(262, 1, 261)
	pull := f.pull(commits...)
	pull.Base.SHA, pull.MergeCommit = sha(1), sha(262)
	l := from(t, 1)
	r := recording(t, f, newBoard(), l)
	if _, err := r.store(t.Context(), sha(262), 1); err != nil {
		t.Fatal(err)
	}
	// Each commit, the wording and the landing.
	if changes := l.last(t).Changes; len(changes) != 1 || len(changes[0].Helps) != len(commits)+2 {
		t.Errorf("changes = %d", len(changes))
	}
	f.fail = "/compare/" + sha(1) + "..." + sha(261)
	if _, err := r.hub.PullCommits(t.Context(), *pull); err == nil {
		t.Error("a list that may be cut short was taken as whole")
	}
}

func TestWhatCameLaterOrElsewhereDoesNotCount(t *testing.T) {
	t.Parallel()
	f, b := newForge(), newBoard()
	f.add(2, 1)
	f.pull(2)
	b.developed(t, wishA, 1, 2)
	b.landIn(t, "someone/else", wishA, 2)
	// Made long after the landing.
	late := "wish-" + strings.Repeat("l", 26)
	b.developed(t, late, 1, 2)
	b.land(t, late, 2)
	b.changed[late] = landing.Add(30 * 24 * time.Hour)
	l := from(t, 1)
	if _, err := recording(t, f, b, l).store(t.Context(), sha(2), 1); err != nil {
		t.Fatal(err)
	}
	want := "worded:person wrote:denden landed:unknown"
	if changes := l.last(t).Changes; len(changes) != 1 || summary(changes[0]) != want {
		t.Errorf("changes = %v", changes)
	}
	if slices.Contains(b.read, late) {
		t.Error("a later request was read")
	}
}

func TestOneTaskRecordsAtMostFiftyCommits(t *testing.T) {
	t.Parallel()
	f, b := newForge(), newBoard()
	for n := 2; n <= 161; n++ {
		f.add(n, n-1)
	}
	f.pull(2)
	f.pull(161)
	// More requests than are listed at first.
	for i := range requestPage + 1 {
		name := fmt.Sprintf("drift-%d", i)
		b.trees[name], b.changed[name] = []*taskv1.Task{{Id: name, Contract: developContract}}, landing
	}
	l := from(t, 1)
	r := recording(t, f, b, l)
	for version, through := range []int{51, 101, 151, 161} {
		if _, err := r.store(t.Context(), sha(161), int32(version+1)); err != nil {
			t.Fatal(err)
		}
		if got := l.last(t).Through; got != sha(through) {
			t.Fatalf("through %s, want %s", got, sha(through))
		}
	}
	if len(b.read) != 2*(requestPage+1) {
		t.Errorf("read %d trees", len(b.read))
	}
}

func TestABatchEndsWhereItContainsWhatWasRecorded(t *testing.T) {
	t.Parallel()
	f := newForge()
	// Main was at 2. A branch of 60 commits from before that merged it and
	// became main, so that its own commits are main's first parents.
	f.add(2, 1)
	f.pull(2)
	f.add(3, 1)
	for n := 4; n <= 62; n++ {
		f.add(n, n-1)
	}
	f.add(63, 62, 2)
	f.add(64, 63)
	f.pull(64)
	l := from(t, 2)
	r := recording(t, f, newBoard(), l)
	for version, through := range []int{63, 64} {
		if _, err := r.store(t.Context(), sha(64), int32(version+1)); err != nil {
			t.Fatal(err)
		}
		records := l.last(t)
		if records.Through != sha(through) {
			t.Fatalf("through %s, want %s", records.Through, sha(through))
		}
		for _, change := range records.Changes {
			if change.Number == 1 {
				t.Error("what was recorded came again")
			}
		}
	}
}

func TestALandingCountsForItsOwnPullRequest(t *testing.T) {
	t.Parallel()
	f, b := newForge(), newBoard()
	f.add(2, 1)
	f.pull(2)
	f.pull(2)
	b.developed(t, wishA, 1, 2)
	b.land(t, wishA, 2)
	l := from(t, 1)
	if _, err := recording(t, f, b, l).store(t.Context(), sha(2), 1); err != nil {
		t.Fatal(err)
	}
	changes := l.last(t).Changes
	if len(changes) != 2 || !strings.HasSuffix(summary(changes[0]), "landed:denden") || !strings.HasSuffix(summary(changes[1]), "landed:unknown") {
		t.Errorf("changes = %v", changes)
	}
}

func TestOnlyALineThatNamesAModelIsAnAgents(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]bool{
		"Co-Authored-By: Claude Opus <noreply@anthropic.com>": true,
		"Co-Authored-By: Someone <someone@anthropic.com>":     false,
	} {
		if modelLine.MatchString("A change\n\n"+line) != want {
			t.Errorf("%s: want %v", line, want)
		}
	}
}

func TestALandingThatHasNotEndedIsWaitedFor(t *testing.T) {
	t.Parallel()
	f, b := newForge(), newBoard()
	f.add(2, 1)
	f.pull(2)
	b.developed(t, wishA, 1, 2)
	input, err := anypb.New(&changev1.LandChangeRequest{PullRequest: &changev1.PullRequest{
		Number: 1, Head: &changev1.Head{Repository: &changev1.Repository{Name: repository}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	b.trees[wishA] = append(b.trees[wishA], &taskv1.Task{Contract: landContract, Input: input})
	l := from(t, 1)
	r := recording(t, f, b, l)
	in := &reviewv1.RecordHelpRequest{Commit: sha(2), Version: 1}
	wait := func() {
		t.Helper()
		var later *work.Postponement
		if _, err := r.record(t.Context(), nil, in); !errors.As(err, &later) || len(l.versions) != 1 {
			t.Fatalf("did not wait: %v", err)
		}
	}
	wait()
	// GitHub may also be slow to say that it merged.
	merged := f.pulls[0].Merged
	f.pulls[0].Merged, f.pulls[0].State = time.Time{}, "open"
	wait()
	f.pulls[0].Merged = merged
	b.trees[wishA] = b.trees[wishA][:3]
	b.land(t, wishA, 2)
	if _, err := r.record(t.Context(), nil, in); err != nil || len(l.versions) != 2 {
		t.Fatal(err)
	}
}

func TestOnlyPullRequestsThatLandedAreRecorded(t *testing.T) {
	t.Parallel()
	f, b := newForge(), newBoard()
	f.add(2, 1)
	f.pull(2).Base.Ref = "other"
	f.pull(2).Merged = time.Time{}
	f.pull(2, 90)
	squashed := f.pull(2, 91)
	squashed.MergeCommit = sha(2)
	// A merged branch of two commits that no pull request holds.
	f.add(3, 1)
	f.add(4, 3)
	f.add(5, 2, 4)
	l := from(t, 1)
	if _, err := recording(t, f, b, l).store(t.Context(), sha(5), 1); err != nil {
		t.Fatal(err)
	}
	if changes := l.last(t).Changes; len(changes) != 1 || changes[0].Number != 4 || changes[0].Commit != sha(2) {
		t.Errorf("changes = %v", changes)
	}
}

func TestAWordingThatCannotBeKnownStaysUnknown(t *testing.T) {
	t.Parallel()
	f := newForge()
	r := recording(t, f, newBoard(), from(t, 0))
	f.comments["2"] = github.Comment{Body: "Generated by [Claude Code]", Created: landing, Updated: landing.Add(time.Hour)}
	for _, name := range []string{"by-hand", "ask-1", "ask-2"} {
		helps, err := r.worded(t.Context(), name)
		if err != nil || len(helps) != 1 || helps[0].Actor != reviewv1.HelpActor_HELP_ACTOR_UNKNOWN {
			t.Errorf("%s: %v, %v", name, helps, err)
		}
	}
}

func TestAFailureLeavesTheRecordAsItWas(t *testing.T) {
	t.Parallel()
	f, b := newForge(), newBoard()
	f.add(2, 1)
	f.add(3, 2)
	f.pull(3)
	b.developed(t, "ask-5", 1, 3)
	l := from(t, 1)
	r := recording(t, f, b, l)
	fails := func(what string, want error, pin string, version int32) {
		t.Helper()
		if _, err := r.store(t.Context(), pin, version); !errors.Is(err, want) || len(l.versions) != 1 {
			t.Errorf("%s: %v", what, err)
		}
	}
	for _, path := range []string{"/compare/" + sha(3), "/compare/" + sha(1) + "..." + sha(3), "&page=1", "/commits/", "/pulls/1", "/issues/"} {
		f.fail = path
		fails(path, errUnavailable, sha(3), 1)
	}
	f.fail = ""
	// Its task shows nothing recent, so that the history is asked for.
	b.trees["ask-5"][0].SubmittedAt = timestamppb.New(landing.Add(-30 * 24 * time.Hour))
	for _, name := range []string{"list", "history", "tree"} {
		b.fail = name
		fails(name, errUnavailable, sha(3), 1)
	}
	b.fail = ""
	f.short = true
	fails("a range that is not shown whole", errUnavailable, sha(3), 1)
	f.short, f.hidden = false, true
	fails("an empty range", errUnavailable, sha(3), 1)
	f.hidden, l.failPut = false, true
	fails("no write", errUnavailable, sha(3), 1)
	l.failPut, l.failRead = false, 0
	fails("no read", errUnavailable, sha(3), 1)
	l.failRead = -1
	fails("a bad pin", errConflict, "main", 1)
	fails("a version that is not there", errConflict, sha(3), 2)
	f.parents[50] = []int{1}
	fails("a pin that is not on main", errConflict, sha(50), 1)
	rewritten := from(t, 50)
	r.items = rewritten
	if _, err := r.store(t.Context(), sha(3), 1); !errors.Is(err, errConflict) {
		t.Errorf("a record off main: %v", err)
	}
	r.items = l
	l.versions[0].Value = nil
	fails("another value", errConflict, sha(3), 1)

	// The first record.
	r.items, f.fail = from(t, 0), "/commits/"
	if _, err := r.store(t.Context(), sha(3), 0); !errors.Is(err, errUnavailable) {
		t.Errorf("first: %v", err)
	}
	f.fail, r.items = "/compare/", from(t, 1)
	var later *work.Postponement
	if _, err := r.record(t.Context(), nil, &reviewv1.RecordHelpRequest{Commit: sha(3), Version: 1}); !errors.As(err, &later) {
		t.Errorf("record: %v", err)
	}

	// Nothing waits for a refusal to pass.
	refused := from(t, 1)
	refused.refusePut = true
	f.fail, r.items = "", refused
	var ended *work.Failure
	if _, err := r.record(t.Context(), nil, &reviewv1.RecordHelpRequest{Commit: sha(3), Version: 1}); !errors.As(err, &ended) || ended.Reason != taskv1.Reason_REASON_NOT_PERMITTED {
		t.Errorf("refused: %v", err)
	}
}

func TestRequestsOfOtherKindsAreNotAskedAbout(t *testing.T) {
	t.Parallel()
	f := newForge()
	f.add(2, 1)
	f.pull(2)
	recorded := func(others int) (*board, *reviewv1.HelpRecords) {
		t.Helper()
		b, l := newBoard(), from(t, 1)
		b.developed(t, wishA, 1, 2)
		b.land(t, wishA, 2)
		for i := range others {
			name := fmt.Sprintf("drift-%d", i)
			b.trees[name] = []*taskv1.Task{{Id: name, Contract: ReconcileDocuments.Name}}
			b.changed[name] = landing
		}
		if _, err := recording(t, f, b, l).store(t.Context(), sha(2), 1); err != nil {
			t.Fatal(err)
		}
		return b, l.last(t)
	}
	_, alone := recorded(0)
	b, among := recorded(3 * requestPage)
	if !slices.Equal(b.read, []string{wishA}) || len(b.histories) != 0 {
		t.Errorf("read %v, histories %v", b.read, b.histories)
	}
	if !proto.Equal(alone, among) || summary(among.Changes[0]) != "worded:person wrote:denden landed:denden" {
		t.Errorf("alone %v, among others %v", alone, among)
	}
}

func TestOldRequestsOfOtherKindsEndTheList(t *testing.T) {
	t.Parallel()
	f, b := newForge(), newBoard()
	f.add(2, 1)
	f.pull(2)
	b.developed(t, wishA, 1, 2)
	for i := range 3 * requestPage {
		name := fmt.Sprintf("drift-%d", i)
		b.trees[name] = []*taskv1.Task{{Id: name, Contract: ReconcileDocuments.Name}}
		b.changed[name] = landing.Add(-30 * 24 * time.Hour)
	}
	l := from(t, 1)
	r := recording(t, f, b, l)
	b.fail = "history"
	if _, err := r.store(t.Context(), sha(2), 1); !errors.Is(err, errUnavailable) || len(l.versions) != 1 {
		t.Fatalf("no history: %v", err)
	}
	b.fail, b.read, b.histories = "", nil, nil
	if _, err := r.store(t.Context(), sha(2), 1); err != nil {
		t.Fatal(err)
	}
	// Only the end of the first page is asked about, so no longer list was read.
	if !slices.Equal(b.read, []string{wishA}) || len(b.histories) != 1 {
		t.Errorf("read %v, histories %v", b.read, b.histories)
	}
}

func TestTheHistoryIsAskedOnlyWhereTheTasksDoNotTell(t *testing.T) {
	t.Parallel()
	f := newForge()
	f.add(2, 1)
	f.pull(2)
	long := timestamppb.New(landing.Add(-30 * 24 * time.Hour))
	for _, shown := range []bool{true, false} {
		b, l := newBoard(), from(t, 1)
		b.developed(t, wishA, 1, 2)
		b.trees[wishA][0].SubmittedAt = long
		var want []string
		if shown {
			b.trees[wishA][0].Attempts = []*taskv1.Attempt{{StartedAt: long, EndedAt: timestamppb.New(landing)}}
		} else {
			want = []string{wishA}
		}
		if _, err := recording(t, f, b, l).store(t.Context(), sha(2), 1); err != nil {
			t.Fatal(err)
		}
		if got := summary(l.last(t).Changes[0]); !slices.Equal(b.histories, want) || got != "worded:person wrote:denden landed:unknown" {
			t.Errorf("shown %v: histories %v, %s", shown, b.histories, got)
		}
	}

	// Recent enough to be read, but the tasks do not show that it counts for the
	// later of two landings.
	f.add(3, 2)
	f.pull(3).Merged = landing.Add(7 * 24 * time.Hour)
	b, l := newBoard(), from(t, 1)
	b.developed(t, wishA, 1, 2)
	b.trees[wishA][0].SubmittedAt = timestamppb.New(landing.Add(-10 * 24 * time.Hour))
	r := recording(t, f, b, l)
	b.fail = "history"
	if _, err := r.store(t.Context(), sha(3), 1); !errors.Is(err, errUnavailable) || len(l.versions) != 1 {
		t.Fatalf("no history: %v", err)
	}
	b.fail, b.histories = "", nil
	if _, err := r.store(t.Context(), sha(3), 1); err != nil || !slices.Equal(b.histories, []string{wishA}) {
		t.Errorf("histories %v, %v", b.histories, err)
	}
}

func TestUsedUpTimeIsNotToldAsMissingAccess(t *testing.T) {
	t.Parallel()
	f := newForge()
	f.add(2, 1)
	r := recording(t, f, newBoard(), from(t, 1))
	waits := func(ctx context.Context) string {
		t.Helper()
		var later *work.Postponement
		if _, err := r.record(ctx, nil, &reviewv1.RecordHelpRequest{Commit: sha(2), Version: 1}); !errors.As(err, &later) {
			t.Fatalf("did not wait: %v", err)
		}
		return later.WaitingFor
	}
	over, cancel := context.WithDeadline(t.Context(), time.Unix(0, 0))
	defer cancel()
	if got := waits(over); got != "another attempt, because this one used up its time" {
		t.Errorf("out of time: %q", got)
	}
	f.fail = "/compare/"
	if got := waits(t.Context()); got != "access to GitHub, tasks and project knowledge" {
		t.Errorf("a failed call: %q", got)
	}
}

func TestAFailedLookIsRepeated(t *testing.T) {
	t.Parallel()
	f, b := newForge(), newBoard()
	f.add(2, 1)
	l := from(t, 1)
	hub := client(t, f)
	Recorder(l, b, hub, slog.New(slog.DiscardHandler))
	f.fail = "/git/"
	if err := requestHelp(t.Context(), l, b, hub); !errors.Is(err, errUnavailable) {
		t.Errorf("no main: %v", err)
	}
	f.fail, b.fail = "", "submit"
	if err := requestHelp(t.Context(), l, b, hub); !errors.Is(err, errUnavailable) {
		t.Errorf("no submit: %v", err)
	}

	// The watch says so, and goes on. Here the record cannot be read.
	b.fail = ""
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	out := &stopOnLog{stop: cancel}
	other, err := anypb.New(Definition())
	if err != nil {
		t.Fatal(err)
	}
	docs := &answers{latest: &knowledgev1.Version{
		Ref: &knowledgev1.Ref{Item: documents, Version: 1}, Value: other, Source: &knowledgev1.Source{},
	}}
	Watch(ctx, docs, b, hub, slog.New(slog.NewTextHandler(out, nil)))
	if got := out.String(); !strings.Contains(got, "paused") || strings.Contains(got, "private") {
		t.Errorf("log = %q", got)
	}
}

func TestWhatDendenChoseItWordedItself(t *testing.T) {
	t.Parallel()
	const name = "next-2026123020-change"
	helps, err := recorder{}.worded(t.Context(), name)
	if err != nil || len(helps) != 1 || helps[0].Kind != reviewv1.HelpKind_HELP_KIND_WORDED_REQUEST || helps[0].Actor != reviewv1.HelpActor_HELP_ACTOR_DENDEN || helps[0].Task != name {
		t.Errorf("got %v, %v", helps, err)
	}
	if got := madeName(name); got != name {
		t.Errorf("it is called %q", got)
	}
}
