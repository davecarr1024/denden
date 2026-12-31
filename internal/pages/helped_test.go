package pages_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/project"
)

// ledger is Knowledge that holds the record of who helped, and nothing else.
type ledger struct {
	knowledgev1connect.KnowledgeServiceClient
	versions            []*anypb.Any // The first is version 1.
	listFails, getFails bool
	read                []int32
	deadlineAt          int32
}

func (l *ledger) ListItems(_ context.Context, r *connect.Request[knowledgev1.ListItemsRequest]) (*connect.Response[knowledgev1.ListItemsResponse], error) {
	response := &knowledgev1.ListItemsResponse{}
	if r.Msg.Prefix != project.Help {
		return connect.NewResponse(response), nil
	}
	if l.listFails {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	if len(l.versions) > 0 {
		response.Items = []*knowledgev1.VersionSummary{{
			Ref: &knowledgev1.Ref{Item: project.Help, Version: int32(len(l.versions))}, RecordedAt: timestamppb.New(noon),
		}}
	}
	return connect.NewResponse(response), nil
}

func (l *ledger) GetVersion(_ context.Context, r *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	l.read = append(l.read, r.Msg.Version)
	if r.Msg.Version == l.deadlineAt {
		return nil, connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded)
	}
	if l.getFails {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	return connect.NewResponse(&knowledgev1.GetVersionResponse{Version: &knowledgev1.Version{Value: l.versions[r.Msg.Version-1]}}), nil
}

func ledgerPage(t *testing.T, knowledge knowledgev1connect.KnowledgeServiceClient) func() string {
	t.Helper()
	api := around(changing{tree: []*taskv1.Task{}})
	api.Knowledge = knowledge
	handler := pages.Handler(api, "denden", "", nil)
	return func() string {
		t.Helper()
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/bootstrap", nil))
		body := answer.Body.String()
		if answer.Code != http.StatusOK || !strings.Contains(body, `<h1 id="list">Changes</h1>`) || strings.Contains(body, "secret") {
			t.Fatalf("status = %d, want the page and no detail:\n%s", answer.Code, body)
		}
		return body
	}
}

func helpVersion(t *testing.T, changes ...*reviewv1.LandedChange) *anypb.Any {
	t.Helper()
	value, err := anypb.New(&reviewv1.HelpRecords{Through: strings.Repeat("a", 40), Changes: changes})
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func landedChange(number int32, at time.Time, helps ...*reviewv1.Help) *reviewv1.LandedChange {
	return &reviewv1.LandedChange{Number: number, LandedAt: timestamppb.New(at), Helps: helps}
}

func wording(actor reviewv1.HelpActor, task string) *reviewv1.Help {
	return &reviewv1.Help{Kind: reviewv1.HelpKind_HELP_KIND_WORDED_REQUEST, Actor: actor, Task: task}
}

func writing(actor reviewv1.HelpActor) *reviewv1.Help {
	return &reviewv1.Help{Kind: reviewv1.HelpKind_HELP_KIND_WROTE_COMMIT, Actor: actor}
}

func landing(actor reviewv1.HelpActor) *reviewv1.Help {
	return &reviewv1.Help{Kind: reviewv1.HelpKind_HELP_KIND_LANDED, Actor: actor}
}

func answering(actor reviewv1.HelpActor, task string) *reviewv1.Help {
	return &reviewv1.Help{Kind: reviewv1.HelpKind_HELP_KIND_ANSWERED_PROPOSAL, Actor: actor, Task: task}
}

const (
	byDenden  = reviewv1.HelpActor_HELP_ACTOR_DENDEN
	byAgent   = reviewv1.HelpActor_HELP_ACTOR_DEVELOPMENT_AGENT
	byPerson  = reviewv1.HelpActor_HELP_ACTOR_PERSON
	byUnknown = reviewv1.HelpActor_HELP_ACTOR_UNKNOWN
)

// alone is a change that needed no development agent.
func alone(number int32, at time.Time, task string) *reviewv1.LandedChange {
	return landedChange(number, at, wording(byPerson, task), writing(byDenden), landing(byDenden))
}

func daysAgo(n int) time.Time { return noon.AddDate(0, 0, -n) }

func TestTheChangesCountStrictlyWhatNeededNoAgent(t *testing.T) {
	t.Parallel()
	knowledge := &ledger{versions: []*anypb.Any{
		helpVersion(t,
			landedChange(1, daysAgo(17), wording(byPerson, "wish-one"), writing(byAgent), landing(byDenden)),
			alone(2, daysAgo(7), "wish-two"),
		),
		helpVersion(t,
			alone(3, daysAgo(2), "wish-three"),
			landedChange(4, daysAgo(2), wording(byAgent, "ask-4"), writing(byDenden), landing(byDenden)),
			landedChange(5, daysAgo(2), wording(byPerson, "wish-three"), writing(byDenden), writing(byAgent), landing(byDenden)),
			landedChange(6, daysAgo(2), wording(byPerson, "wish-six"), writing(byDenden), landing(byUnknown)),
			landedChange(7, daysAgo(2), wording(byDenden, "ask-7-step-1"), wording(byAgent, "ask-7"),
				answering(byUnknown, "ask-7"), writing(byDenden), landing(byDenden)),
			landedChange(8, daysAgo(2), wording(byDenden, "wish-eight-step-1"), wording(byPerson, "wish-eight"),
				answering(byPerson, "wish-eight"), writing(byDenden), landing(byDenden)),
			landedChange(9, daysAgo(2)),
		),
		helpVersion(t, alone(10, noon.Add(-2*time.Hour), "wish-ten")),
	}}
	body := ledgerPage(t, knowledge)()
	pull := func(number string) string {
		return `<a href="https://github.com/davecarr1024/denden/pull/` + number + `">#` + number + `</a>`
	}
	shows(t, body,
		"Denden wrote and landed 3 of 8 (37%) by itself, for a request in a person's words.",
		"Days without an agent's help on a landed change: <strong>1</strong>. The longest in the record: <strong>15</strong>.</p>",
		"This is not yet the stretch of seven days with five releases",
		"<summary>Request not traced to a person without agent help: 3</summary><p>Pull requests "+pull("4")+" "+pull("7")+" "+pull("9"),
		"<summary>Not every commit is known to be Denden&#39;s: 2</summary><p>Pull requests "+pull("5")+" "+pull("9"),
		"<summary>Not landed by Denden, as far as recorded: 2</summary><p>Pull requests "+pull("6")+" "+pull("9"),
		"Of the 5 that did not qualify, 1 count so only because something is unknown.",
		"requests that a person worded: 4. Proposals that a person answered: 1.",
		// Changes 4 and 7 were worded with a session, and 9 is not known.
		`<strong class="share">62%</strong> worded without a session<br><span class="why">5 of 8 changes`,
		// Change 5 was written with a session, and 9 is not known.
		`<strong class="share">75%</strong> written by Denden`,
		// Denden did not land 6, and of the landing of 9 nothing is recorded.
		`<strong class="share">75%</strong> landed by Denden`,
		`aria-label="2026-12-27, Landed: 1 without a session, 0 not known, 0 otherwise"`,
		`aria-label="2026-12-26, Worded: 0 without a session, 0 not known, 0 otherwise"><rect class="slot" width="100%" height="60"/></svg>`,
		`aria-label="2026-12-25, Worded: 4 without a session, 1 not known, 2 otherwise"`,
		`aria-label="2026-12-25, Written: 5 without a session, 1 not known, 1 otherwise"`,
		`aria-label="2026-12-25, Landed: 5 without a session, 1 not known, 1 otherwise"`,
		// Of 60 pixels for the 7 changes of the fullest day.
		`<rect class="alone" x="12%" y="25" width="76%" height="35"/><rect class="unknown" fill="url(#hatch)" x="12%" y="17" width="76%" height="8"/><rect class="other" x="12%" y="0" width="76%" height="17"/>`,
		"from 2026-12-14 to 2026-12-27 at the right",
		"Who reviewed a change is not in the record.",
		"begins with a change that landed on 2026-12-10.",
		`It reaches main at aaaaaaaaaaaa, and was last brought up to date <time datetime="2026-12-27T12:00:00Z">`,
	)
	if strings.Contains(body, `aria-label="2026-12-13`) || strings.Index(body, `id="helped"`) > strings.Index(body, `id="list"`) {
		t.Errorf("want 14 days, and the board above the list:\n%s", body)
	}
	inOrder(t, body, `<section id="plans">`, `data-row="Worded"`, `data-row="Written"`, `data-row="Landed"`,
		`<p class="answer">`, `<div id="counted">`, `<div id="principles">`, `<section id="now">`, `<section id="next">`,
		`<section id="improved">`, `<section id="weekly">`, `<h1 id="list">`)
}

func TestASingleChangeAmongManyCanBeSeen(t *testing.T) {
	t.Parallel()
	// Of 92 changes of a day, Denden's are the first ones, and a session did the rest.
	for name, test := range map[string]struct {
		dendens int
		label   string
		parts   string
	}{
		"one is Denden's": {1, "1 without a session, 0 not known, 91 otherwise",
			`<rect class="alone" x="12%" y="59" width="76%" height="1"/><rect class="other" x="12%" y="0" width="76%" height="59"/></svg>`},
		"one is not": {91, "91 without a session, 0 not known, 1 otherwise",
			`<rect class="alone" x="12%" y="1" width="76%" height="59"/><rect class="other" x="12%" y="0" width="76%" height="1"/></svg>`},
	} {
		var changes []*reviewv1.LandedChange
		for i := range 92 {
			number := int32(i + 1)
			if i < test.dendens {
				changes = append(changes, alone(number, noon, "wish-a"))
			} else {
				changes = append(changes, landedChange(number, noon, wording(byAgent, "ask-a"), writing(byAgent), landing(byAgent)))
			}
		}
		body := ledgerPage(t, &ledger{versions: []*anypb.Any{helpVersion(t, changes...)}})()
		if !strings.Contains(body, `Written: `+test.label+`"`) || strings.Count(body, test.parts) != 3 {
			t.Errorf("%s: want %q and in each row %s:\n%s", name, test.label, test.parts, body)
		}
	}
}

func TestEachStepOfAChangeIsJudgedByItself(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		change *reviewv1.LandedChange
		// shares of the rows Worded, Written and Landed.
		shares [3]string
	}{
		"Denden alone":       {landedChange(1, noon, wording(byDenden, "a"), writing(byDenden), landing(byDenden)), [3]string{"100%", "100%", "100%"}},
		"a person by hand":   {landedChange(1, noon, wording(byPerson, "a"), writing(byPerson), landing(byPerson)), [3]string{"100%", "0%", "0%"}},
		"a session":          {landedChange(1, noon, wording(byAgent, "a"), writing(byAgent), landing(byAgent)), [3]string{"0%", "0%", "0%"}},
		"nothing is written": {landedChange(1, noon), [3]string{"0%", "0%", "0%"}},
	} {
		body := ledgerPage(t, &ledger{versions: []*anypb.Any{helpVersion(t, test.change)}})()
		for i, words := range []string{"worded without a session", "written by Denden", "landed by Denden"} {
			if want := `<strong class="share">` + test.shares[i] + "</strong> " + words; !strings.Contains(body, want) {
				t.Errorf("%s: the page does not show %q:\n%s", name, want, body)
			}
		}
	}
}

func TestWhatIsKnownOfALandingAndOfASessionsOwnChange(t *testing.T) {
	t.Parallel()
	const (
		without = "1 without a session, 0 not known, 0 otherwise"
		unknown = "0 without a session, 1 not known, 0 otherwise"
		other   = "0 without a session, 0 not known, 1 otherwise"
	)
	for name, test := range map[string]struct {
		helps          []*reviewv1.Help
		worded, landed string
		// unknownOnly is whether the change counts against only for what is unknown.
		unknownOnly int
	}{
		"a landing by somebody not known": {
			[]*reviewv1.Help{wording(byPerson, "wish-a"), writing(byDenden), landing(byUnknown)}, without, other, 0},
		"no word of the landing": {
			[]*reviewv1.Help{wording(byPerson, "wish-a"), writing(byDenden)}, without, unknown, 1},
		"a session of its own accord": {
			[]*reviewv1.Help{wording(byUnknown, ""), writing(byAgent), writing(byAgent), landing(byDenden)}, other, without, 0},
		"one commit is Denden's": {
			[]*reviewv1.Help{wording(byUnknown, ""), writing(byAgent), writing(byDenden), landing(byDenden)}, unknown, without, 0},
		"one commit is a person's": {
			[]*reviewv1.Help{wording(byUnknown, ""), writing(byPerson), writing(byAgent), landing(byDenden)}, unknown, without, 0},
		"one commit is not known": {
			[]*reviewv1.Help{wording(byUnknown, ""), writing(byAgent), writing(byUnknown), landing(byDenden)}, unknown, without, 0},
		"no commit": {
			[]*reviewv1.Help{wording(byUnknown, ""), landing(byDenden)}, unknown, without, 1},
		"a request is named": {
			[]*reviewv1.Help{wording(byUnknown, "ask-1"), writing(byAgent), landing(byDenden)}, unknown, without, 0},
		"one of two requests is named": {
			[]*reviewv1.Help{wording(byUnknown, "ask-1"), wording(byUnknown, ""), writing(byAgent), landing(byDenden)}, unknown, without, 0},
		"no word of the wording": {
			[]*reviewv1.Help{writing(byAgent), landing(byDenden)}, unknown, without, 0},
	} {
		body := ledgerPage(t, &ledger{versions: []*anypb.Any{helpVersion(t, landedChange(1, noon, test.helps...))}})()
		for _, want := range []string{
			`aria-label="2026-12-27, Worded: ` + test.worded + `"`,
			`aria-label="2026-12-27, Landed: ` + test.landed + `"`,
			fmt.Sprintf("Of the 1 that did not qualify, %d count so only", test.unknownOnly),
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: the page does not show %q:\n%s", name, want, body)
			}
		}
	}
}

