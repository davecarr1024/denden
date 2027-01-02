//go:build integration

package trouble_test

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/anypb"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/knowledge"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/trouble"
)

// faulty is the scheduler with calls that fail on demand.
type faulty struct {
	taskv1connect.TaskServiceClient
	get, submit, cancel error
	unread              string // Get fails for this task alone.
	other               bool   // A card is found to be some other task.
	step                string // A step of a request, which Get makes up.
	onCancel            func() // Happens just before a cancellation.
	onSubmit            func() // Happens just before a submission.
}

func (f *faulty) Get(ctx context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	if f.get != nil {
		return nil, f.get
	}
	if r.Msg.Id == f.unread {
		return nil, errors.New("broken")
	}
	if f.step != "" && r.Msg.Id == f.step {
		return connect.NewResponse(&taskv1.GetResponse{Task: &taskv1.Task{Id: f.step}}), nil
	}
	got, err := f.TaskServiceClient.Get(ctx, r)
	if err == nil && f.other && strings.HasPrefix(r.Msg.Id, "trouble-") {
		got.Msg.Task.Contract = "something.else"
	}
	return got, err
}

func (f *faulty) Submit(ctx context.Context, r *connect.Request[taskv1.SubmitRequest]) (*connect.Response[taskv1.SubmitResponse], error) {
	if f.submit != nil {
		return nil, f.submit
	}
	if f.onSubmit != nil {
		f.onSubmit()
	}
	return f.TaskServiceClient.Submit(ctx, r)
}

func (f *faulty) Cancel(ctx context.Context, r *connect.Request[taskv1.CancelRequest]) (*connect.Response[taskv1.CancelResponse], error) {
	if f.cancel != nil {
		return nil, f.cancel
	}
	if f.onCancel != nil {
		f.onCancel()
	}
	return f.TaskServiceClient.Cancel(ctx, r)
}

// den is a Den that has already looked once, so that what comes next is told.
type den struct {
	t     *testing.T
	pool  *pgxpool.Pool
	tasks *faulty
	s     *trouble.Service
	asked map[string]string // The wish of each request that a button started.
}

func newDen(t *testing.T) *den {
	t.Helper()
	pool := dbtest.New(t)
	log := slog.New(slog.DiscardHandler)
	d := &den{t: t, pool: pool, asked: map[string]string{}}
	d.tasks = &faulty{TaskServiceClient: scheduler.NewService(pool, log, scheduler.Options{
		Lease: time.Hour, MonthlyBudget: math.MaxInt64,
		Human: func(name string) bool { return name == decision.Decide.Name },
	})}
	d.s = d.service(pool)
	d.look()
	return d
}

func (d *den) service(pool *pgxpool.Pool) *trouble.Service {
	s := trouble.New(pool, d.tasks, running, slog.New(slog.DiscardHandler))
	s.Root = noDisk // So that no test depends on the disk that it runs on.
	s.Settle = 0
	s.Ask = func(_ context.Context, key, wish string) error {
		if !propose.FromBox(key) && !strings.HasPrefix(key, "fix-") {
			return errors.New("not a key of a request")
		}
		d.asked[key] = wish
		return nil
	}
	return s
}

func (d *den) look() {
	d.t.Helper()
	if err := d.s.Look(d.t.Context()); err != nil {
		d.t.Fatal(err)
	}
}

// fail makes a request of the box, or of a comment, that ends with nothing.
func (d *den) fail(key, wish, why string) {
	d.t.Helper()
	ctx := d.t.Context()
	if err := propose.Ask(ctx, d.tasks, key, strings.Repeat("a", 40), wish); err != nil {
		d.t.Fatal(err)
	}
	claimed, err := d.tasks.Claim(ctx, connect.NewRequest(&taskv1.ClaimRequest{Worker: "w", Offers: []*taskv1.Offer{{
		Contract: propose.Propose.Name, ContractVersion: propose.Propose.Version, Implementation: "i", ImplementationVersion: "1",
	}}}))
	if err != nil {
		d.t.Fatal(err)
	}
	_, err = d.tasks.Finish(ctx, connect.NewRequest(&taskv1.FinishRequest{Lease: claimed.Msg.Lease,
		Result: &taskv1.FinishRequest_Failure{Failure: &taskv1.Failure{Reason: taskv1.Reason_REASON_INVALID_INPUT, Explanation: why}}}))
	if err != nil {
		d.t.Fatal(err)
	}
}

