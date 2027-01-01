//go:build integration

package ask_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	upkeepv1 "github.com/davecarr1024/denden/gen/denden/upkeep/v1"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/upkeep"
	"github.com/davecarr1024/denden/internal/work"
)

// mainline answers for a main that is made up, on which every third commit merges the
// two before it, so that each first parent stands for three commits. Commits are known
// by their number, and the rest of GitHub is the usual fake.
type mainline struct {
	mu   sync.Mutex
	head int
	// fail says which call of a kind gets no answer, and calls counts them. The kinds
	// are "main", "commit" and "range".
	fail, calls map[string]int
}

func commitAt(n int) string { return fmt.Sprintf("%040x", n) }

func (m *mainline) RoundTrip(r *http.Request) (*http.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, one, isCommit := strings.Cut(r.URL.Path, "/commits/")
	_, two, isCompare := strings.Cut(r.URL.Path, "/compare/")
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	var kind string
	var answer any
	switch {
	case strings.HasSuffix(r.URL.Path, "/git/ref/heads/main"):
		kind, answer = "main", map[string]any{"object": map[string]string{"sha": commitAt(m.head)}}
	case isCommit:
		n, err := strconv.ParseInt(one, 16, 0)
		if err != nil {
			return nil, err
		}
		var parents []map[string]string
		if n%3 == 0 && n > 0 {
			parents = append(parents, map[string]string{"sha": commitAt(int(n) - 3)})
		}
		if n > 0 {
			parents = append(parents, map[string]string{"sha": commitAt(int(n) - 1)})
		}
		kind, answer = "commit", map[string]any{"sha": one, "parents": parents}
	case isCompare && page > 0:
		from, to, _ := strings.Cut(two, "...")
		base, baseErr := strconv.ParseInt(from, 16, 0)
		head, headErr := strconv.ParseInt(to, 16, 0)
		if err := errors.Join(baseErr, headErr); err != nil {
			return nil, err
		}
		commits := []map[string]string{}
		for n := int(base) + 1 + (page-1)*100; n <= min(int(head), int(base)+page*100); n++ {
			commits = append(commits, map[string]string{"sha": commitAt(n)})
		}
		kind, answer = "range", map[string]any{"total_commits": head - base, "commits": commits}
	default:
		return http.DefaultTransport.RoundTrip(r)
	}
	m.calls[kind]++
	if m.calls[kind] == m.fail[kind] {
		return nil, errors.New("no way there")
	}
	body, err := json.Marshal(answer)
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, err
}

func (m *mainline) move(head int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.head = head
}

func (m *mainline) count(kind string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls[kind]
}

// over gives a planner a made-up main at this commit.
func over(t *testing.T, daily, head int) (*planner, *mainline) {
	t.Helper()
	p, m := plan(t, daily), &mainline{head: head, calls: map[string]int{}}
	p.through = &http.Client{Transport: m}
	return p, m
}

// reviewed waits until there are so many reviews of what landed, each from the first
// commit of a pair to the second, the latest last. It also checks that no more follow.
func (p *planner) reviewed(ranges ...[2]int) (found []*taskv1.Task) {
	p.t.Helper()
	list := func() error {
		listed, err := p.real.Tasks.List(p.t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true, IdPrefix: "upkeep-"}))
		if err != nil {
			return err
		}
		found = listed.Msg.Tasks
		if len(found) != len(ranges) {
			return fmt.Errorf("there are %d; the log says %s", len(found), p.logs)
		}
		return nil
	}
	eventually.Within(p.t, 30*time.Second, fmt.Sprintf("%d reviews", len(ranges)), list)
	p.chosen(0)
	if err := list(); err != nil {
		p.t.Fatal(err)
	}
	slices.SortFunc(found, func(a, b *taskv1.Task) int { return strings.Compare(a.Id, b.Id) })
	for i, want := range ranges {
		asked := &upkeepv1.ReviewAlignmentRequest{}
		if err := found[i].Input.UnmarshalTo(asked); err != nil {
			p.t.Fatal(err)
		}
		if asked.Repository != githubtest.Name || asked.Base != commitAt(want[0]) || asked.Head != commitAt(want[1]) {
			p.t.Errorf("review %d is of %v, want %v", i+1, asked, want)
		}
	}
	return found
}

func TestTheFirstReviewBeginsFortyFirstParentsBack(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct{ head, base int }{
		// 40 first parents hold 120 commits here, and all of them are in it.
		"a long history":  {head: 300, base: 180},
		"a short history": {head: 30, base: 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p, m := over(t, 3, test.head)
			p.plans(p.hub.Base)
			task := p.reviewed([2]int{test.base, test.head})[0]
			if task.Contract != upkeep.ReviewAlignment.Name || task.CapMicrodollars != 3e6 || task.Origin.GetKind() != "denden" ||
				len(task.Id) != len("upkeep-2026123020") {
				t.Errorf("asked for %v", task)
			}
			// Within a day of one, GitHub is not asked about the next.
			asked := m.count("range")
			p.chosen(0)
			if now := m.count("range"); now != asked {
				t.Errorf("GitHub was asked for %d ranges, then %d", asked, now)
			}
		})
	}
}

