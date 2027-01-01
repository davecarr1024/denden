package project

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/knowledge"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/knowledgetest"
	"github.com/davecarr1024/denden/internal/work"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
)

// RecoverForReview gives the external test a restored scheduler and its Knowledge.
func RecoverForReview(t *testing.T, review func(context.Context, *scheduler.Service, *knowledge.Service, string, string, string, string)) {
	const head = "769c4d40fb52e6f370acf7aa6d77b6d22ba80848"
	const pin = "21e7cfd10ac0aeef11e28aa7777737b0cb50a3ba"
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	run := func(input []byte, name string, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Stdin = bytes.NewReader(input)
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(name, err)
		}
		return out
	}
	hub := githubtest.New(t, nil)
	local := filepath.Join(hub.Repositories, githubtest.Name)
	root := os.Getenv("DENDEN_CHECKOUT")
	run(nil, "git", "-C", local, "fetch", "--quiet", root, head)
	run(nil, "git", "-C", local, "update-ref", "refs/heads/main", pin)
	hub.Base = pin
	db := os.Getenv("DENDEN_DB_CONTAINER")
	log := slog.New(slog.DiscardHandler)
	opts := scheduler.Options{Lease: 10 * time.Second, Human: func(string) bool { return false }}
	src := dbtest.New(t)
	items := knowledge.NewService(src, log)
	tasks := scheduler.NewService(src, log, opts)
	rule := Composition(repository)
	if err := observe(ctx, items, tasks, hub.Client(), rule); err != nil {
		t.Fatal(err)
	}
	key := "docs-" + pin + "-0"
	process := func(key string, version int32) {
		t.Helper()
		worker := work.NewWorker("publisher", tasks, log, (reconciler{items, hub.Client(), log, hub.Repositories}).offer())
		worker.Poll = 20 * time.Millisecond
		wctx, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { defer close(done); worker.Run(wctx) }()
		h := work.Handle[*reviewv1.ReconcileDocumentsResponse]{ID: key}
		result, err := work.Await(ctx, work.Client{Tasks: tasks}, h)
		stop()
		<-done
		if err != nil || result.GetRef().GetVersion() != version {
			t.Fatalf("sync %v %v", result, err)
		}
	}
	process(key, 1)
	initial := knowledgetest.In(t, items)
	docs := initial.Get(documents, 1)
	invariant := initial.Get(rule.Item, 1)
	before, err := tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: key}))
	if err != nil || len(before.Msg.Task.Attempts) != 1 {
		t.Fatal("initial task", err)
	}
	name := src.Config().ConnConfig.Database
	src.Close()
	dump := run(nil, "docker", "exec", db, "pg_dump", "-U", "postgres", "-Fc", name)
	dst := dbtest.Empty(t)
	run(dump, "docker", "exec", "-i", db, "pg_restore", "-U", "postgres", "-d", dst.Config().ConnConfig.Database, "--no-owner", "--exit-on-error", "--single-transaction")
	items = knowledge.NewService(dst, log)
	tasks = scheduler.NewService(dst, log, opts)
	restored := knowledgetest.In(t, items)
	edition := restored.Get(documents, 1)
	if !proto.Equal(docs, edition) || edition.Source.Revision != pin || !proto.Equal(invariant, restored.Get(rule.Item, 1)) {
		t.Fatal("restored knowledge does not match")
	}
	check := func(pin string, version int32) {
		t.Helper()
		edition := restored.Get(documents, version)
		if edition.Source.Revision != pin {
			t.Fatal("incorrect source")
		}
		files := &structpb.Struct{}
		if err := edition.Value.UnmarshalTo(files); err != nil {
			t.Fatal(err)
		}
		paths := run(nil, "git", "-C", root, "ls-tree", "-rz", "--name-only", pin)
		count := 0
		for _, p := range bytes.Split(paths, []byte{0}) {
			if !document.Match(p) {
				continue
			}
			want := run(nil, "git", "-C", root, "show", pin+":"+string(p))
			if files.Fields[string(p)] == nil || files.Fields[string(p)].GetStringValue() != string(want) {
				t.Fatalf("mismatch %s", p)
			}
			count++
		}
		if count != len(files.Fields) || count == 0 {
			t.Fatal("wrong document count")
		}
		t.Logf("edition %d: %d files match %s", version, count, pin)
	}
	check(pin, 1)
	if err := observe(ctx, items, tasks, hub.Client(), rule); err != nil {
		t.Fatal(err)
	}
	after, err := tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: key}))
	if err != nil || !proto.Equal(before.Msg.Task, after.Msg.Task) {
		t.Fatal("task history changed", err)
	}
	if _, err := tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: "docs-" + pin + "-1"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatal("unexpected repeat", err)
	}
	restored.ExpectVersions(documents, 1)
	restored.ExpectVersions(rule.Item, 1)
	t.Log("restored rule and task history without duplicate work")
	run(nil, "git", "-C", local, "update-ref", "refs/heads/main", head, pin)
	hub.Base = head
	if err := observe(ctx, items, tasks, hub.Client(), rule); err != nil {
		t.Fatal(err)
	}
	process("docs-"+head+"-1", 2)
	check(head, 2)
	if !proto.Equal(docs, restored.Get(documents, 1)) {
		t.Fatal("previous edition changed")
	}
	if err := observe(ctx, items, tasks, hub.Client(), rule); err != nil {
		t.Fatal(err)
	}
	if _, err := tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: "docs-" + head + "-2"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatal("unexpected repeat after update", err)
	}
	restored.ExpectVersions(documents, 2)
	restored.ExpectVersions(rule.Item, 1)

	// Use a local counterexample without changing the original repository.
	hub.Commit("internal/work/worker.go", string(run(nil, "git", "-C", local, "show", head+":internal/work/worker.go"))+"\n// This worker privately retries the whole workflow.\n")
	review(ctx, tasks, items, local, pin, head, hub.Base)
}