// card returns the card of the only case, and what it shows.
func (d *den) card() (string, *decisionv1.Brief) {
	d.t.Helper()
	cases := report(d.t, d.s).Cases
	if len(cases) != 1 || cases[0].Card == "" {
		d.t.Fatalf("no card: %v", cases)
	}
	got, err := d.tasks.TaskServiceClient.Get(d.t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: cases[0].Card}))
	if err != nil {
		d.t.Fatal(err)
	}
	asked := &decisionv1.DecideRequest{}
	if err := got.Msg.Task.CompleteInput.UnmarshalTo(asked); err != nil {
		d.t.Fatal(err)
	}
	if err := decision.Complete(asked.Brief); err != nil {
		d.t.Fatal(err)
	}
	return cases[0].Card, asked.Brief
}

func (d *den) answer(id string, response *decisionv1.Response) {
	d.t.Helper()
	value, err := anypb.New(response)
	if err == nil {
		_, err = d.tasks.Answer(d.t.Context(), connect.NewRequest(&taskv1.AnswerRequest{
			Id: id, By: "a person", ContractVersion: decision.Decide.Version, Value: value}))
	}
	if err != nil {
		d.t.Fatal(err)
	}
}

func (d *den) exec(sql string, args ...any) {
	d.t.Helper()
	if _, err := d.pool.Exec(d.t.Context(), sql, args...); err != nil {
		d.t.Fatal(err)
	}
}

func (d *den) told() []string {
	d.t.Helper()
	names, err := d.s.ToTell(d.t.Context())
	if err != nil {
		d.t.Fatal(err)
	}
	return names
}

func optionKeys(b *decisionv1.Brief) string {
	var all []string
	for _, o := range b.Options {
		all = append(all, o.Key)
	}
	return strings.Join(all, " ")
}

func TestAFailedRequestGetsACardAndItsButtonsAct(t *testing.T) {
	for _, c := range []struct {
		name     string
		response *decisionv1.Response
		asked    []string
	}{
		{"try again", &decisionv1.Response{Choice: "again"}, []string{"Make the ring quieter."}},
		{"fix", &decisionv1.Response{Choice: "fix", Text: "soon"}, []string{"needs a repair", "it **broke**"[5:9], "Also said: soon"}},
		{"not a problem", &decisionv1.Response{Choice: "no"}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			d := newDen(t)
			d.fail(propose.NewWishKey(), "Make the ring quieter.", "it **broke** `here`")
			d.look()
			id, brief := d.card()
			if optionKeys(brief) != "again fix no" || !strings.Contains(brief.Summary, "Make the ring quieter.") ||
				brief.Sections[0].Text != "it broke here" || !strings.Contains(brief.Summary, "public on GitHub") || len(d.told()) != 0 {
				t.Fatal(brief, d.told())
			}
			d.look() // An open card stays.
			if again, _ := d.card(); again != id {
				t.Fatal(again)
			}
			d.answer(id, c.response)
			d.look()
			d.look()
			if got := report(t, d.s).Cases; len(got) != 0 || len(d.asked) != min(1, len(c.asked)) {
				t.Fatal(got, d.asked)
			}
			for key, wish := range d.asked {
				// What Denden worded does not pass for a person's request.
				if propose.FromBox(key) != (c.response.Choice == "again") {
					t.Error("asked under the name", key)
				}
				for _, part := range c.asked {
					if !strings.Contains(wish, part) {
						t.Errorf("%q lacks %q", wish, part)
					}
				}
			}
		})
	}
}

