package trouble

import (
	"context"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/task"
)

// A failure that came with a release costs work for each hour that it stays, so
// Denden asks for its repair by itself. It asks for a proposal, which changes
// nothing without the owner's yes.
const (
	// releasePrefix begins the name of such a request.
	releasePrefix = repairPrefix + "release-"
	// answeredPrefix begins the key of a row that is no case. It keeps that somebody
	// dismissed or acted on a cause, which may come back under another key.
	answeredPrefix = "answered|"
	// apart is the least time from one such request to the next.
	apart = 24 * time.Hour
	// repairLock is held while a repair of a cause is looked for and asked.
	repairLock = 7310023
)

// causeOf returns the cause of the case of a key, if it is the case of a cause.
func causeOf(key string) (string, bool) {
	rest, ok := strings.CutPrefix(key, causePrefix)
	_, why, _ := strings.Cut(rest, "|")
	return why, ok
}

// releaseName names the request that Denden starts for a cause, once for each commit.
func (s *Service) releaseName(why string) string {
	return releasePrefix + name(why + "|" + s.Commit)[:26]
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
		// The steps of an approved proposal have such names too, with another origin.
		// Both times are the database's.
		if t.Origin.GetKind() == "denden" && (!task.Final(t.State) || listed.Msg.ReadAt.AsTime().Sub(t.SubmittedAt.AsTime()) < apart) {
			return nil
		}
	}
	for _, c := range fresh {
		why, _ := causeOf(c.Key)
		id := s.releaseName(why)
		// A repair that fails does not ask for its own repair.
		if started[id] || strings.HasPrefix(c.Task, repairPrefix) {
			continue
		}
		answered, err := s.answered(ctx, tx, why)
		if err != nil {
			return err
		}
		if answered {
			continue
		}
		// The words are those of the button on the card of the case.
		asCard := row{Key: c.Key, Title: c.Title, Task: c.Task}
		about, err := s.about(ctx, asCard)
		if err != nil {
			return err
		}
		shown := s.brief(asCard, about, false)
		return propose.Ask(ctx, byItself{s.tasks}, id, s.Commit, repairWish(shown.Title, shown.Sections[0].Text))
	}
	return nil
}

// answered reports whether somebody dismissed or acted on a case of a cause,
// also if no look has taken their answer yet.
func (s *Service) answered(ctx context.Context, tx pgx.Tx, why string) (bool, error) {
	// Query reports its own failure through the rows it returns.
	found, _ := tx.Query(ctx, rows+` WHERE key = $2 OR starts_with(key, $3)`, gap.Seconds(), s.answeredKey(why), causePrefix)
	all, err := pgx.CollectRows(found, pgx.RowToStructByPos[row])
	if err != nil {
		return false, err
	}
	for _, c := range all {
		if c.Key == s.answeredKey(why) {
			return true, nil
		}
		if other, ok := causeOf(c.Key); !ok || other != why {
			continue
		}
		if c.Handled != "" {
			return true, nil
		}
		if c.Card == "" {
			continue
		}
		got, err := s.tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: c.Card}))
		if err != nil {
			return false, err
		}
		answer := &decisionv1.Response{}
		if got.Msg.Task.GetOutcome().GetValue().UnmarshalTo(answer) == nil && answer.Choice != "" {
			return true, nil
		}
	}
	return false, nil
}

// actOnce acts on a button of the card of a case. While the repair that Denden
// started for its cause goes on, the button for a repair starts no second one.
func (s *Service) actOnce(ctx context.Context, c row, b *decisionv1.Brief, choice, added string) error {
	why, ofCause := causeOf(c.Key)
	if choice != fix || !ofCause {
		return s.act(ctx, c.Card, b, choice, added)
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Denden starts none between this look and the request.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", repairLock); err != nil {
			return err
		}
		got, err := s.tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: s.releaseName(why)}))
		switch {
		case connect.CodeOf(err) == connect.CodeNotFound:
		case err != nil:
			return err
		case !task.Final(got.Msg.Task.State):
			return nil
		}
		return s.act(ctx, c.Card, b, choice, added)
	})
}
