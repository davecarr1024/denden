package trouble

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/work"
)

// A case has a card: a decision like any other, so that the pages, the buttons, the
// record of who pressed and the alert are those of decisions. Its text is made here
// by rules, without a model: what is wrong may be what keeps a model from answering.
const (
	// CardPrefix begins the name of each card, which tells it from other decisions.
	CardPrefix = "trouble-"
	// CardPath is where the Trouble page asks for the card of a case.
	CardPath = "/trouble/card"
	// cardWait is how long the fixed alert of a case waits for its card.
	cardWait = 5 * time.Minute
	// settle is how long a server runs before it asks or cancels a card by itself.
	// Until then an upgrade may go back, which it can only if nothing was written:
	// it asks, cancels, and acts on nothing.
	settle = 10 * time.Minute

	again   = "again"
	fix     = "fix"
	dismiss = "no"
)

// row is a case with its card.
type row struct {
	Key, Title, Task string
	FoundAt          time.Time
	Card             string
	Rounds           int
	Handled          string
	Quiet, Current   bool
}

const rows = `SELECT key, title, task, found_at, card, rounds, handled, quiet,
	seen_at >= (SELECT at FROM trouble_looks) - make_interval(secs => $1) FROM troubles`

// cards asks for the cards that are due, and acts on those that are answered. A case
// that fails is logged and keeps the others and the watch going.
func (s *Service) cards(ctx context.Context) {
	// Query reports its own failure through the rows it returns.
	found, _ := s.pool.Query(ctx, rows+` WHERE handled = '' ORDER BY key`, gap.Seconds())
	cases, err := pgx.CollectRows(found, pgx.RowToStructByPos[row])
	if err != nil {
		s.failed(ctx, "", err)
		return
	}
	settled := time.Since(s.started) >= s.Settle
	for _, c := range cases {
		switch {
		case c.Card != "":
			err = s.follow(ctx, c, settled)
		// Once the plain alert is due, a card would tell of the case a second time.
		case c.Current && !c.Quiet && c.Rounds == 0 && settled && time.Since(s.due(c.FoundAt)) < cardWait:
			err = s.ask(ctx, c, false)
		default:
			continue
		}
		if err != nil {
			s.failed(ctx, c.Key, err)
		}
	}
}

// due is when the card of a case found at a time could first be asked: a server
// that has just started asks none until it has settled.
func (s *Service) due(found time.Time) time.Time {
	if settled := s.started.Add(s.Settle); settled.After(found) {
		return settled
	}
	return found
}

// failed logs only the code: an error can hold the server's address. A case's key
// holds words of what went wrong, so it is named by its rule and a sum of it.
func (s *Service) failed(ctx context.Context, key string, err error) {
	rule, _, _ := strings.Cut(key, "|")
	s.log.WarnContext(ctx, "trouble: a card failed", "rule", rule, "case", name(key)[:12], "code", connect.CodeOf(err).String())
}

// follow acts on the card of a case. Until the server has settled, it writes
// nothing but what it keeps about troubles.
func (s *Service) follow(ctx context.Context, c row, settled bool) error {
	got, err := s.tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: c.Card}))
	if err != nil {
		return err
	}
	card := got.Msg.Task
	switch card.State {
	case taskv1.State_STATE_SUCCEEDED:
	case taskv1.State_STATE_FAILED, taskv1.State_STATE_CANCELLED:
		return s.settleCard(ctx, c, "")
	default:
		if c.Current || !settled {
			return nil
		}
		// What it asks about went away.
		cancelled, err := s.tasks.Cancel(ctx, connect.NewRequest(&taskv1.CancelRequest{Id: c.Card, Reason: "the trouble went away"}))
		if err != nil {
			return err
		}
		// Somebody can have answered meanwhile: the next look takes the answer.
		if cancelled.Msg.Task.State != taskv1.State_STATE_CANCELLED {
			return nil
		}
		return s.settleCard(ctx, c, "")
	}
	asked, answer := &decisionv1.DecideRequest{}, &decisionv1.Response{}
	// The scheduler holds each to the types of the contract.
	_ = card.GetCompleteInput().UnmarshalTo(asked)
	_ = card.GetOutcome().GetValue().UnmarshalTo(answer)
	choice := answer.Choice // The scheduler takes only one of the options that were shown.
	switch {
	case choice == dismiss:
		return s.settleCard(ctx, c, dismiss)
	case !settled:
		return nil
	case choice != "":
		anew, err := s.actOnce(ctx, c, asked.Brief, choice, answer.Text)
		if err != nil {
			return err
		}
		if anew && c.Current {
			return s.ask(ctx, c, false)
		}
		return s.settleCard(ctx, c, choice)
	}
	// Put off, asked for more, or said something without a button: the card comes
	// again, after all that wait already, if the case still holds.
	if !c.Current {
		return s.settleCard(ctx, c, "")
	}
	return s.ask(ctx, c, !answer.Defer)
}