func TestACardThatIsPutOffOrAskedAbout(t *testing.T) {
	d := newDen(t)
	d.fail(propose.NewWishKey(), "A wish.", strings.Repeat("é", 5000))
	d.look()
	first, _ := d.card()
	d.answer(first, &decisionv1.Response{TellMore: true})
	d.look()
	second, brief := d.card()
	if second == first || brief.Reply == "" || len(brief.Sections[0].Text) > 4000 {
		t.Fatal(second, brief.Reply)
	}
	d.answer(second, &decisionv1.Response{Defer: true})
	d.look()
	// It comes again, after all that wait already, and the plain alert is not sent.
	if third, brief := d.card(); third == second || brief.Reply != "" || len(d.told()) != 0 {
		t.Fatal(third, brief.Reply, d.told())
	}
}

func TestACaseWithoutACardIsStillToldInTime(t *testing.T) {
	d := newDen(t)
	d.fail(propose.NewWishKey(), "A wish.", "broke")
	d.tasks.submit = errors.New("broken")
	d.look()
	d.exec("UPDATE troubles SET found_at = found_at - interval '6 minutes'")
	// A server that has just started could not have asked for the card yet.
	d.s.Settle = 0
	if got := d.told(); len(got) != 0 {
		t.Fatal(got)
	}
	d.s.Settle = -time.Hour
	if got := d.told(); len(got) != 1 {
		t.Fatal(got)
	}
	// A card that came now would tell of it a second time.
	d.tasks.submit = nil
	d.look()
	if got := report(t, d.s).Cases; got[0].Card != "" {
		t.Fatal(got)
	}
}

func TestAServerThatHasJustStartedWritesNoTask(t *testing.T) {
	d := newDen(t)
	d.fail(propose.NewWishKey(), "A wish.", "broke")
	d.look()
	id, _ := d.card()
	d.s.Settle = time.Hour
	for _, response := range []*decisionv1.Response{{Choice: "again"}} {
		d.answer(id, response)
	}
	d.look()
	if len(d.asked) != 0 || report(t, d.s).Cases[0].Card != id {
		t.Fatal(d.asked)
	}
	d.s.Settle = 0
	d.look()
	if len(d.asked) != 1 {
		t.Fatal(d.asked)
	}
}

func tap(t *testing.T, s *trouble.Service, site, key string) int {
	t.Helper()
	form := url.Values{"key": {key}}
	for _, c := range report(t, s).Cases {
		if c.Key == key {
			form.Set("found", strconv.FormatInt(c.FoundAt.UnixNano(), 10))
		}
	}
	return send(t, s, site, form)
}

func send(t *testing.T, s *trouble.Service, site string, form url.Values) int {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, trouble.CardPath, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Sec-Fetch-Site", site)
	got := httptest.NewRecorder()
	s.CardHandler().ServeHTTP(got, r)
	return got.Code
}

func TestACaseThatIsOnlyListedGetsACardWhenAsked(t *testing.T) {
	d := newDen(t)
	d.fail("ask-1", "Review this.", "too large")
	d.look()
	got := report(t, d.s).Cases
	if len(got) != 1 || got[0].Card != "" || len(d.asked) != 0 {
		t.Fatal(got)
	}
	key := got[0].Key
	if code := tap(t, d.s, "cross-site", key); code != http.StatusForbidden {
		t.Error(code)
	}
	if code := tap(t, d.s, "same-origin", "gone"); code != http.StatusNotFound {
		t.Error(code)
	}
	// A page from an earlier time that this happened opens nothing now.
	if code := send(t, d.s, "same-origin", url.Values{"key": {key}, "found": {"1"}}); code != http.StatusNotFound {
		t.Error(code)
	}
	d.tasks.submit = errors.New("broken")
	if code := tap(t, d.s, "same-origin", key); code != http.StatusServiceUnavailable {
		t.Error(code)
	}
	d.tasks.submit = nil
	for range 2 {
		if code := tap(t, d.s, "same-origin", key); code != http.StatusSeeOther {
			t.Error(code)
		}
	}
	// It was not asked in the box, so there is nothing to try again as it was.
	id, brief := d.card()
	if optionKeys(brief) != "fix no" {
		t.Fatal(brief)
	}
	d.answer(id, &decisionv1.Response{Text: "what is this?"})
	d.look()
	if again, _ := d.card(); again == id {
		t.Fatal(again)
	}
}

