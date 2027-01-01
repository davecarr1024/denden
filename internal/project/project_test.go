package project

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/knowledgetest"
	"github.com/davecarr1024/denden/internal/work"
)

// answers can lose either call, or have a concurrent writer win the race.
type answers struct {
	knowledgev1connect.KnowledgeServiceClient
	latest            *knowledgev1.Version
	put               *knowledgev1.PutVersionRequest
	readErr, writeErr error
}

func (a *answers) GetVersion(context.Context, *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	if a.readErr != nil {
		return nil, a.readErr
	}
	if a.latest == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no item"))
	}
	return connect.NewResponse(&knowledgev1.GetVersionResponse{Version: a.latest}), nil
}

func (a *answers) PutVersion(_ context.Context, req *connect.Request[knowledgev1.PutVersionRequest]) (*connect.Response[knowledgev1.PutVersionResponse], error) {
	a.put = req.Msg
	if a.writeErr != nil {
		return nil, a.writeErr
	}
	a.latest = &knowledgev1.Version{
		Ref:   &knowledgev1.Ref{Item: a.put.Item, Version: a.put.Replaces + 1},
		Value: a.put.Value, Source: a.put.Source,
	}
	return connect.NewResponse(&knowledgev1.PutVersionResponse{Ref: a.latest.Ref}), nil
}

type denied struct{}

func (denied) Token(context.Context) (string, error) { return "", errors.New("a private response") }

type stopOnLog struct {
	bytes.Buffer
	stop context.CancelFunc
}

func (l *stopOnLog) Write(p []byte) (int, error) {
	l.stop()
	return l.Buffer.Write(p)
}