// settleCard closes a card and notes what was chosen, unless another server did first.
// The mark of an answered cause is seen at no end of time, so that no server forgets
// it as an old case, also not one from before there were marks.
func (s *Service) settleCard(ctx context.Context, c row, handled string) error {
	answered := ""
	if why, ofCause := causeOf(c.Key); ofCause && handled != "" {
		answered = s.answeredKey(why)
	}
	_, err := s.pool.Exec(ctx, `WITH settled AS (
			UPDATE troubles SET card = '', handled = $3::text WHERE key = $1 AND card = $2 RETURNING key)
		INSERT INTO troubles (key, title, task, found_at, seen_at, quiet, handled)
		SELECT $4::text, '', '', now(), 'infinity'::timestamptz, true, $3::text FROM settled WHERE $4::text <> ''
		ON CONFLICT (key) DO NOTHING`,
		c.Key, c.Card, handled, answered)
	return err
}

// The headings under which a card holds what a button acts on.
const (
	whatAsked    = "What you asked"
	whatHappened = "What happened"
)

// act starts what a button stands for, as a request from the box would. It takes
// all from the card, so that it does what the card showed, however the case has
// changed, and starts it once.
func (s *Service) act(ctx context.Context, card string, b *decisionv1.Brief, choice, added string) error {
	shown := map[string]string{}
	for _, section := range b.Sections {
		shown[section.Heading] = section.Text
	}
	// What the owner wrote is never cut: only what Denden saw is.
	wish := shown[whatAsked]
	if choice == fix {
		wish = repairWish(b.Title, shown[whatHappened])
	}
	if added != "" {
		wish += "\n\nAlso said: " + added
	}
	prefix := "wish-"
	if choice == fix {
		prefix = repairPrefix
	}
	return s.Ask(ctx, prefix+name(card + choice)[:26], wish)
}

// repairWish words the request for a repair of what a card shows.
func repairWish(title, happened string) string {
	return "Something in Denden went wrong and needs a repair: " + title +
		"\n\nWhat happened:\n" + cut(happened, 3000) +
		"\n\nStop it from happening again, or say why it should stay."
}

// subject is what a case is about.
type subject struct {
	// wish is what the owner asked in the box, if the case is about that.
	wish     string
	happened string
	// underWay is the task of the repair of its cause that Denden asked for by
	// itself and that goes on, if one does.
	underWay string
}

func (s *Service) about(ctx context.Context, c row) (subject, error) {
	if strings.HasPrefix(c.Key, short) {
		return s.aboutShort(ctx, c)
	}
	about := subject{happened: c.Title}
	if c.Task == "" {
		return about, nil // It is not about any work.
	}
	got, err := s.tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: c.Task}))
	if err != nil {
		return subject{}, err
	}
	t := got.Msg.Task
	if root := task.Root(t.Id); propose.FromBox(root) {
		// What was asked is what the request was given, also when a step of it is held.
		request := t
		if root != t.Id {
			got, err := s.tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: root}))
			if err != nil {
				return subject{}, err
			}
			request = got.Msg.Task
		}
		asked := &proposalv1.ProposeRequest{}
		if request.GetInput().UnmarshalTo(asked) == nil {
			about.wish = asked.Wish
		}
	}
	if why := t.GetOutcome().GetFailure().GetExplanation(); why != "" {
		about.happened = plain(why)
	} else if n := len(t.Attempts); n > 0 && t.Attempts[n-1].Explanation != "" {
		about.happened = plain(t.Attempts[n-1].Explanation)
	}
	if why, ofCause := causeOf(c.Key); ofCause {
		return s.aboutCause(ctx, c.Task, why, about)
	}
	return about, nil
}