func TestARequestIsStartedOnceUnderItsName(t *testing.T) {
	d := newDen(t)
	ask := func(commit, wish string) error {
		return propose.Asker(d.tasks, strings.Repeat(commit, 40))(t.Context(), "wish-"+strings.Repeat("a", 26), wish)
	}
	if err := ask("a", "A wish."); err != nil {
		t.Fatal(err)
	}
	// A later version of the server asks at its own commit, for the same request.
	if err := ask("b", "A wish."); err != nil {
		t.Fatal(err)
	}
	if err := ask("b", "Another wish."); err == nil {
		t.Fatal("one name took two wishes")
	}
}

func TestACardShowsWhatTheLastAttemptSaid(t *testing.T) {
	d := newDen(t)
	wish := propose.NewWishKey()
	if err := propose.Ask(t.Context(), d.tasks, wish, strings.Repeat("a", 40), "A wish."); err != nil {
		t.Fatal(err)
	}
	claimed, err := d.tasks.Claim(t.Context(), connect.NewRequest(&taskv1.ClaimRequest{Worker: "w", Offers: []*taskv1.Offer{{
		Contract: propose.Propose.Name, ContractVersion: propose.Propose.Version, Implementation: "i", ImplementationVersion: "1",
	}}}))
	if err == nil {
		_, err = d.tasks.Finish(t.Context(), connect.NewRequest(&taskv1.FinishRequest{Lease: claimed.Msg.Lease,
			Result: &taskv1.FinishRequest_RetryBecause{RetryBecause: "the `model` stopped"}}))
	}
	if err != nil {
		t.Fatal(err)
	}
	d.exec(`INSERT INTO troubles (key, title, task, found_at, seen_at, quiet)
		SELECT 'cause|x|x', 'Title', $1, now(), at, true FROM trouble_looks`, wish)
	tap(t, d.s, "same-origin", "cause|x|x")
	if _, brief := d.card(); brief.Sections[0].Text != "the model stopped" {
		t.Fatal(brief.Sections[0].Text)
	}
}

func TestAnotherTaskIsNoCardAndAnAnswerStaysGiven(t *testing.T) {
	d := newDen(t)
	d.fail("ask-1", "Review this.", "too large")
	d.look()
	key := report(t, d.s).Cases[0].Key
	tap(t, d.s, "same-origin", key)
	// Something else under the name of the card is not taken for it.
	d.exec("UPDATE troubles SET card = '', rounds = 0")
	d.tasks.other = true
	if code := tap(t, d.s, "same-origin", key); code != http.StatusServiceUnavailable {
		t.Error(code)
	}
	d.tasks.other = false
	tap(t, d.s, "same-origin", key)
	id, _ := d.card()
	d.answer(id, &decisionv1.Response{Choice: "no"})
	d.look()
	if code := tap(t, d.s, "same-origin", key); code != http.StatusConflict || len(report(t, d.s).Cases) != 0 {
		t.Error(code)
	}
}

func TestEachKindOfTroubleIsPutPlainly(t *testing.T) {
	d := newDen(t)
	wish := propose.NewWishKey()
	d.fail(wish, "A wish.", "broke")
	d.look()
	d.exec("DELETE FROM troubles")
	for key, want := range map[string]string{
		"stuck|month":       "no",
		"stuck|cap|" + wish: "again no",
		"stuck|untaken|x":   "fix no",
		"stuck|wait|a worker whose Claude login works": "no",
		"stuck|wait|the usage limit to reset":          "fix no",
		"cause|x|broke":                                "fix no",
		"copy|public":                                  "no",
		"disk|low":                                     "no",
	} {
		d.exec(`INSERT INTO troubles (key, title, task, found_at, seen_at, quiet)
			SELECT $1, 'Title', $2, now(), at, true FROM trouble_looks`, key, wish)
		if code := tap(t, d.s, "same-origin", key); code != http.StatusSeeOther {
			t.Fatal(key, code)
		}
		var id string
		if err := d.pool.QueryRow(t.Context(), "SELECT card FROM troubles WHERE key = $1", key).Scan(&id); err != nil {
			t.Fatal(err)
		}
		got, err := d.tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
		if err != nil {
			t.Fatal(err)
		}
		asked := &decisionv1.DecideRequest{}
		if err := got.Msg.Task.CompleteInput.UnmarshalTo(asked); err != nil || optionKeys(asked.Brief) != want {
			t.Error(key, optionKeys(asked.Brief), err)
		}
		d.exec("DELETE FROM troubles")
	}
}