func TestOnlyOneReviewIsStartedInADay(t *testing.T) {
	t.Parallel()
	p, m := over(t, 3, 300)
	p.plans(p.hub.Base)
	p.reviewed([2]int{180, 300})
	m.move(360)
	p.later(23 * time.Hour)
	p.reviewed([2]int{180, 300})
	p.later(2 * time.Hour)
	p.reviewed([2]int{180, 300}, [2]int{300, 360})
}

func TestAReviewWaitsUntilEnoughHasLanded(t *testing.T) {
	t.Parallel()
	p, m := over(t, 3, 300)
	p.plans(p.hub.Base)
	p.reviewed([2]int{180, 300})
	m.move(319)
	p.later(25 * time.Hour)
	p.reviewed([2]int{180, 300})
	m.move(320)
	p.reviewed([2]int{180, 300}, [2]int{300, 320})
}

func TestAReviewOfALongRangeIsOfItsLatestHundredCommits(t *testing.T) {
	t.Parallel()
	p, m := over(t, 3, 300)
	p.plans(p.hub.Base)
	p.reviewed([2]int{180, 300})
	m.move(450)
	p.later(25 * time.Hour)
	p.reviewed([2]int{180, 300}, [2]int{350, 450})
	p.logged(`"left_out":50`)
}

func TestTheReviewAfterAFailedOneBeginsAtItsHead(t *testing.T) {
	t.Parallel()
	p, m := over(t, 3, 300)
	p.work(work.Implement(upkeep.ReviewAlignment, "fake", "1", func(context.Context, *work.Task, *upkeepv1.ReviewAlignmentRequest) (work.Result[*upkeepv1.Alignment], error) {
		return work.Result[*upkeepv1.Alignment]{}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no"}
	}))
	p.plans(p.hub.Base)
	first := p.reviewed([2]int{180, 300})[0]
	eventually.Within(t, 30*time.Second, "the review to fail", func() error {
		found, err := p.real.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: first.Id}))
		if err == nil && found.Msg.Task.State != taskv1.State_STATE_FAILED {
			err = errors.New("not yet")
		}
		return err
	})
	m.move(330)
	p.later(25 * time.Hour)
	p.reviewed([2]int{180, 300}, [2]int{300, 330})
}

func TestNoReviewIsStartedWhereDendenMayStartNothing(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		daily     int
		committed bool
	}{
		"the project lets it start none": {daily: 0, committed: true},
		"the program knows no commit":    {daily: 3},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p, m := over(t, test.daily, 300)
			built := ""
			if test.committed {
				built = p.hub.Base
			}
			p.plans(built)
			p.reviewed()
			if m.count("commit") != 0 || m.count("range") != 0 {
				t.Errorf("GitHub was asked %v", m.calls)
			}
		})
	}
}

func TestADeskThatCannotFindOutWhatToReviewTriesAgain(t *testing.T) {
	t.Parallel()
	p, m := over(t, 3, 300)
	// The first look asks for main to plan and to check the pieces, and the second first to
	// plan, so the fourth call is a review's.
	m.fail = map[string]int{"main": 4, "commit": 1, "range": 1}
	p.tasks.lost.Store("List upkeep-", true)
	p.plans(p.hub.Base)
	p.reviewed([2]int{180, 300})
	for kind, failed := range m.fail {
		if m.count(kind) < failed {
			t.Errorf("GitHub was never asked for %s", kind)
		}
	}
}

// piecesChecked waits until there are so many checks of the pieces of the plan, each at one
// of these commits, the latest last. It also checks that no more follow.
func (p *planner) piecesChecked(commits ...int) (found []*taskv1.Task) {
	p.t.Helper()
	list := func() error {
		listed, err := p.real.Tasks.List(p.t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true, IdPrefix: "pieces-"}))
		if err != nil {
			return err
		}
		found = listed.Msg.Tasks
		if len(found) != len(commits) {
			return fmt.Errorf("there are %d; the log says %s", len(found), p.logs)
		}
		return nil
	}
	eventually.Within(p.t, 30*time.Second, fmt.Sprintf("%d checks of the pieces", len(commits)), list)
	p.chosen(0)
	if err := list(); err != nil {
		p.t.Fatal(err)
	}
	slices.SortFunc(found, func(a, b *taskv1.Task) int { return strings.Compare(a.Id, b.Id) })
	for i, want := range commits {
		asked := &upkeepv1.CheckPiecesRequest{}
		if err := found[i].Input.UnmarshalTo(asked); err != nil {
			p.t.Fatal(err)
		}
		if asked.Repository != githubtest.Name || asked.Commit != commitAt(want) {
			p.t.Errorf("check %d is of %v, want %v", i+1, asked, want)
		}
	}
	return found
}

