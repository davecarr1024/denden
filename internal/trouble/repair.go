package trouble

import (
	"context"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/task"
)

// A failure that came with a release costs work for each hour that it stays, so
// Denden asks for its repair by itself. It asks for a proposal, which changes
// nothing until a person says yes to it.
const (
	// releasePrefix begins the name of such a request, and of its steps.
	releasePrefix = repairPrefix + "release-"
	// stepMark is in the name of a step, after the name of its request.
	stepMark = "-step-"
	// answeredPrefix begins the key of a row that is no case. It keeps that somebody
	// dismissed or acted on a cause, which may come back under another key.
	answeredPrefix = "answered|"
	// apart is the least time from one such request to the next.
	apart = 24 * time.Hour
	// repairLock is held while a repair of a cause is looked for and asked.
	repairLock = 7310023
	// underWayNote is what a card says while the repair of its cause goes on.
	underWayNote = "Denden has already asked for a repair of this, and it goes on. Until it ends, " +
		"Let Denden fix it starts no second one, and words typed beside that button reach nobody."
)

// causeOf returns the cause of the case of a key, if it is the case of a cause.
func causeOf(key string) (string, bool) {
	rest, ok := strings.CutPrefix(key, causePrefix)
	_, why, _ := strings.Cut(rest, "|")
	return why, ok
}

// releaseName names the request that Denden starts for a cause, once for each commit.
func releaseName(why, commit string) string {
	return releasePrefix + name(why + "|" + commit)[:26]
}

// byDenden reports whether a request is the proposal of a repair that Denden asked
// for by itself. Its steps are not: a person approved those.
func byDenden(id string) bool {
	return strings.HasPrefix(id, releasePrefix) && !strings.Contains(id, stepMark)
}

func (s *Service) answeredKey(why string) string {
	return answeredPrefix + name(why+"|"+s.Commit)
}

// byItself submits what Denden starts of its own accord, and says so as its origin.
type byItself struct {
	taskv1connect.TaskServiceClient
}

func (b byItself) Submit(ctx context.Context, r *connect.Request[taskv1.SubmitRequest]) (*connect.Response[taskv1.SubmitResponse], error) {
	r.Msg.Origin = &taskv1.Origin{Kind: "denden"}
	return b.TaskServiceClient.Submit(ctx, r)
}

// repair asks for the repair of at most one of the cases that came with the
// release. A failure is logged, and the next look tries again.
func (s *Service) repair(ctx context.Context, cases []Case) {
	fresh := slices.DeleteFunc(slices.Clone(cases), func(c Case) bool { return !c.New })
	if s.NoRequests || time.Since(s.started) < s.Settle || len(fresh) == 0 {
		return
	}
	// The lock lets one server at a time look and ask.
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return s.startRepair(ctx, tx, fresh) })
	if err != nil {
		// Only the code: the error can hold the server's address.
		s.log.WarnContext(ctx, "trouble: a repair could not be started", "code", connect.CodeOf(err).String())
	}
}

func (s *Service) startRepair(ctx context.Context, tx pgx.Tx, fresh []Case) error {
	var locked bool
	if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock($1)", repairLock).Scan(&locked); err != nil || !locked {
		return err
	}
	listed, err := s.tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Roots: true, IdPrefix: releasePrefix}))
	if err != nil {
		return err
	}
	started := map[string]bool{}
	for _, t := range listed.Msg.Tasks {
		started[t.Id] = true
		// An unfinished step of an approved proposal is its repair going on. Only the
		// proposal itself counts for the day. Both times are the database's.
		if !task.Final(t.State) ||
			t.Origin.GetKind() == "denden" && listed.Msg.ReadAt.AsTime().Sub(t.SubmittedAt.AsTime()) < apart {
			return nil
		}
	}
	// A case that cannot be read does not keep the others from their repair.
	var unread error
	for _, c := range fresh {
		why, _ := causeOf(c.Key)
		id := releaseName(why, s.Commit)
		// A repair that fails does not ask for its own repair.
		if started[id] || strings.HasPrefix(c.Task, repairPrefix) {
			continue
		}
		may, err := s.mayRepair(ctx, c.Key, why)
		if err != nil {
			unread = err
			continue
		}
		if !may {
			continue
		}
		// The words are those of the button on the card of the case.
		asCard := row{Key: c.Key, Title: c.Title, Task: c.Task}
		about, err := s.about(ctx, asCard)
		if err != nil {
			unread = err
			continue
		}
		// Den may have been stopped since the look began.
		if stopped, err := s.stopped(ctx); err != nil || stopped {
			return err
		}
		shown := s.brief(asCard, about, false)
		return propose.Ask(ctx, byItself{s.tasks}, id, s.Commit, repairWish(shown.Title, shown.Sections[0].Text))
	}
	return unread
}