func TestOnlyDendenIsWatchedAndAFailureKeepsItsDetails(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	log := slog.New(slog.DiscardHandler)
	other := github.Client{Repository: "elsewhere/denden"}
	Watch(ctx, nil, nil, other, log)
	hub := github.Client{Repository: "DaveCarr1024/Denden", Tokens: denied{}}
	a := &answers{}
	if err := observe(ctx, a, nil, hub); !errors.Is(err, errUnavailable) {
		t.Fatalf("failed read: %v", err)
	}
	if a.put != nil {
		t.Errorf("wrote %v without the documents", a.put)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	out := &stopOnLog{stop: cancel}
	Watch(ctx, a, nil, hub, slog.New(slog.NewTextHandler(out, nil)))
	if got := out.String(); !strings.Contains(got, "project sync paused") || strings.Contains(got, "private") {
		t.Errorf("log = %q", got)
	}
}

func publicFiles() map[string]string {
	return map[string]string{
		"AGENTS.md": "rules", "README.md": "read me", ".denden/project.json": `{"landing":{"by":"person"}}`,
		"docs/design.md": "design", "docs/roadmap.md": "plan", "docs/notes/change.md": "notes",
	}
}

func TestOneCompleteEditionFromMainAndNoOtherFiles(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	files := publicFiles()
	want := maps.Clone(files)
	files[".env"] = "not public"
	files[".denden/token"] = "not public"
	files["docs/private.txt"] = "not public"
	hub := githubtest.New(t, files)
	client := hub.Client()
	records := &answers{}
	var lines bytes.Buffer
	log := slog.New(slog.NewTextHandler(&lines, nil))
	sync := func() {
		t.Helper()
		if _, err := (reconciler{records, client, log, hub.Repositories}).reconcile(ctx, hub.Base); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	first := records.latest
	var docs structpb.Struct
	if err := first.Value.UnmarshalTo(&docs); err != nil {
		t.Fatal(err)
	}
	if first.Source.Revision != hub.Base || first.Ref.Item != documents || len(docs.Fields) != len(want) {
		t.Errorf("unexpected snapshot: %v", first)
	}
	for path, text := range want {
		if docs.Fields[path].GetStringValue() != text {
			t.Errorf("wrong contents for %s", path)
		}
	}
	records.put = nil
	sync()
	if records.put != nil {
		t.Fatal("repeated write")
	}
	hub.Commit("README.md", "new")
	sync()
	if records.put.Replaces != 1 || records.latest.Source.Revision != hub.Base || proto.Equal(first.Value, records.latest.Value) {
		t.Errorf("missing update: %v", records.put)
	}
	for _, line := range []string{"missing", "newer main", "recorded"} {
		if !strings.Contains(lines.String(), line) {
			t.Errorf("missing %s: %s", line, lines.String())
		}
	}
	// Even an edit that retains the exact Git source must survive a poll.
	records.latest.Value = knowledgetest.Text("manual edit")
	records.put = nil
	if _, err := (reconciler{records, client, log, hub.Repositories}).reconcile(ctx, hub.Base); !errors.Is(err, errConflict) || records.put != nil {
		t.Errorf("manual edit overwritten: %v", err)
	}
}

func TestNoPartialPublication(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(map[string]string){
		"missing":       func(f map[string]string) { delete(f, "AGENTS.md") },
		"credential":    func(f map[string]string) { f["README.md"] = "ghp_abcdefghijklmnopqrstuvwx" },
		"configuration": func(f map[string]string) { f[".denden/project.json"] = `{"password":"private"}` },
		"binary":        func(f map[string]string) { f["docs/file.md"] = "before\x00after" },
		"large":         func(f map[string]string) { f["docs/file.md"] = strings.Repeat("z", most) },
		"pattern":       func(f map[string]string) { f["docs/unsafe*.md"] = "ambiguous" },
		"collision":     func(f map[string]string) { f["Docs/other.md"] = "ambiguous" },
	} {
		t.Run(name, func(t *testing.T) {
			f := publicFiles()
			change(f)
			hub := githubtest.New(t, f)
			a := &answers{}
			if name == "collision" {
				a.latest = &knowledgev1.Version{Source: &knowledgev1.Source{Uri: origin, Revision: hub.Base}}
			}
			if _, err := (reconciler{a, hub.Client(), slog.New(slog.DiscardHandler), hub.Repositories}).reconcile(t.Context(), hub.Base); !errors.Is(err, errUnsafe) || a.put != nil {
				t.Errorf("unsafe update: %v", err)
			}
		})
	}
}

// What stands in this repository must make an edition too. Otherwise Den's pages
// go on with the last one, and only a failed task says so.
func TestTheDocumentsOfThisRepositoryFit(t *testing.T) {
	t.Parallel()
	const room = 32 << 10 // For what lands at the same time.
	root, err := os.OpenRoot("../..")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	files, size := map[string]string{}, 0
	add := func(name string) {
		text, err := root.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = string(text)
		if !document.MatchString(name) {
			return
		}
		size += len(text)
		if secret.Match(text) {
			t.Errorf("%s has a line that looks like a password or a key: %q", name, secret.Find(text))
		}
	}
	for _, name := range []string{"AGENTS.md", "README.md", ".denden/project.json"} {
		add(name)
	}
	err = fs.WalkDir(root.FS(), "docs", func(name string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			add(name)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if size > most-room {
		t.Errorf("the documents have %d bytes, and at most %d leave room for others. Move what Denden need not read to files that are not Markdown, or shorten", size, most-room)
	}
	hub := githubtest.New(t, files)
	if _, err := (reconciler{&answers{}, hub.Client(), slog.New(slog.DiscardHandler), hub.Repositories}).reconcile(t.Context(), hub.Base); err != nil {
		t.Errorf("Den would keep the last edition: %v", err)
	}
}

// beforeSecond intervenes between the initial read of main and the next call.
type beforeSecond struct {
	github.TokenSource
	count int
	act   func() error
}

func (s *beforeSecond) Token(ctx context.Context) (string, error) {
	s.count++
	if s.count == 2 {
		if err := s.act(); err != nil {
			return "", err
		}
	}
	return s.TokenSource.Token(ctx)
}

func TestRacesAndReadFailuresLeaveKnowledgeAlone(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, publicFiles())
	client := hub.Client()
	ctx := t.Context()
	log := slog.New(slog.DiscardHandler)
	run := func(a *answers, dir string, want error) {
		t.Helper()
		if _, err := (reconciler{a, client, log, dir}).reconcile(ctx, hub.Base); !errors.Is(err, want) || a.put != nil && a.writeErr == nil {
			t.Errorf("sync = %v, want %v and no successful write", err, want)
		}
	}
	run(&answers{readErr: errors.New("private")}, hub.Repositories, errUnavailable)
	run(&answers{}, t.TempDir(), errUnavailable)
	run(&answers{writeErr: connect.NewError(connect.CodeAborted, errors.New("race"))}, hub.Repositories, errConflict)
	run(&answers{writeErr: connect.NewError(connect.CodePermissionDenied, errors.New("not declared"))}, hub.Repositories, errRefused)
	first := hub.Base
	client.Tokens = &beforeSecond{TokenSource: client.Tokens, act: func() error {
		hub.Commit("AGENTS.md", "changed meanwhile")
		return nil
	}}
	run(&answers{}, hub.Repositories, errStale)
	old := &knowledgev1.Version{Source: &knowledgev1.Source{Uri: origin, Revision: "../../main"}}
	run(&answers{latest: old}, hub.Repositories, errConflict)
	old.Source.Revision = first
	client.Tokens = &beforeSecond{TokenSource: client.Tokens, act: func() error { return errors.New("private") }}
	run(&answers{}, hub.Repositories, errUnavailable)
	client.Tokens = &beforeSecond{TokenSource: client.Tokens, act: func() error { return errors.New("private") }}
	run(&answers{latest: old}, hub.Repositories, errUnavailable)
	// A proposed commit is never a valid source, even on top of main.
	old.Source.Revision = hub.Aside()
	run(&answers{latest: old}, hub.Repositories, errConflict)
}

// afterFirstRead models a worker completing between the two observer reads.
type afterFirstRead struct {
	*answers
	next *answers
}

func (a *afterFirstRead) GetVersion(ctx context.Context, req *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	first := a.answers
	a.answers = a.next
	return first.GetVersion(ctx, req)
}

type monitorTasks struct {
	taskv1connect.TaskServiceClient
	task              *taskv1.Task
	submitErr, getErr error
	submitted         *string
}

func (m monitorTasks) Submit(_ context.Context, req *connect.Request[taskv1.SubmitRequest]) (*connect.Response[taskv1.SubmitResponse], error) {
	if m.submitted != nil {
		*m.submitted = req.Msg.Key
	}
	return connect.NewResponse(&taskv1.SubmitResponse{Task: &taskv1.Task{Id: req.Msg.Key}}), m.submitErr
}
func (m monitorTasks) Get(context.Context, *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	return connect.NewResponse(&taskv1.GetResponse{Task: m.task}), m.getErr
}

func TestTheObserverNeverRunsAnAttempt(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	client := githubtest.New(t, publicFiles()).Client()
	private := errors.New("private response")
	if !errors.Is(readError(private), errUnavailable) {
		t.Error("failed read treated as an edited version")
	}
	if err := requestDocuments(ctx, &answers{readErr: private}, nil, ""); !errors.Is(err, errUnavailable) {
		t.Errorf("monitor read: %v", err)
	}
	for _, m := range []monitorTasks{{submitErr: private}, {getErr: private}} {
		if err := observe(ctx, &answers{}, m, client); !errors.Is(err, errUnavailable) {
			t.Errorf("unexpected error: %v", err)
		}
	}
	if err := observe(ctx, &answers{}, monitorTasks{}, client); err != nil {
		t.Fatal(err)
	}
}

func TestMissingDocumentsAfterASuccessAreReported(t *testing.T) {
	t.Parallel()
	head := strings.Repeat("a", 40)
	result, err := anypb.New(&reviewv1.ReconcileDocumentsResponse{Ref: &knowledgev1.Ref{Item: documents, Version: 1}})
	if err != nil {
		t.Fatal(err)
	}
	var key string
	m := monitorTasks{task: &taskv1.Task{Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: result}}}, submitted: &key}
	if err := requestDocuments(t.Context(), &answers{}, m, head); !errors.Is(err, errInconsistent) || key != "" {
		t.Errorf("unexpected task %q or missing consistency warning: %v", key, err)
	}
	complete := &answers{latest: &knowledgev1.Version{Ref: &knowledgev1.Ref{Item: documents, Version: 1}}}
	if err := requestDocuments(t.Context(), &afterFirstRead{&answers{}, complete}, m, head); err != nil || key != "" {
		t.Errorf("completion between reads: %q, %v", key, err)
	}
	failed := &answers{readErr: errors.New("connection lost")}
	if err := requestDocuments(t.Context(), &afterFirstRead{&answers{}, failed}, m, head); !errors.Is(err, errUnavailable) || key != "" {
		t.Errorf("failed second read: %q, %v", key, err)
	}
}

func TestThePublisherRejectsAProposedHeadAndPostponesAnOutage(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	hub := githubtest.New(t, publicFiles())
	log := slog.New(slog.DiscardHandler)
	r := reconciler{items: &answers{}, hub: hub.Client(), log: log, local: hub.Repositories}
	in := &reviewv1.ReconcileDocumentsRequest{Commit: hub.Aside()}
	_, err := r.record(ctx, nil, in)
	var failed *work.Failure
	if !errors.As(err, &failed) || failed.Reason != taskv1.Reason_REASON_NOT_PERMITTED {
		t.Errorf("proposed commit: %v", err)
	}
	if _, err := r.reconcile(ctx, "pull/1"); !errors.Is(err, errConflict) {
		t.Errorf("untrusted pin: %v", err)
	}
	r.local = ""
	if _, err := r.reconcile(ctx, hub.Base); !errors.Is(err, errConflict) {
		t.Errorf("foreign repository: %v", err)
	}
	r.hub = github.Client{Repository: repository, Tokens: denied{}}
	_, err = r.record(ctx, nil, in)
	var later *work.Postponement
	if !errors.As(err, &later) || later.Delay <= 0 {
		t.Errorf("outage: %v", err)
	}
}