// judges has a worker answer each check of the pieces, or fail it.
func (p *planner) judges(fails bool) {
	p.work(work.Implement(upkeep.CheckPieces, "fake", "1", func(context.Context, *work.Task, *upkeepv1.CheckPiecesRequest) (work.Result[*upkeepv1.PieceVerdicts], error) {
		if fails {
			return work.Result[*upkeepv1.PieceVerdicts]{}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no"}
		}
		return work.Return(&upkeepv1.PieceVerdicts{Verdicts: []*upkeepv1.PieceVerdict{{
			Name: "Bell", State: upkeepv1.PieceVerdict_STATE_UNKNOWN, Why: "Nothing shows it.", Missing: "A sight of it.",
		}}})
	}))
}

// becomes waits until a task is in this state.
func (p *planner) becomes(id string, state taskv1.State) {
	p.t.Helper()
	eventually.Within(p.t, 30*time.Second, id+" to become "+state.String(), func() error {
		found, err := p.real.Tasks.Get(p.t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
		if err == nil && found.Msg.Task.State != state {
			err = errors.New("not yet")
		}
		return err
	})
}

func TestTheFirstCheckOfThePiecesIsOfMain(t *testing.T) {
	t.Parallel()
	p, _ := over(t, 3, 5)
	p.plans(p.hub.Base)
	task := p.piecesChecked(5)[0]
	if task.Contract != upkeep.CheckPieces.Name || task.CapMicrodollars != 6e6 || task.Origin.GetKind() != "denden" ||
		len(task.Id) != len("pieces-2026123020") {
		t.Errorf("asked for %v", task)
	}
}

func TestACheckThatSomebodyNamedDoesNotHideALaterOne(t *testing.T) {
	t.Parallel()
	p, _ := over(t, 3, 6)
	// The name sorts after that of every hour.
	_, err := work.Submit(t.Context(), work.Client{Tasks: p.real.Tasks, CapMicrodollars: 1e6}, "pieces-today", upkeep.CheckPieces,
		&upkeepv1.CheckPiecesRequest{Repository: githubtest.Name, Commit: commitAt(5)})
	if err != nil {
		t.Fatal(err)
	}
	p.later(25 * time.Hour)
	p.plans(p.hub.Base)
	p.piecesChecked(6, 5)
	// In the next hour, the desk's own check is the last one, and it goes on.
	p.later(time.Hour)
	p.piecesChecked(6, 5)
}

func TestThePiecesAreNotCheckedTwiceInADay(t *testing.T) {
	t.Parallel()
	p, m := over(t, 3, 5)
	p.plans(p.hub.Base)
	p.piecesChecked(5)
	m.move(6)
	p.later(22 * time.Hour)
	p.piecesChecked(5)
	p.later(3 * time.Hour)
	p.piecesChecked(5, 6)
}

func TestThePiecesAreNotCheckedAgainForTheSameMain(t *testing.T) {
	t.Parallel()
	p, m := over(t, 3, 5)
	p.judges(false)
	p.plans(p.hub.Base)
	p.becomes(p.piecesChecked(5)[0].Id, taskv1.State_STATE_SUCCEEDED)
	p.later(25 * time.Hour)
	p.piecesChecked(5)
	m.move(6)
	p.piecesChecked(5, 6)
}

func TestACheckOfThePiecesThatGoesOnIsNotRepeatedForTheSameMain(t *testing.T) {
	t.Parallel()
	p, m := over(t, 3, 5)
	// No worker answers, so the check goes on.
	p.plans(p.hub.Base)
	p.piecesChecked(5)
	p.later(25 * time.Hour)
	p.piecesChecked(5)
	m.move(6)
	p.piecesChecked(5, 6)
}

func TestThePiecesAreCheckedAgainAfterAFailedCheck(t *testing.T) {
	t.Parallel()
	p, _ := over(t, 3, 5)
	p.judges(true)
	p.plans(p.hub.Base)
	p.becomes(p.piecesChecked(5)[0].Id, taskv1.State_STATE_FAILED)
	p.later(25 * time.Hour)
	p.piecesChecked(5, 5)
}

func TestNoPiecesAreCheckedWhereDendenMayStartNothing(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		daily     int
		committed bool
	}{
		"the project lets it start none": {daily: 0, committed: true},
		"the program knows no commit":    {daily: 3},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p, m := over(t, test.daily, 5)
			built := ""
			if test.committed {
				built = p.hub.Base
			}
			p.plans(built)
			p.piecesChecked()
			if asked := m.count("main"); asked != 0 {
				t.Errorf("GitHub was asked for main %d times", asked)
			}
		})
	}
}

func TestADeskThatCannotFindOutWhetherToCheckThePiecesTriesAgain(t *testing.T) {
	t.Parallel()
	p, m := over(t, 3, 5)
	// A review would ask for main too.
	p.judgedToday()
	// The first look asks for main only to plan, because the tasks cannot be listed. The
	// second asks to plan, and then to check the pieces.
	p.tasks.lost.Store("List pieces-", true)
	m.fail = map[string]int{"main": 3}
	p.plans(p.hub.Base)
	p.piecesChecked(5)
	p.logged("no list")
	p.logged("no way there")
}
