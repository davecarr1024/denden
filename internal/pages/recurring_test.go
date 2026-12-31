package pages_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/planning"
)

// decided is a scheduler with choices of next work and their changes.
type decided struct {
	changing
	tasks []*taskv1.Task
	fails bool
	// listed counts how often the choices are listed.
	listed *atomic.Int32
}

func (d decided) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	found := d.tasks
	switch {
	case r.Msg.IdPrefix == "next-":
		d.listed.Add(1)
		if d.fails {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
		}
	case r.Msg.Root != "":
		found = slices.DeleteFunc(slices.Clone(d.tasks), func(t *taskv1.Task) bool { return t.Id != r.Msg.Root })
	default:
		return d.changing.List(ctx, r)
	}
	return connect.NewResponse(&taskv1.ListResponse{ReadAt: timestamppb.New(noon), Tasks: found}), nil
}

// taught is Knowledge with some lessons and no project documents.
type taught struct {
	*archive
	lessons int
	fails   bool
}

func (k taught) ListItems(ctx context.Context, r *connect.Request[knowledgev1.ListItemsRequest]) (*connect.Response[knowledgev1.ListItemsResponse], error) {
	if r.Msg.Prefix == "" {
		return k.archive.ListItems(ctx, r)
	}
	response := &knowledgev1.ListItemsResponse{ReadAt: timestamppb.New(noon)}
	if r.Msg.Prefix == "lessons/" {
		if k.fails {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
		}
		for i := range k.lessons {
			response.Items = append(response.Items, &knowledgev1.VersionSummary{
				Ref:  &knowledgev1.Ref{Item: fmt.Sprintf("lessons/%d", i), Version: 1},
				Type: "denden.change.v1.Lesson", RecordedAt: timestamppb.New(noon),
			})
		}
	}
	return connect.NewResponse(response), nil
}

func (taught) GetVersion(context.Context, *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	return nil, connect.NewError(connect.CodeNotFound, errors.New("no such version"))
}

func decidedHandler(d decided, k taught) http.Handler {
	d.changing = changing{tree: []*taskv1.Task{}}
	if d.listed == nil {
		d.listed = &atomic.Int32{}
	}
	k.archive = archived()
	api := around(d)
	api.Knowledge = k
	return pages.Handler(api, "denden", "", slog.New(slog.DiscardHandler))
}

func packedAs(t *testing.T, m proto.Message) *anypb.Any {
	t.Helper()
	packed, err := anypb.New(m)
	if err != nil {
		t.Fatal(err)
	}
	return packed
}

// choiceAt is a choice that was told of these findings. It goes on if it has no
// pick.
func choiceAt(t *testing.T, hour int, version int32, pick *planningv1.Pick, findings ...*planningv1.Finding) *taskv1.Task {
	t.Helper()
	at := noon.Add(time.Duration(hour-12) * time.Hour)
	made := &taskv1.Task{
		Id: fmt.Sprintf("next-20261227%02d", hour), Contract: planning.ChooseNext.Name, ContractVersion: version,
		State: taskv1.State_STATE_READY, SubmittedAt: timestamppb.New(at),
		Input: packedAs(t, &planningv1.ChooseNextRequest{Record: &planningv1.Record{Findings: findings}}),
	}
	if pick != nil {
		made.State = taskv1.State_STATE_SUCCEEDED
		made.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packedAs(t, &planningv1.Choice{Pick: pick})}}
	}
	return made
}

func recurs(id, what string, requests int) *planningv1.Finding {
	f := &planningv1.Finding{Id: id, What: what, Latest: "kept in the record"}
	for i := range requests {
		f.Requests = append(f.Requests, fmt.Sprintf("ask-%d", i))
	}
	return f
}

func picks(finding string) *planningv1.Pick {
	return &planningv1.Pick{Reason: "It is first.", Piece: &planningv1.Piece{Aim: "It is steady.", Finding: finding}}
}

func TestKnowledgeSaysWhatKeepsGoingWrong(t *testing.T) {
	t.Parallel()
	both := []*planningv1.Finding{recurs("f-1", "GitHub's check failed on <TestRing>", 4), recurs("f-2", "develop failed: …", 3)}
	took := choiceAt(t, 11, 2, picks("f-1"), both...)
	change := &taskv1.Task{Id: took.Id + "-change", Contract: develop.DevelopChange.Name}
	// Neither a later choice of the contract without findings nor an earlier one
	// with them is the latest that has a record.
	tasks := []*taskv1.Task{
		choiceAt(t, 12, 1, &planningv1.Pick{Reason: "r"}), change, took,
		choiceAt(t, 9, 2, picks(""), recurs("f-0", "Long ago", 3)),
	}
	body := knowledgeRead(t.Context(), t, decidedHandler(decided{tasks: tasks}, taught{}), "")
	shows(t, body,
		"What keeps going wrong", `made <time datetime="2026-12-27T11:00:00Z">`,
		`<li>GitHub&#39;s check failed on &lt;TestRing&gt; <span class="why">In 4 requests. Taken up by this choice.</span></li>`,
		`<li>develop failed: … <span class="why">In 3 requests. Not taken up by this choice.</span></li>`,
		`<a href="/task?id=next-2026122711">The choice</a> · <a href="/task?id=next-2026122711-change">The change that it led to</a>`)
	lacks(t, body, "Long ago", "kept in the record")
	if strings.Index(body, "What Denden learned lately") > strings.Index(body, "What keeps going wrong") {
		t.Error("what keeps going wrong is not below what was learned")
	}
}