func TestOnlyBootstrapReadsTheRecord(t *testing.T) {
	t.Parallel()
	knowledge := &ledger{versions: []*anypb.Any{helpVersion(t, alone(1, noon, "wish-a"))}}
	api := around(changing{tree: []*taskv1.Task{}})
	api.Knowledge = knowledge
	answer := httptest.NewRecorder()
	pages.Handler(api, "denden", "", nil).ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/changes", nil))
	body := answer.Body.String()
	shows(t, body, `<a href="/bootstrap">How are we doing? See Bootstrap</a>`,
		`<section id="improved">`, `<section id="weekly">`, `<h1 id="list">Changes</h1>`)
	for _, moved := range []string{`id="plans"`, `id="goal"`, `id="helped"`, `id="principles"`, `id="now"`, `id="next"`} {
		if strings.Contains(body, moved) {
			t.Errorf("Changes still shows %s:\n%s", moved, body)
		}
	}
	if len(knowledge.read) > 0 {
		t.Errorf("Changes read the versions %v", knowledge.read)
	}
}

func TestTheBoardSaysWhatThereIs(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		change *reviewv1.LandedChange
		wants  []string
	}{
		"never needed an agent": {alone(1, daysAgo(7), "wish-a"), []string{
			"<strong>0</strong>. The longest in the record: <strong>0</strong>. Every change read meets the strict measure",
			"No landing recorded for the last 7 days.",
		}},
		"a person wrote and landed": {landedChange(1, noon, wording(byPerson, "wish-a"), writing(byPerson), landing(byPerson)), []string{
			"0 of 1 (0%)", "Of the 1 that did not qualify, 0 count so only",
		}},
		"only Denden worded it": {landedChange(1, noon, wording(byDenden, "wish-a-step-1"), writing(byDenden), landing(byDenden)), []string{
			"0 of 1 (0%)", "Request not traced to a person without agent help: 1", "1 count so only",
		}},
		"an unknown request": {landedChange(1, noon, wording(byUnknown, ""), writing(byDenden), landing(byDenden)), []string{
			"0 of 1 (0%)", "Request not traced to a person without agent help: 1", "1 count so only",
		}},
		"an unknown commit": {landedChange(1, noon, wording(byPerson, "wish-a"), writing(byUnknown), landing(byDenden)), []string{
			"0 of 1 (0%)", "Not every commit is known to be Denden&#39;s: 1", "1 count so only",
		}},
	} {
		body := ledgerPage(t, &ledger{versions: []*anypb.Any{helpVersion(t, test.change)}})()
		for _, want := range test.wants {
			if !strings.Contains(body, want) {
				t.Errorf("%s: the page does not show %q:\n%s", name, want, body)
			}
		}
	}
}