func TestTheCardOfATroubleThatWentAwayIsWithdrawn(t *testing.T) {
	d := newDen(t)
	d.fail("ask-1", "Review this.", "too large")
	d.look()
	key := report(t, d.s).Cases[0].Key
	tap(t, d.s, "same-origin", key)
	id, _ := d.card()
	state := func() taskv1.State {
		got, err := d.tasks.TaskServiceClient.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
		if err != nil {
			t.Fatal(err)
		}
		return got.Msg.Task.State
	}
	// The same card under a case that no look finds any more.
	d.exec("UPDATE troubles SET key = 'gone', seen_at = seen_at - interval '1 hour'")
	d.s.Settle = time.Hour
	d.look()
	if state() != taskv1.State_STATE_READY {
		t.Fatal("a server that has just started withdrew it")
	}
	d.s.Settle = 0
	d.tasks.cancel = errors.New("broken")
	d.look()
	d.tasks.cancel = nil
	d.look()
	if state() != taskv1.State_STATE_CANCELLED {
		t.Fatal(state())
	}
	// A card that somebody cancelled is let go of.
	d.exec("UPDATE troubles SET card = $1, seen_at = now() WHERE key = 'gone'", id)
	d.look()
	var card string
	if err := d.pool.QueryRow(t.Context(), "SELECT card FROM troubles WHERE key = 'gone'").Scan(&card); err == nil && card != "" {
		t.Fatal(card)
	}
}