// mayRepair reports whether a case is still on, also by what another server saw
// since, and nobody has dismissed or acted on its cause, also if no look has taken
// their answer yet.
func (s *Service) mayRepair(ctx context.Context, key, why string) (bool, error) {
	// Query reports its own failure through the rows it returns.
	found, _ := s.pool.Query(ctx, rows+` WHERE key = $2 OR starts_with(key, $3)`, 0, s.answeredKey(why), causePrefix)
	all, err := pgx.CollectRows(found, pgx.RowToStructByPos[row])
	if err != nil {
		return false, err
	}
	current := false
	for _, c := range all {
		if c.Key == s.answeredKey(why) {
			return false, nil
		}
		if other, ok := causeOf(c.Key); !ok || other != why {
			continue
		}
		if c.Handled != "" {
			return false, nil
		}
		current = current || c.Key == key && c.Current
		if c.Card == "" {
			continue
		}
		got, err := s.tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: c.Card}))
		if err != nil {
			return false, err
		}
		answer := &decisionv1.Response{}
		if got.Msg.Task.GetOutcome().GetValue().UnmarshalTo(answer) == nil && answer.Choice != "" {
			return false, nil
		}
	}
	return current, nil
}

// underWay returns the task of a repair that Denden asked for by itself for a
// cause and that goes on, also one from before an upgrade, or "" if none does.
func (s *Service) underWay(ctx context.Context, why string) (string, error) {
	listed, err := s.tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Roots: true, IdPrefix: releasePrefix}))
	if err != nil {
		return "", err
	}
	// The name of a request is of its cause and the commit that it asks about.
	ofCause := map[string]bool{}
	for _, t := range listed.Msg.Tasks {
		asked := &proposalv1.ProposeRequest{}
		if byDenden(t.Id) && t.GetInput().UnmarshalTo(asked) == nil && releaseName(why, asked.Repository.GetCommit()) == t.Id {
			ofCause[t.Id] = true
		}
	}
	for _, t := range listed.Msg.Tasks {
		request, _, _ := strings.Cut(t.Id, stepMark)
		if ofCause[request] && !task.Final(t.State) {
			return t.Id, nil
		}
	}
	return "", nil
}

// aboutCause adds to what a case is about what an attempt said that had its cause,
// and the repair of it that goes on.
func (s *Service) aboutCause(ctx context.Context, request, why string, about subject) (subject, error) {
	listed, err := s.tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{IdPrefix: request}))
	if err != nil {
		return subject{}, err
	}
	var at time.Time
	for _, t := range listed.Msg.Tasks {
		if task.Root(t.Id) != request {
			continue
		}
		for _, a := range t.Attempts {
			if brokeOrHandedBack(a) && cause(a.Explanation) == why && !a.EndedAt.AsTime().Before(at) {
				about.happened, at = plain(a.Explanation), a.EndedAt.AsTime()
			}
		}
	}
	if about.underWay, err = s.underWay(ctx, why); err != nil {
		return subject{}, err
	}
	return about, nil
}

// actOnce acts on a button of the card of a case. While the repair that Denden
// started for its cause goes on, the button for a repair starts no second one. It
// reports whether the card is to be asked anew: words were typed beside that
// button, and the card did not say that they would reach nobody.
func (s *Service) actOnce(ctx context.Context, c row, b *decisionv1.Brief, choice, added string) (anew bool, err error) {
	why, ofCause := causeOf(c.Key)
	if choice != fix || !ofCause {
		return false, s.act(ctx, c.Card, b, choice, added)
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Denden starts none between this look and the request.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", repairLock); err != nil {
			return err
		}
		going, err := s.underWay(ctx, why)
		if err != nil {
			return err
		}
		if going == "" {
			return s.act(ctx, c.Card, b, choice, added)
		}
		anew = added != "" && !strings.Contains(b.Summary, underWayNote)
		return nil
	})
	return anew, err
}
