package upkeep

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	upkeepv1 "github.com/davecarr1024/denden/gen/denden/upkeep/v1"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

// history is the record of one task.
type history struct {
	taskv1connect.TaskServiceClient
	attempts []*taskv1.Attempt
	err      error
}

func (h history) Get(context.Context, *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	return connect.NewResponse(&taskv1.GetResponse{Task: &taskv1.Task{Attempts: h.attempts}}), h.err
}

// The test sets PATH, so it runs while no other test does.
func TestGatheringWaitsForARepositoryForADay(t *testing.T) {
	programs := t.TempDir()
	// A git whose every fetch loses the connection.
	script := "#!/bin/sh\ncase \"$*\" in *\" fetch \"*) echo 'fatal: early EOF' >&2; exit 1;; esac\n"
	if err := os.WriteFile(filepath.Join(programs, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", programs+string(os.PathListSeparator)+os.Getenv("PATH"))

	attempt := func(state taskv1.AttemptState, why string, ago time.Duration) *taskv1.Attempt {
		return &taskv1.Attempt{State: state, Explanation: why, EndedAt: timestamppb.New(time.Now().Add(-ago))}
	}
	const (
		postponed = taskv1.AttemptState_ATTEMPT_STATE_POSTPONED
		active    = taskv1.AttemptState_ATTEMPT_STATE_ACTIVE
		broken    = taskv1.AttemptState_ATTEMPT_STATE_FAILED
	)
	long := attempt(postponed, answering, 25*time.Hour)
	for test, c := range map[string]struct {
		record history
		waits  bool
	}{
		"the first time":     {history{}, true},
		"for an hour":        {history{attempts: []*taskv1.Attempt{attempt(postponed, answering, time.Hour), attempt(active, "", 0)}}, true},
		"for a day":          {history{attempts: []*taskv1.Attempt{long, attempt(broken, "", time.Hour), attempt(active, "", 0)}}, false},
		"after another wait": {history{attempts: []*taskv1.Attempt{long, attempt(postponed, "room", time.Hour)}}, true},
		"with no record":     {history{err: errors.New("away")}, false},
	} {
		r := Repositories{Local: t.TempDir(), Tasks: c.record}
		commit := strings.Repeat("a", 40)
		_, err := r.gatherPieces(t.Context(), &work.Task{ID: "t"}, &upkeepv1.GatherPiecesRequest{Repository: "owner/project", Commit: commit})
		var later *work.Postponement
		if waits := errors.As(err, &later); waits != c.waits || !waits && !errors.Is(err, workspace.ErrUnreachable) {
			t.Errorf("%s: got %v", test, err)
		}
	}
}