func TestACardThatFailsStopsNothing(t *testing.T) {
	d := newDen(t)
	wish := propose.NewWishKey()
	d.fail(wish, "A wish.", "broke")
	broken := errors.New("broken")
	// The card cannot be asked for, and the look succeeds all the same.
	d.tasks.submit = broken
	d.look()
	d.tasks.submit, d.tasks.unread = nil, wish
	d.look() // Nor can what it is about be read.
	d.tasks.unread = ""
	broke := func(text string) { // Each of these fails inside a look or a tap.
		s := d.service(dbtest.Breaking(t, d.pool, text))
		if err := s.Look(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	broke("SELECT key, title, task")
	broke("SET card")
	d.look() // What was asked and not noted is noted.
	d.card()
	d.tasks.get = broken
	d.look()
	// The card of a case that gets no look at what it is about.
	d.exec("UPDATE troubles SET card = '', rounds = 0")
	d.look()
	d.tasks.get = nil
	// Nor can what it is about be read, for a card or for an answer.
	d.tasks.unread = wish
	d.look()
	d.tasks.unread = ""
	d.look()
	id, _ := d.card()
	d.answer(id, &decisionv1.Response{Choice: "fix"})
	d.s.Ask = func(context.Context, string, string) error { return broken }
	d.look()
	if got := report(t, d.s).Cases; len(got) != 1 {
		t.Fatal("an answer that could not be acted on was lost", got)
	}
	if code := tap(t, d.service(dbtest.Breaking(t, d.pool, "SET card")), "same-origin", "ended|"+wish); code != http.StatusSeeOther {
		t.Error("an open card", code)
	}
	d.exec("UPDATE troubles SET card = ''")
	if code := tap(t, d.service(dbtest.Breaking(t, d.pool, "SET card")), "same-origin", "ended|"+wish); code != http.StatusServiceUnavailable {
		t.Error(code)
	}
}

func TestAnAnswerThatBeatsTheWithdrawalIsKept(t *testing.T) {
	d := newDen(t)
	d.fail(propose.NewWishKey(), "A wish.", "broke")
	d.look()
	id, _ := d.card()
	d.exec("UPDATE troubles SET key = 'gone', seen_at = seen_at - interval '1 hour'")
	d.tasks.onCancel = func() { d.answer(id, &decisionv1.Response{Choice: "again"}) }
	d.look()
	d.tasks.onCancel = nil
	d.look()
	if len(d.asked) != 1 {
		t.Fatal(d.asked)
	}
}

func TestACardOffersOnlyWhatCanBeDone(t *testing.T) {
	d := newDen(t)
	d.s.NoRequests = true
	d.fail(propose.NewWishKey(), "A wish.", "broke")
	d.look()
	if _, brief := d.card(); optionKeys(brief) != "no" || strings.Contains(brief.Summary, "GitHub") {
		t.Fatal(brief)
	}
}

func TestAStepThatIsHeldCanStillBeTriedAgain(t *testing.T) {
	d := newDen(t)
	wish := propose.NewWishKey()
	d.fail(wish, "A wish.", "broke")
	d.look()
	d.exec("DELETE FROM troubles")
	// The case is of a step, and what was asked is what its request was given.
	claimable := wish + "/step"
	d.exec(`INSERT INTO troubles (key, title, task, found_at, seen_at, quiet)
		SELECT 'stuck|cap|x', 'Title', $1, now(), at, true FROM trouble_looks`, claimable)
	d.tasks.step = claimable
	d.tasks.unread = wish
	if code := tap(t, d.s, "same-origin", "stuck|cap|x"); code != http.StatusServiceUnavailable {
		t.Fatal(code)
	}
	d.tasks.unread = ""
	if code := tap(t, d.s, "same-origin", "stuck|cap|x"); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	var id string
	if err := d.pool.QueryRow(t.Context(), "SELECT card FROM troubles").Scan(&id); err != nil {
		t.Fatal(err)
	}
	got, err := d.tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
	if err != nil {
		t.Fatal(err)
	}
	asked := &decisionv1.DecideRequest{}
	if err := got.Msg.Task.CompleteInput.UnmarshalTo(asked); err != nil || optionKeys(asked.Brief) != "again no" {
		t.Fatal(asked.Brief, err)
	}
	// A page from before the case went away asks for nothing.
	d.exec("UPDATE troubles SET card = '', seen_at = seen_at - interval '1 hour'")
	if code := tap(t, d.s, "same-origin", "stuck|cap|x"); code != http.StatusNotFound {
		t.Fatal(code)
	}
}

func TestACardIsNotedOnlyOnTheCaseThatItWasMadeFor(t *testing.T) {
	d := newDen(t)
	d.fail("ask-1", "Review this.", "too large")
	d.look()
	key := report(t, d.s).Cases[0].Key
	// The case happens anew while its card is asked.
	d.tasks.onSubmit = func() { d.exec("UPDATE troubles SET found_at = found_at + interval '1 second'") }
	tap(t, d.s, "same-origin", key)
	d.tasks.onSubmit = nil
	var card, state string
	if err := d.pool.QueryRow(t.Context(), "SELECT card FROM troubles").Scan(&card); err != nil || card != "" {
		t.Fatal(card, err)
	}
	if err := d.pool.QueryRow(t.Context(), "SELECT state FROM tasks WHERE id LIKE 'trouble-%'").Scan(&state); err != nil {
		t.Fatal(state, err)
	}
	// Another server notes the same card first.
	d.tasks.onSubmit = func() {
		d.exec("UPDATE troubles SET rounds = rounds + 1")
	}
	broken := d.service(dbtest.Breaking(t, d.pool, "SELECT EXISTS (SELECT FROM troubles WHERE card"))
	if code := tap(t, broken, "same-origin", key); code != http.StatusServiceUnavailable {
		t.Error(code)
	}
}

func TestACardThatIsPutOffDoesNotComeForATroubleThatWent(t *testing.T) {
	d := newDen(t)
	d.fail(propose.NewWishKey(), "A wish.", "broke")
	d.look()
	id, _ := d.card()
	d.answer(id, &decisionv1.Response{Defer: true})
	d.exec("UPDATE troubles SET key = 'gone', seen_at = seen_at - interval '1 hour'")
	d.look()
	var card string
	if err := d.pool.QueryRow(t.Context(), "SELECT card FROM troubles WHERE key = 'gone'").Scan(&card); err != nil || card != "" {
		t.Fatal(card, err)
	}
}

func TestALongRequestWithALongNoteStillStarts(t *testing.T) {
	d := newDen(t)
	d.s.Ask = propose.Asker(d.tasks, strings.Repeat("a", 40))
	d.fail(propose.NewWishKey(), strings.Repeat("w", 4000), "broke")
	d.look()
	id, _ := d.card()
	d.answer(id, &decisionv1.Response{Choice: "again", Text: strings.Repeat("n", 4000)})
	d.look()
	if got := report(t, d.s).Cases; len(got) != 0 {
		t.Fatal(got)
	}
}

func TestAReleaseThatWasNotKeptGetsACard(t *testing.T) {
	d := newDen(t)
	d.look() // The very first look tells nothing.
	for went, want := range map[string]string{
		"abcdef012345 ":         "abcdef012345 was not kept: it did not start",
		"0123456789ab /trouble": "0123456789ab was not kept: its page /trouble did not load",
	} {
		d.s.WentBack = went
		d.look()
		if !slices.ContainsFunc(report(t, d.s).Cases, func(c trouble.Open) bool { return strings.HasSuffix(c.Title, want) }) {
			t.Errorf("no case says %q", want)
		}
	}
}

// A backup that cannot be restored is for the owner, and for no task.
func TestABackupThatCannotBeRestoredGetsACard(t *testing.T) {
	d := newDen(t)
	d.look() // The very first look tells nothing.
	d.s.Unproven = "20270102T000000Z-abcdef012345"
	d.look()
	_, card := d.card()
	if want := "could not be restored"; !strings.Contains(card.Title, want) || !strings.Contains(card.Summary, "scripts/den.sh check") {
		t.Errorf("the card says %q and %q", card.Title, card.Summary)
	}
}

// The copy of Knowledge is about no task, and only the owner can repair it.
func TestACopyThatDoesNotArriveHasACardThatSaysWhatToDo(t *testing.T) {
	d := newDen(t)
	note := func(outcome string) {
		t.Helper()
		if err := knowledge.RecordSent(t.Context(), d.pool, outcome); err != nil {
			t.Fatal(err)
		}
		d.look()
	}
	note(knowledge.Arrived)
	note(knowledge.VersionsLost)

	if _, b := d.card(); !strings.Contains(b.Title, "has lost something") || !strings.Contains(b.Summary, "den.sh knowledge-backup start-over") ||
		optionKeys(b) != "no" || len(b.Links) != 0 {
		t.Errorf("the card is %v", b)
	}
	// It goes once a copy has arrived.
	note(knowledge.Arrived)
	if cases := report(t, d.s).Cases; len(cases) != 0 {
		t.Errorf("still open: %+v", cases)
	}
}

// A disk that gets full is about no task, and only the owner can make room.
func TestALowDiskHasACardThatSaysWhatToDo(t *testing.T) {
	d := newDen(t)
	// As a look left it: this one cannot read the size, so the case stays.
	d.exec(`INSERT INTO troubles (key, title, task, found_at, seen_at, quiet)
		SELECT 'disk|low', 'Only 9% is left', '', now(), at, false FROM trouble_looks`)
	d.look()

	_, b := d.card()

	if b.Title != "Only 9% is left" || optionKeys(b) != "no" || len(b.Links) != 0 || strings.Contains(b.Summary, "GitHub") {
		t.Errorf("the card is %v", b)
	}
	for _, part := range []string{"If nothing is done", "docker system df", "sudo du -xh --max-depth=2 / | sort -h | tail -20",
		"make the disk larger at your provider", "monthly bill"} {
		if !strings.Contains(b.Summary, part) {
			t.Errorf("%q lacks %q", b.Summary, part)
		}
	}
}

// The signal to the watcher outside goes on too, since the look succeeds.
func TestWhatIsNotKnownOfTheCopyHidesNoOtherTrouble(t *testing.T) {
	d := newDen(t)
	d.fail("wish-other", "A wish.", "broke")
	d.s = d.service(dbtest.Breaking(t, d.pool, "FROM knowledge_sent"))

	d.look()

	var got []string
	for _, c := range report(t, d.s).Cases {
		got = append(got, c.Key)
	}
	slices.Sort(got)
	if want := []string{"copy|unknown", "ended|wish-other"}; !slices.Equal(got, want) {
		t.Errorf("cases %q, want %q", got, want)
	}
}