func TestThePictureDrawsTwoWeeksAtMost(t *testing.T) {
	t.Parallel()
	body := ledgerPage(t, &ledger{versions: []*anypb.Any{helpVersion(t,
		landedChange(1, daysAgo(40)), alone(2, noon, "wish-a"),
	)}})()
	shows(t, body, `aria-label="2026-12-14, Worded:`, "The longest in the record: <strong>40</strong>")
	if n := strings.Count(body, `<rect class="slot"`); n != 3*14 || strings.Contains(body, `aria-label="2026-12-13`) {
		t.Errorf("%d days are drawn, want 14 in each row:\n%s", n, body)
	}
}

func TestEachVersionOfTheRecordIsReadOnce(t *testing.T) {
	t.Parallel()
	knowledge := &ledger{versions: []*anypb.Any{helpVersion(t, alone(1, daysAgo(1), "wish-a")), helpVersion(t)}}
	read := ledgerPage(t, knowledge)
	read()
	read()
	knowledge.versions = append(knowledge.versions, helpVersion(t, alone(2, noon, "wish-b")))
	shows(t, read(), "2 of 2 (100%)")
	if !slices.Equal(knowledge.read, []int32{2, 1, 3}) {
		t.Errorf("the versions read are %v, want each once", knowledge.read)
	}
}

