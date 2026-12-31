//go:build integration

package findings_test

import (
	"encoding/base64"
	"os/exec"
	"testing"
	"time"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/planning/findings"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/passkeytest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/workspace"
)

// The words are those that internal/publish really gives, so that a change of them there
// does not make every wait for an approval a finding.
func TestAWaitForAnApprovalIsKnownByWhatThePublisherSays(t *testing.T) {
	t.Parallel()
	// A person lands every change, and a signed yes may cover only the documents, which are
	// the owner's to approve. So the publisher gives every kind of reason to wait.
	key := base64.StdEncoding.EncodeToString(passkeytest.New(t).Public())
	setting := `{"landing": {"by": "person"}, "owner": {"origin": "` + passkeytest.Origin + `", "keys": ["` + key + `"], "files": ["docs/"]},
		"approval": [{"effect": "it decides", "step": "owner", "files": ["docs/"]}]}`
	hub := githubtest.New(t, map[string]string{"docs/a.md": "a\n", ".denden/project.json": setting})
	office := worktest.Real(t, time.Minute)
	office.Worker("publisher", publish.Publisher{
		Hub: hub.Client(), Tasks: office.Tasks, Wait: 100 * time.Millisecond, LocalRepositories: hub.Repositories, Now: time.Now,
	}.Implementations()...).Start()

	files, err := workspace.Open(t.Context(), workspace.Source{
		Repository: githubtest.Name, Base: hub.Base, Head: hub.Base, LocalRepositories: hub.Repositories,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = files.Close() }()
	diff, err := files.Edit(t.Context(), func(string) *exec.Cmd {
		return exec.Command("sh", "-c", "echo b >> docs/a.md; mkdir cmd; echo x > cmd/x")
	}, workspace.Rules{Allow: func(workspace.Changed) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	patch := &changev1.Patch{
		Request: &changev1.ChangeRequest{Repository: &changev1.Repository{Name: githubtest.Name, Commit: hub.Base}, Text: "Say b"},
		Diff:    string(diff), Title: "Say b", Explanation: "It says b.",
	}
	got, err := worktest.Await(office, worktest.Ask(office, "assess", publish.AssessChange, &changev1.AssessChangeRequest{Patch: patch}))
	// That a person lands, what no yes may cover, and who has to approve each of two files.
	if err != nil || len(got.Reasons) != 4 {
		t.Fatalf("got %v, %v, want four reasons", got, err)
	}

	var ended []*taskv1.Task
	for _, id := range []string{"c", "b", "a"} {
		ended = append(ended, leftTask(t, id, &changev1.DevelopChangeRequest{}, leftNotLanded(got.Reasons...)))
	}
	if found := findings.LeftToOthers(ended); len(found) != 0 {
		t.Errorf("found %v in %q", found, got.Reasons)
	}
}
