package trouble

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/work"
)

// A case has a card: a decision like any other, so that the pages, the buttons, the
// record of who pressed and the alert are those of decisions. Its text is made here
// by rules, without a model: what is wrong may be what keeps a model from answering.
const (
	// CardPath is where the Trouble page asks for the card of a case.
	CardPath = "/trouble/card"
	// cardWait is how long the fixed alert of a case waits for its card.
	cardWait = 5 * time.Minute
	// settle is how long a server runs before it asks or cancels a card by itself.
	// Until then an upgrade may go back, which it can only if nothing was written.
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
		case c.Current && !c.Quiet && c.Rounds == 0 && settled:
			err = s.ask(ctx, c, false)
		default:
			continue
		}
		if err != nil {
			s.failed(ctx, c.Key, err)
		}
	}
}

// failed logs only the code: an error can hold the server's address.
func (s *Service) failed(ctx context.Context, key string, err error) {
	s.log.WarnContext(ctx, "trouble: a card failed", "case", key, "code", connect.CodeOf(err).String())
}

// follow acts on the card of a case.
func (s *Service) follow(ctx context.Context, c row, settled bool) error {
	got, err := s.tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: c.Card}))
	if err != nil {
		return err
	}
	switch got.Msg.Task.State {
	case taskv1.State_STATE_SUCCEEDED:
	case taskv1.State_STATE_FAILED, taskv1.State_STATE_CANCELLED:
		return s.settleCard(ctx, c, "")
	default:
		if c.Current || !settled {
			return nil
		}
		// What it asks about went away.
		_, err := s.tasks.Cancel(ctx, connect.NewRequest(&taskv1.CancelRequest{Id: c.Card, Reason: "the trouble went away"}))
		if err != nil {
			return err
		}
		return s.settleCard(ctx, c, "")
	}
	answer := &decisionv1.Response{}
	// The scheduler takes only a Response as the answer of this contract.
	_ = got.Msg.Task.GetOutcome().GetValue().UnmarshalTo(answer)
	switch {
	case answer.Choice == dismiss:
		return s.settleCard(ctx, c, dismiss)
	case answer.Choice == again || answer.Choice == fix:
		if err := s.act(ctx, c, answer); err != nil {
			return err
		}
		return s.settleCard(ctx, c, answer.Choice)
	case answer.Defer:
		return s.settleCard(ctx, c, "")
	}
	// Asked for more, or said something without a button: the card comes again.
	return s.ask(ctx, c, true)
}

// settleCard closes a card and notes what the owner chose, unless another server did first.
func (s *Service) settleCard(ctx context.Context, c row, handled string) error {
	_, err := s.pool.Exec(ctx, "UPDATE troubles SET card = '', handled = $3 WHERE key = $1 AND card = $2",
		c.Key, c.Card, handled)
	return err
}

// act starts what a button stands for, as a request from the box would. The name of
// the request follows from the card, so that it starts once.
func (s *Service) act(ctx context.Context, c row, answer *decisionv1.Response) error {
	asked, err := s.about(ctx, c)
	if err != nil {
		return err
	}
	wish := asked.wish
	if answer.Choice == fix || wish == "" {
		wish = "Something in Denden went wrong and needs a repair: " + c.Title +
			"\n\nWhat happened:\n" + asked.happened +
			"\n\nStop it from happening again, or say why it should stay."
	}
	if answer.Text != "" {
		wish += "\n\nThe owner adds: " + answer.Text
	}
	return s.Ask(ctx, "wish-"+name(c.Card + answer.Choice)[:26], short(wish, 3900))
}

// subject is what a case is about.
type subject struct {
	// wish is what the owner asked in the box, if the case is about that.
	wish     string
	happened string
}

func (s *Service) about(ctx context.Context, c row) (subject, error) {
	about := subject{happened: c.Title}
	got, err := s.tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: c.Task}))
	if err != nil {
		return subject{}, err
	}
	t := got.Msg.Task
	asked := &proposalv1.ProposeRequest{}
	if owners(t.Id) && t.GetInput().UnmarshalTo(asked) == nil {
		about.wish = asked.Wish
	}
	if why := t.GetOutcome().GetFailure().GetExplanation(); why != "" {
		about.happened = plain(why)
	} else if n := len(t.Attempts); n > 0 && t.Attempts[n-1].Explanation != "" {
		about.happened = plain(t.Attempts[n-1].Explanation)
	}
	return about, nil
}