func TestAReaderWhoComesFirstLeavesTheRecordAlone(t *testing.T) {
	t.Parallel()
	knowledge := &ledger{versions: []*anypb.Any{helpVersion(t, alone(1, daysAgo(1), "wish-a"), alone(2, daysAgo(1), "wish-b"))}}
	api := around(changing{tree: []*taskv1.Task{}})
	api.Knowledge = authority.ReadKnowledge{KnowledgeServiceClient: knowledge}
	handler := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(api, "denden", "", nil))
	read := func(login string) string {
		request, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/bootstrap", http.NoBody), httptest.NewRecorder()
		request.Header.Set("Tailscale-User-Login", login)
		handler.ServeHTTP(answer, request)
		return answer.Body.String()
	}
	const refusal = "Only who may act here sees the record of who helped."
	shows(t, read("eve"), refusal)
	if len(knowledge.read) > 0 {
		t.Errorf("a reader has the versions %v read", knowledge.read)
	}
	// Two requests and not one, so their names were not hidden when they were read.
	shows(t, read("ann"), "2 of 2 (100%)", "requests that a person worded: 2.")
	if body := read("eve"); !strings.Contains(body, refusal) || strings.Contains(body, "2 of 2") {
		t.Errorf("a reader sees what was kept:\n%s", body)
	}
}

