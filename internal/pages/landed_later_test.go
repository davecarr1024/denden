package pages_test

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/propose"
)

const (
	onMain        = "0123456789abcdef"
	leftForSeven  = "Left for a person to land: pull request #7."
	landedOfSeven = leftForSeven + " Later the change landed as 0123456789ab."
)

// openedSeven is a request that ended with pull request 7, which landed as the
// commit, or by itself without one.
func openedSeven(t *testing.T, commit string) *taskv1.Task {
	t.Helper()
	task := returned(t, &changev1.Developed{
		End:     &changev1.Developed_PullRequest{PullRequest: &changev1.PullRequest{Number: 7}},
		Landing: &changev1.Landing{Commit: commit},
	})
	// The map shows a request that ended a moment ago.
	task.Attempts = []*taskv1.Attempt{{State: taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED, EndedAt: timestamppb.New(noon)}}
	return task
}

// namingChange is a change of the record that names a request.
func namingChange(number int32, commit, request string, by reviewv1.HelpActor) *reviewv1.LandedChange {
	change := landedChange(number, noon, wording(byPerson, request), landing(by))
	change.Commit = commit
	return change
}

// viewing serves the pages over one request, and returns what a path says to
// someone of how that went.
func viewing(t *testing.T, task *taskv1.Task, knowledge knowledgev1connect.KnowledgeServiceClient) func(login, path string) string {
	t.Helper()
	tasks := []*taskv1.Task{task}
	api := around(changing{tree: tasks, ended: tasks})
	api.Knowledge = authority.ReadKnowledge{KnowledgeServiceClient: knowledge}
	handler := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(api, "denden", "", nil))
	return func(login, path string) string {
		t.Helper()
		request, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody), httptest.NewRecorder()
		request.Header.Set("Tailscale-User-Login", login)
		handler.ServeHTTP(answer, request)
		if answer.Code != http.StatusOK {
			t.Fatalf("%s: status = %d:\n%s", path, answer.Code, answer.Body)
		}
		_, said, _ := strings.Cut(answer.Body.String(), `<p class="result">`)
		said, _, _ = strings.Cut(said, "</p>")
		return html.UnescapeString(said)
	}
}

func TestARequestSaysWhetherItsChangeLandedLater(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		landedItself string
		changes      []*reviewv1.LandedChange // Without any there is no record.
		want         string
	}{
		"landed later":     {"", []*reviewv1.LandedChange{namingChange(7, onMain, "job", byUnknown)}, landedOfSeven},
		"by Denden":        {"", []*reviewv1.LandedChange{namingChange(7, onMain, "job", byDenden)}, strings.TrimSuffix(landedOfSeven, ".") + ", by Denden."},
		"landed by itself": {onMain, []*reviewv1.LandedChange{namingChange(7, onMain, "job", byDenden)}, "Landed as 0123456789ab."},
		"another request":  {"", []*reviewv1.LandedChange{namingChange(7, onMain, "other", byDenden)}, leftForSeven},
		"another pull":     {"", []*reviewv1.LandedChange{namingChange(8, onMain, "job", byDenden)}, leftForSeven},
		"no commit":        {"", []*reviewv1.LandedChange{namingChange(7, "", "job", byDenden)}, leftForSeven},
		"no record":        {"", nil, leftForSeven},
	} {
		knowledge := &ledger{}
		if test.changes != nil {
			knowledge.versions = []*anypb.Any{helpVersion(t, test.changes...)}
		}
		read := viewing(t, openedSeven(t, test.landedItself), knowledge)
		read("ann", "/bootstrap") // The server now keeps the record.
		for _, path := range []string{"/task?id=job", "/world?id=job"} {
			if got := read("ann", path); got != test.want {
				t.Errorf("%s: %s says %q, want %q", name, path, got, test.want)
			}
		}
	}
}

func TestAReaderIsNotToldWhereAChangeLanded(t *testing.T) {
	t.Parallel()
	knowledge := &ledger{versions: []*anypb.Any{helpVersion(t, namingChange(7, onMain, "job", byDenden))}}
	read := viewing(t, openedSeven(t, ""), knowledge)
	for _, path := range []string{"/task?id=job", "/world?id=job"} {
		if got := read("eve", path); got != leftForSeven || len(knowledge.read) > 0 {
			t.Errorf("%s says %q and had the versions %v read", path, got, knowledge.read)
		}
	}
	read("ann", "/bootstrap")
	for _, path := range []string{"/task?id=job", "/world?id=job"} {
		if got := read("eve", path); got != leftForSeven {
			t.Errorf("%s says %q of what is kept", path, got)
		}
	}
}

func TestTheMapDoesNotWaitForTheRecordAndReadsItOnce(t *testing.T) {
	t.Parallel()
	knowledge := stuck{&ledger{versions: []*anypb.Any{helpVersion(t, namingChange(7, onMain, "job", byUnknown))}},
		make(chan struct{}), make(chan struct{})}
	read := viewing(t, openedSeven(t, ""), knowledge)
	const path = "/world?id=job"
	if got := read("ann", path); got != leftForSeven {
		t.Errorf("before the record is read, the map says %q", got)
	}
	<-knowledge.reading
	if got := read("ann", path); got != leftForSeven {
		t.Errorf("while the record is read, the map says %q", got)
	}
	close(knowledge.release)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	for read("ann", path) != landedOfSeven {
		if ctx.Err() != nil {
			t.Fatal("the map never says that the change landed")
		}
		runtime.Gosched()
	}
	read("ann", path)
	if !slices.Equal(knowledge.read, []int32{1}) {
		t.Errorf("the versions read are %v, want the one, once", knowledge.read)
	}
}

func TestADamagedProposalIsNotToldAsRefused(t *testing.T) {
	t.Parallel()
	damaged := &taskv1.Task{Id: "job", Contract: propose.Propose.Name, State: taskv1.State_STATE_SUCCEEDED,
		Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: &anypb.Any{
			TypeUrl: "type.googleapis.com/denden.proposal.v1.Decided", Value: []byte{0xff}}}}}
	if got, want := saidOfTheEnd([]*taskv1.Task{damaged}), "It succeeded. What came of it is not known."; got != want {
		t.Errorf("the page says %q, want %q", got, want)
	}
}