// ask puts a case in front of the owner.
func (s *Service) ask(ctx context.Context, c row, more bool) error {
	id := CardPrefix + name(fmt.Sprintf("%s|%d|%d", c.Key, c.FoundAt.UnixNano(), c.Rounds))[:26]
	// A card that was asked and not noted is noted, whatever it says by now.
	found, err := s.tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: id}))
	if err == nil && found.Msg.Task.Contract != decision.Decide.Name {
		return connect.NewError(connect.CodeAlreadyExists, errors.New("another task has the name of the card"))
	}
	if connect.CodeOf(err) == connect.CodeNotFound {
		var about subject
		if about, err = s.about(ctx, c); err != nil {
			return err
		}
		shown := s.brief(c, about, more)
		if s.NoRequests && slices.ContainsFunc(shown.Options, startsWork) {
			// Only leaving it is left: a request needs the commit of the server.
			shown = s.brief(c, subject{happened: about.happened}, more)
			shown.Options = []*decisionv1.Option{{Key: dismiss, Label: "Not a problem"}}
			shown.Summary = strings.TrimSuffix(shown.Summary, " "+propose.BoxWarning)
		}
		client := work.Client{Tasks: s.tasks, Origin: &taskv1.Origin{Kind: "denden"}}
		_, err = work.Submit(ctx, client, id, decision.Decide,
			&decisionv1.DecideRequest{Brief: shown})
	}
	if err != nil {
		return err
	}
	// Only to the case as it was read: the same time that it happened, and no card since.
	done, err := s.pool.Exec(ctx, `UPDATE troubles SET card = $3, rounds = rounds + 1
		WHERE key = $1 AND card = $2 AND found_at = $4 AND rounds = $5`, c.Key, c.Card, id, c.FoundAt, c.Rounds)
	if err != nil || done.RowsAffected() == 1 {
		return err
	}
	// Another server noted it, or the case has changed and the card is nobody's.
	var noted bool
	if err := s.pool.QueryRow(ctx, "SELECT EXISTS (SELECT FROM troubles WHERE card = $1)", id).Scan(&noted); err != nil || noted {
		return err
	}
	_, err = s.tasks.Cancel(ctx, connect.NewRequest(&taskv1.CancelRequest{Id: id, Reason: "the case changed"}))
	return err
}

// brief says what is wrong in plain words, what it means, and what can be done.
func (s *Service) brief(c row, about subject, more bool) *decisionv1.Brief {
	tryAgain := &decisionv1.Option{Key: again, Label: "Try again"}
	repair := &decisionv1.Option{Key: fix, Label: "Let Denden fix it"}
	leave := &decisionv1.Option{Key: dismiss, Label: "Not a problem"}
	b := &decisionv1.Brief{Title: c.Title, Summary: "Denden saw this and cannot tell whether it matters. " +
		suggestRepair, Options: []*decisionv1.Option{repair, leave}}
	kind, _, _ := strings.Cut(strings.TrimPrefix(c.Key, "stuck|"), "|")
	switch kind {
	case "ended":
		b.Title, b.Summary = "A request gave nothing", "It ended without a result. "+suggestRepair
		if about.wish != "" {
			b.Title = "Your request gave nothing"
			b.Summary = "You asked: “" + cut(about.wish, 200) + "”. It ended without a result. " + tryOrRepair
			b.Options = []*decisionv1.Option{tryAgain, repair, leave}
		}
	case "month":
		b.Title, b.Summary = "The month's budget holds work back", "Some paid work does not fit in what is left of the "+
			"month's budget, so it waits until the budget is raised or the month ends. "+raiseBudget
		b.Options = []*decisionv1.Option{leave}
	case "cap":
		b.Title, b.Summary = "A request is held by its spending cap", "Part of it needs more than is left of its cap, so that part "+
			"waits. "+askAgain
		if about.wish != "" {
			b.Options = []*decisionv1.Option{tryAgain, leave}
		}
	case "untaken":
		b.Title, b.Summary = "Part of Den is not running", "Some work has no worker to do it, so it waits. "+suggestRepair
	case "wait":
		b.Title, b.Summary = "Work is waiting on something outside Den", "It goes on by itself once that is back."
		if strings.Contains(c.Key, signIn) {
			b.Title, b.Summary = "A sign-in no longer works", renewSignIn
			b.Options = []*decisionv1.Option{leave}
		}
	case "copy":
		b.Title = c.Title // A problem that is not listed keeps what any unknown case says.
		if known, listed := unsents[strings.TrimPrefix(c.Key, sending)]; listed {
			b.Summary, b.Options = known.remedy(), []*decisionv1.Option{leave}
		}
	case "disk":
		b.Title, b.Summary = c.Title, "If nothing is done and the disk fills up, the database stops, and an upgrade "+
			"cannot build or back up. To see what takes the space, run on the server “docker system df” and "+
			"“sudo du -xh --max-depth=2 / | sort -h | tail -20”. "+makeRoom
		b.Options = []*decisionv1.Option{leave}
	}
	if strings.HasPrefix(c.Key, back) {
		b.Title, b.Summary = c.Title, "Den stays on the version before, and does not try this one again. "+suggestRepair
	}
	if about.underWay != "" {
		b.Summary = underWayNote
	}
	b.Sections = []*decisionv1.Section{{Heading: whatHappened, Text: cut(about.happened, 4000)}}
	if about.wish != "" {
		b.Sections = append(b.Sections, &decisionv1.Section{Heading: whatAsked, Text: about.wish})
	}
	if slices.ContainsFunc(b.Options, startsWork) {
		b.Summary += " " + propose.BoxWarning
	}
	if c.Task != "" {
		b.Links = []*decisionv1.Link{{Label: "The work it is about", Target: &decisionv1.Link_Task{Task: c.Task}}}
	}
	if about.underWay != "" {
		b.Links = append(b.Links, &decisionv1.Link{Label: "The repair that goes on", Target: &decisionv1.Link_Task{Task: about.underWay}})
	}
	if more {
		words := "; words you type beside one go with it."
		if about.underWay != "" {
			words = "." // The summary says which words reach nobody.
		}
		b.Reply = "Open What happened and the work itself for all there is. I act only on a button" + words
	}
	// No task and nothing to start: the summary says it all.
	if strings.HasPrefix(c.Key, short) {
		b.Title, b.Sections = c.Title, nil
		b.Summary = about.happened + " Work moves to the other plan where it can, and otherwise waits. " +
			askForLess + " The Stop page stops everything, not only this plan."
		if s.StopPage != "" {
			b.Links = []*decisionv1.Link{{Label: "Stop everything", Target: &decisionv1.Link_Url{Url: s.StopPage}}}
		}
		b.Options = []*decisionv1.Option{{Key: dismiss, Label: "Keep going"}}
		if more {
			b.Reply = "That is all there is. I act only on the button."
		}
	}
	return b
}