func TestAPageReadsOnlySoManyVersions(t *testing.T) {
	t.Parallel()
	knowledge := &ledger{versions: []*anypb.Any{helpVersion(t, alone(1, daysAgo(3), "wish-a"))}}
	for range 99 {
		knowledge.versions = append(knowledge.versions, helpVersion(t))
	}
	knowledge.versions = append(knowledge.versions, helpVersion(t, alone(2, noon, "wish-b")))
	read := ledgerPage(t, knowledge)
	shows(t, read(), "Only the newer part of the record is read so far", "1 of 1 (100%)")
	if len(knowledge.read) != 100 {
		t.Errorf("one page read %d versions, want 100", len(knowledge.read))
	}
	body := read()
	shows(t, body, "2 of 2 (100%)")
	if len(knowledge.read) != 101 || strings.Contains(body, "Only the newer part") {
		t.Errorf("after %d reads, want the whole record:\n%s", len(knowledge.read), body)
	}
}

func TestHelpReadDeadlineKeepsTheNewerLandings(t *testing.T) {
	t.Parallel()
	knowledge := &ledger{versions: []*anypb.Any{helpVersion(t, alone(1, noon, "wish-a")), helpVersion(t, alone(2, noon, "wish-b"))}, deadlineAt: 1}
	read := ledgerPage(t, knowledge)
	shows(t, read(), "including this week's share", "1 of 1 (100%)")
	knowledge.deadlineAt = 0
	shows(t, read(), "2 of 2 (100%)")
	if !slices.Equal(knowledge.read, []int32{2, 1, 1}) {
		t.Errorf("versions read: %v", knowledge.read)
	}
}