// ask puts a case in front of the owner.
func (s *Service) ask(ctx context.Context, c row, more bool) error {
	id := "trouble-" + name(fmt.Sprintf("%s|%d|%d", c.Key, c.FoundAt.UnixNano(), c.Rounds))[:26]
	// A card that was asked and not noted is noted, whatever it says by now.
	_, err := s.tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: id}))
	if connect.CodeOf(err) == connect.CodeNotFound {
		var about subject
		if about, err = s.about(ctx, c); err != nil {
			return err
		}
		_, err = work.Submit(ctx, work.Client{Tasks: s.tasks}, id, decision.Decide,
			&decisionv1.DecideRequest{Brief: brief(c, about, more)})
	}
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, "UPDATE troubles SET card = $3, rounds = rounds + 1 WHERE key = $1 AND card = $2",
		c.Key, c.Card, id)
	return err
}

// brief says what is wrong in plain words, what it means, and what can be done.
func brief(c row, about subject, more bool) *decisionv1.Brief {
	tryAgain := &decisionv1.Option{Key: again, Label: "Try again"}
	repair := &decisionv1.Option{Key: fix, Label: "Let Denden fix it"}
	leave := &decisionv1.Option{Key: dismiss, Label: "Not a problem"}
	b := &decisionv1.Brief{Title: c.Title, Summary: "Denden saw this and cannot tell whether it matters. " +
		"I suggest letting it propose a repair.", Options: []*decisionv1.Option{repair, leave}}
	kind, _, _ := strings.Cut(strings.TrimPrefix(c.Key, "stuck|"), "|")
	switch kind {
	case "ended":
		b.Title, b.Summary = "A request gave nothing", "It ended without a result. I suggest letting Denden propose a repair."
		if about.wish != "" {
			b.Title = "Your request gave nothing"
			b.Summary = "You asked: “" + short(about.wish, 200) + "”. It ended without a result. " +
				"Try again, or let Denden propose a repair if it would only fail the same way."
			b.Options = []*decisionv1.Option{tryAgain, repair, leave}
		}
	case "month":
		b.Title, b.Summary = "The month's budget is used up", "No paid work starts until the budget is raised on the server "+
			"or the month ends. Only you can raise it."
	case "cap":
		b.Title, b.Summary = "A request has used all it may spend", "It cannot go on. Ask it again as a new request, or leave it."
		if about.wish != "" {
			b.Options = []*decisionv1.Option{tryAgain, leave}
		}
	case "untaken":
		b.Title, b.Summary = "Part of Den is not running", "Some work has no worker to do it, so it waits. "+
			"I suggest letting Denden propose a repair."
	case "wait":
		b.Title, b.Summary = "Work is waiting on something outside Den", "If it is a sign-in, only you can renew it, on the server."
	}
	b.Sections = []*decisionv1.Section{{Heading: "What happened", Text: short(about.happened, 4000)}}
	if c.Task != "" {
		b.Links = []*decisionv1.Link{{Label: "The work it is about", Target: &decisionv1.Link_Task{Task: c.Task}}}
	}
	if more {
		b.Reply = "Open What happened and the work itself for all there is. I act only on a button; " +
			"words you type beside one go with it."
	}
	return b
}

// plain takes the marks of Markdown out of a text that is shown as it is.
func plain(text string) string {
	return strings.NewReplacer("**", "", "`", "", "### ", "", "## ", "").Replace(text)
}

// short cuts a text to at most so many bytes, between characters.
func short(text string, most int) string {
	if len(text) <= most {
		return text
	}
	cut := most - len("…")
	for !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "…"
}

// name makes a fixed name of a text, in the letters of the keys of requests.
func name(text string) string {
	sum := sha256.Sum256([]byte(text))
	return strings.ToLower(base32.StdEncoding.EncodeToString(sum[:]))
}

// CardHandler gives a case its card when the owner asks on the Trouble page.
func (s *Service) CardHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Sec-Fetch-Site") != "same-origin" {
			http.Error(w, "Ask on Denden's own page, over https or on its machine.", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
		// Query reports its own failure through the rows it returns.
		found, _ := s.pool.Query(r.Context(), rows+` WHERE key = $2`, gap.Seconds(), r.PostFormValue("key"))
		c, err := pgx.CollectExactlyOneRow(found, pgx.RowToStructByPos[row])
		if errors.Is(err, pgx.ErrNoRows) {
			http.Error(w, "That trouble is gone. Go back and reload.", http.StatusNotFound)
			return
		}
		if err == nil && c.Card == "" {
			// Asking again for one that was answered makes it open again.
			if _, err = s.pool.Exec(r.Context(), "UPDATE troubles SET handled = '' WHERE key = $1", c.Key); err == nil {
				err = s.ask(r.Context(), c, false)
			}
		}
		if err != nil {
			s.failed(r.Context(), c.Key, err)
			http.Error(w, "Denden could not make the card. Go back and try again.", http.StatusServiceUnavailable)
			return
		}
		http.Redirect(w, r, "/for-you", http.StatusSeeOther)
	})
}