// startsWork reports whether a button starts a request.
func startsWork(o *decisionv1.Option) bool { return o.Key != dismiss }

// plain takes the marks of Markdown out of a text that is shown as it is.
func plain(text string) string {
	return strings.NewReplacer("**", "", "`", "", "### ", "", "## ", "").Replace(text)
}

// cut shortens a text to at most so many bytes, between characters.
func cut(text string, most int) string {
	if len(text) <= most {
		return text
	}
	end := most - len("…")
	for !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + "…"
}

// name makes a fixed name of a text, in the letters of the keys of requests.
func name(text string) string {
	sum := sha256.Sum256([]byte(text))
	return strings.ToLower(base32.StdEncoding.EncodeToString(sum[:]))
}

// CardHandler gives a case its card when the owner asks on the Trouble page. The form
// names the case and when it began, as the page showed them: one that has gone, and
// happened again since, is not what the owner asked about.
func (s *Service) CardHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Sec-Fetch-Site") != "same-origin" {
			http.Error(w, "Ask on Denden's own page, over https or on its machine.", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
		// Query reports its own failure through the rows it returns.
		// As on the page, only what the last look saw is current.
		found, _ := s.pool.Query(r.Context(), rows+` WHERE key = $2`, 0, r.PostFormValue("key"))
		c, err := pgx.CollectExactlyOneRow(found, pgx.RowToStructByPos[row])
		if errors.Is(err, pgx.ErrNoRows) {
			http.Error(w, "That trouble is gone. Go back and reload.", http.StatusNotFound)
			return
		}
		// What is over gets no card.
		if err == nil && (!c.Current || strings.HasPrefix(c.Key, overPrefix)) {
			http.Error(w, "That trouble is gone. Go back and reload.", http.StatusNotFound)
			return
		}
		// A page from before the answer opens nothing again.
		if err == nil && c.Handled != "" {
			http.Error(w, "That was answered already. Go back and reload.", http.StatusConflict)
			return
		}
		if err == nil && r.PostFormValue("found") != strconv.FormatInt(c.FoundAt.UnixNano(), 10) {
			http.Error(w, "That trouble is gone. Go back and reload.", http.StatusNotFound)
			return
		}
		if err == nil && c.Card == "" {
			err = s.ask(r.Context(), c, false)
		}
		if err != nil {
			s.failed(r.Context(), c.Key, err)
			http.Error(w, "Denden could not make the card. Go back and try again.", http.StatusServiceUnavailable)
			return
		}
		http.Redirect(w, r, "/for-you", http.StatusSeeOther)
	})
}