// stuck is a ledger that does not answer for a version until it is let go.
type stuck struct {
	*ledger
	reading, release chan struct{}
}

func (s stuck) GetVersion(ctx context.Context, r *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	s.reading <- struct{}{}
	<-s.release
	return s.ledger.GetVersion(ctx, r)
}

func TestAPageDoesNotWaitLongForAnotherToReadTheRecord(t *testing.T) {
	t.Parallel()
	knowledge := stuck{&ledger{versions: []*anypb.Any{helpVersion(t, alone(1, noon, "wish-a"))}}, make(chan struct{}), make(chan struct{})}
	read := ledgerPage(t, knowledge)
	first := make(chan string)
	go func() { first <- read() }()
	<-knowledge.reading
	shows(t, read(), "Denden cannot read the record of who helped now.")
	close(knowledge.release)
	shows(t, <-first, "1 of 1 (100%)")
}

func TestTheListStaysWithoutTheRecord(t *testing.T) {
	t.Parallel()
	other, err := anypb.New(&structpb.Struct{})
	if err != nil {
		t.Fatal(err)
	}
	const unreadable = "Denden cannot read the record of who helped now."
	good := helpVersion(t, alone(1, noon, "wish-a"))
	for name, test := range map[string]struct {
		knowledge *ledger
		want      string
	}{
		"none":            {&ledger{}, "There is no record of who helped yet."},
		"no change":       {&ledger{versions: []*anypb.Any{helpVersion(t)}}, "holds no landed change."},
		"no list":         {&ledger{listFails: true}, unreadable},
		"no version":      {&ledger{versions: []*anypb.Any{good}, getFails: true}, unreadable},
		"no value":        {&ledger{versions: []*anypb.Any{nil}}, unreadable},
		"an older broken": {&ledger{versions: []*anypb.Any{other, good}}, unreadable},
		"no time":         {&ledger{versions: []*anypb.Any{helpVersion(t, &reviewv1.LandedChange{Number: 1})}}, unreadable},
	} {
		body := ledgerPage(t, test.knowledge)()
		if !strings.Contains(body, test.want) || strings.Contains(body, "Days without") {
			t.Errorf("%s: want %q and no numbers:\n%s", name, test.want, body)
		}
	}
}