func TestWhatAChoiceDidWithAFindingIsSaid(t *testing.T) {
	t.Parallel()
	one := recurs("f-1", "It rings", 1)
	failed := choiceAt(t, 10, 2, nil, one)
	failed.State = taskv1.State_STATE_FAILED
	for name, test := range map[string]struct {
		choice *taskv1.Task
		says   string
	}{
		"none taken up": {choiceAt(t, 10, 2, &planningv1.Pick{Reason: "Nothing."}, one), "In 1 request. Not taken up by this choice."},
		"still going":   {choiceAt(t, 10, 2, nil, one), "In 1 request. The choice has not ended."},
		"failed":        {failed, "In 1 request. The choice ended without picking anything."},
	} {
		body := knowledgeRead(t.Context(), t, decidedHandler(decided{tasks: []*taskv1.Task{test.choice}}, taught{}), "")
		if !strings.Contains(body, test.says) || strings.Contains(body, "The change that it led to") {
			t.Errorf("%s: want %q and no change:\n%s", name, test.says, body)
		}
	}
}

func TestALaterChoiceThatWasToldOfNoneTakesOlderFindingsOff(t *testing.T) {
	t.Parallel()
	tasks := []*taskv1.Task{
		choiceAt(t, 9, 2, picks("f-1"), recurs("f-1", "Long ago", 3)),
		choiceAt(t, 11, 2, &planningv1.Pick{Reason: "Nothing."}),
	}
	body := knowledgeRead(t.Context(), t, decidedHandler(decided{tasks: tasks}, taught{}), "")
	shows(t, body,
		`made <time datetime="2026-12-27T11:00:00Z">`, `<a href="/task?id=next-2026122711">The choice</a>`,
		"It was told of nothing that went wrong in several requests.")
	lacks(t, body, "Long ago", "next-2026122709")
}

func TestKnowledgeSaysThatThereIsNoRecordOfWhatGoesWrong(t *testing.T) {
	t.Parallel()
	const none = "No choice of next work among the latest has such a record yet."
	for name, test := range map[string]struct {
		scheduler decided
		says      string
	}{
		"no choice":          {decided{}, none},
		"an older version":   {decided{tasks: []*taskv1.Task{choiceAt(t, 10, 1, picks(""))}}, none},
		"the list is failed": {decided{fails: true}, "Denden cannot read its choices of next work now."},
	} {
		body := knowledgeRead(t.Context(), t, decidedHandler(test.scheduler, taught{}), "")
		if !strings.Contains(body, test.says) || strings.Contains(body, "The choice</a>") {
			t.Errorf("%s: want %q:\n%s", name, test.says, body)
		}
	}
}

func TestKnowledgeSaysHowManyLessonsAreKept(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		knowledge taught
		says      string
	}{
		"none":    {taught{}, "No lesson is kept yet. The first comes with the next repaired check."},
		"one":     {taught{lessons: 1}, "1 lesson is kept from repaired check failures, as hints for whoever later writes a change to the same file."},
		"several": {taught{lessons: 3}, "3 lessons are kept from repaired check failures"},
		"unread":  {taught{fails: true}, "How many lessons are kept cannot be read now."},
	} {
		body := knowledgeRead(t.Context(), t, decidedHandler(decided{}, test.knowledge), "")
		if !strings.Contains(body, test.says) || !strings.Contains(body, `href="/bootstrap#lessons"`) ||
			!strings.Contains(body, "It is not recorded which work used a version.") {
			t.Errorf("%s: want %q and the link:\n%s", name, test.says, body)
		}
	}
}

func TestAReaderIsNotToldWhatKeepsGoingWrong(t *testing.T) {
	t.Parallel()
	d := decided{tasks: []*taskv1.Task{choiceAt(t, 10, 2, picks("f-1"), recurs("f-1", "Kept back", 3))}, listed: &atomic.Int32{}}
	handler := authority.Entrance(authority.Only([]string{"ann"}))(decidedHandler(d, taught{lessons: 2}))
	body := knowledgeRead(t.Context(), t, handler, "eve")
	shows(t, body, "Only who may act here sees what keeps going wrong.", "2 lessons are kept")
	lacks(t, body, "Kept back", "next-2026122710")
	if d.listed.Load() != 0 {
		t.Error("the choices are listed for a reader")
	}
	shows(t, knowledgeRead(t.Context(), t, handler, "ann"), "Kept back")
}
