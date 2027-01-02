// Package trouble notices states that are wrong, and keeps each as a case while
// it lasts.
package trouble

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/knowledge"
	"github.com/davecarr1024/denden/internal/task"
)

const (
	// Prefix starts the name of a case that is to be told.
	Prefix = "trouble:"
	// looked bounds the tasks that one look reads, the latest changed first.
	looked = 2000
	// gap is how long a task may be missing from the looks and still have waited.
	// One that is taken and soon waits again has not moved.
	gap = 3 * time.Minute
	// forgotten is how long a case must be gone from the looks before it can be
	// told again.
	forgotten = 30 * time.Minute
	// unproven starts the key of the case of a backup that could not be restored.
	unproven = "unproven|"
)

// Service finds and keeps the cases.
type Service struct {
	pool    *pgxpool.Pool
	tasks   taskv1connect.TaskServiceClient
	stopped func(context.Context) (bool, error)
	log     *slog.Logger
	// Held reports whether the request with this root task is held, so that nobody
	// expects its work to move. Without it, none is.
	Held func(ctx context.Context, root string) (bool, error)
	// LetGoOn says when a request that is not held was last let go on, or zero if
	// it never was. Without it, a wait counts on across a hold that no look saw.
	LetGoOn func(ctx context.Context, root string) (time.Time, error)
	// Alive is told after each look that succeeded, if it is set.
	Alive func(context.Context) error
	// Ask starts a request as the box would. With it, cases get cards.
	Ask func(ctx context.Context, key, wish string) error
	// NoRequests says that no request can be started, so no card offers to.
	NoRequests bool
	// Commit is what the server was built from.
	Commit string
	// WentBack is the commit of a version that was tried and not kept, if one was, and
	// after a space the page that did not load, unless it did not start.
	WentBack string
	// Unproven is the backup that the nightly trial could not restore, if one could not.
	Unproven string
	// StopPage is the https address of the page that stops Den, or "" if Den has none.
	StopPage string
	// Root is a path on the disk whose room is looked at.
	Root string
	// Settle is how long the service runs before it asks or cancels a card by itself.
	Settle  time.Duration
	started time.Time
	mu      sync.Mutex
	// ended remembers when a request ended, which never changes.
	ended map[string]time.Time
}

// New returns a service that looks at the tasks.
func New(pool *pgxpool.Pool, tasks taskv1connect.TaskServiceClient, stopped func(context.Context) (bool, error), log *slog.Logger) *Service {
	return &Service{pool: pool, tasks: tasks, stopped: stopped, log: log, ended: map[string]time.Time{},
		Root: "/", Settle: settle, started: time.Now()}
}

// Watch looks again and again until ctx ends. A failure stops nothing else.
func (s *Service) Watch(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		err := s.Look(ctx)
		if err == nil && s.Alive != nil {
			err = s.Alive(ctx)
		}
		if err != nil && ctx.Err() == nil {
			s.log.WarnContext(ctx, "trouble: a look or its heartbeat failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Look finds what is wrong now, and forgets what has been gone for a while.
func (s *Service) Look(ctx context.Context) error {
	stopped, err := s.stopped(ctx)
	if err != nil {
		return err
	}
	var tasks []*taskv1.Task
	var now time.Time
	seen := map[string]bool{}
	for _, which := range []*taskv1.ListRequest{
		{LastChangedFirst: true, Limit: looked},
		{State: taskv1.State_STATE_READY}, // One can wait for long with nothing changing.
	} {
		listed, err := s.tasks.List(ctx, connect.NewRequest(which))
		if err != nil {
			// Only the code: the error can hold the server's address, and it is logged.
			return fmt.Errorf("list tasks: %s", connect.CodeOf(err))
		}
		if now.IsZero() {
			now = listed.Msg.ReadAt.AsTime() // Waiting is counted to the first of the reads.
		}
		for _, t := range listed.Msg.Tasks {
			if !seen[t.Id] {
				seen[t.Id] = true
				tasks = append(tasks, t)
			}
		}
	}
	copied := []Case{unsentCase(unknown)}
	if last, err := knowledge.LastSent(ctx, s.pool); err == nil {
		copied = Unsent(last, now)
	} else {
		// This alone does not stop the look at everything else, nor the signal that Den is alive.
		s.log.WarnContext(ctx, "trouble: how the last copy of Knowledge was sent could not be read")
	}
	ended, unread := s.endings(ctx, EndedWithout(tasks))
	disk, sized := s.room(ctx)
	wrong, err := s.withoutHeld(ctx, Find(tasks, ended, now, stopped))
	if err != nil {
		return err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// A plan runs out by its readings, also while Denden is stopped.
		running, err := shortfalls(ctx, tx, now)
		if err != nil {
			return err
		}
		found := Release{s.Commit, s.started}.Released(wrong, tasks, now)
		if s.WentBack != "" {
			commit, page, _ := strings.Cut(s.WentBack, " ")
			why := "it did not start"
			if page != "" {
				why = "its page " + page + " did not load"
			}
			found = append(found, Case{Key: back + commit, Phone: needsOwner(back + commit),
				Title: "The release of " + commit + " was not kept: " + why})
		}
		if s.Unproven != "" {
			found = append(found, Case{Key: unproven + s.Unproven, Phone: needsOwner(unproven + s.Unproven),
				Title: "The newest backup could not be restored in its nightly trial"})
		}
		found = append(append(found, copied...), disk...)
		for _, r := range running {
			found = append(found, r.Case)
		}
		return keep(ctx, tx, found, unread, sized, now)
	})
	if err == nil && s.Ask != nil {
		s.cards(ctx)
	}
	return err
}

// withoutHeld leaves out the cases of work that does not move because its request is
// held. Somebody wants that.
func (s *Service) withoutHeld(ctx context.Context, cases []Case) ([]Case, error) {
	if s.Held == nil {
		return cases, nil
	}
	asked := map[string]bool{}
	wentOn := map[string]time.Time{}
	var kept []Case
	for _, c := range cases {
		if strings.HasPrefix(c.Key, stuckPrefix) {
			root := task.Root(c.Task)
			held, known := asked[root]
			if !known {
				var err error
				if held, err = s.Held(ctx, root); err != nil {
					return nil, err
				}
				asked[root] = held
				if !held && s.LetGoOn != nil {
					if wentOn[root], err = s.LetGoOn(ctx, root); err != nil {
						return nil, err
					}
				}
			}
			if held {
				continue
			}
			c.after = wentOn[root]
		}
		kept = append(kept, c)
	}
	return kept, nil
}

// endings returns when each of these requests ended, and those it could not read.
func (s *Service) endings(ctx context.Context, roots []string) (map[string]time.Time, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := map[string]time.Time{}
	var unread []string
	for _, root := range roots {
		at, known := s.ended[root]
		if !known {
			history, err := s.tasks.History(ctx, connect.NewRequest(&taskv1.HistoryRequest{Root: root}))
			if err != nil {
				// One request that cannot be read does not stop the look at the others.
				// Only the code: the error can hold the server's address.
				s.log.WarnContext(ctx, "trouble: a history could not be read", "task", root, "code", connect.CodeOf(err).String())
				unread = append(unread, root)
				continue
			}
			for _, step := range history.Msg.Transitions {
				if step.Task == root {
					at = step.At.AsTime() // The last one is its end.
				}
			}
			s.ended[root] = at
		}
		found[root] = at
	}
	s.ended = found // Those that left the look are forgotten.
	return found, unread
}

// keep records what a look at a time found. Sized says that it read the size of
// the disk.
func keep(ctx context.Context, tx pgx.Tx, cases []Case, unread []string, sized bool, now time.Time) error {
	var looked bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM trouble_looks)").Scan(&looked); err != nil {
		return fmt.Errorf("read whether there was a look: %w", err)
	}
	// A case that was gone for long comes back anew. One that the last look saw was
	// not gone, however long ago that look was.
	if _, err := tx.Exec(ctx, `DELETE FROM troubles WHERE seen_at < $1 AND seen_at < (SELECT at FROM trouble_looks)
		AND (card = '' OR handled <> '') AND (NOT starts_with(key, $2) OR found_at < $3)`,
		now.Add(-forgotten), short, now.Add(-longestWindow)); err != nil {
		return fmt.Errorf("forget old cases: %w", err)
	}
	// A case that cannot be checked is not one that went away.
	for _, root := range unread {
		if _, err := tx.Exec(ctx, `UPDATE troubles SET seen_at = $2 WHERE (key = $1 OR starts_with(key, $4) AND task = $5)
			AND seen_at = (SELECT at FROM trouble_looks) AND seen_at <= $2 AND found_at > $3`,
			"ended|"+root, now, now.Add(-recent), causePrefix, root); err != nil {
			return fmt.Errorf("keep an unread case: %w", err)
		}
	}
	if !sized {
		// Nor is a disk whose size cannot be read one that has room again.
		if _, err := tx.Exec(ctx, `UPDATE troubles SET seen_at = $2 WHERE key = $1
			AND seen_at = (SELECT at FROM trouble_looks) AND seen_at <= $2`, diskKey, now); err != nil {
			return fmt.Errorf("keep the case of the disk: %w", err)
		}
	} else if !slices.ContainsFunc(cases, func(c Case) bool { return c.Key == diskKey }) {
		// There is room, so the next time that there is none is counted anew.
		if _, err := tx.Exec(ctx, "DELETE FROM trouble_waits WHERE task = $1", diskKey); err != nil {
			return fmt.Errorf("forget the wait of the disk: %w", err)
		}
	}
	for _, c := range cases {
		if c.Waits {
			waiting, long := c.Task, unmoved
			if c.Key == diskKey {
				waiting, long = diskKey, diskLasting
			}
			var since time.Time
			if err := tx.QueryRow(ctx, `
				INSERT INTO trouble_waits AS w (task, since, seen_at) VALUES ($1, $2, $2)
				ON CONFLICT (task) DO UPDATE SET seen_at = greatest(w.seen_at, excluded.seen_at),
					since = CASE WHEN excluded.seen_at - w.seen_at > make_interval(secs => $3) THEN excluded.since ELSE w.since END
				RETURNING since`, waiting, now, gap.Seconds()).Scan(&since); err != nil {
				return fmt.Errorf("keep a wait: %w", err)
			}
			if since.Before(c.after) {
				since = c.after // It was held until then.
			}
			if now.Sub(since) < long {
				// A disk that the last look saw as a case stays one until there is room.
				var there bool
				if c.Key == diskKey {
					if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM troubles WHERE key = $1
						AND seen_at = (SELECT at FROM trouble_looks))`, diskKey).Scan(&there); err != nil {
						return fmt.Errorf("read the case of the disk: %w", err)
					}
				}
				if !there {
					continue
				}
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO troubles AS t (key, title, task, found_at, seen_at, quiet) VALUES ($1, $2, $3, $4, $4, $5)
			ON CONFLICT (key) DO UPDATE SET title = excluded.title, task = excluded.task, seen_at = excluded.seen_at,
				quiet = t.quiet OR excluded.quiet
			WHERE excluded.seen_at >= t.seen_at`, c.Key, c.Title, c.Task, now, !looked || !c.Phone); err != nil {
			return fmt.Errorf("keep a case: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, "DELETE FROM trouble_waits WHERE seen_at < $1", now.Add(-gap)); err != nil {
		return fmt.Errorf("forget old waits: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO trouble_looks AS l (at) VALUES ($1)
		ON CONFLICT (only_one) DO UPDATE SET at = greatest(l.at, excluded.at)`, now); err != nil {
		return fmt.Errorf("keep the time of a look: %w", err)
	}
	return nil
}

// Open is a case that the latest look found.
type Open struct {
	Key, Title, Task string
	FoundAt          time.Time
	// Quiet says that it is not to be told.
	Quiet bool
	// Card is the task that asks the owner about it now, if one does.
	Card string
	// Rounds is how many cards it has had.
	Rounds int
	// NeedsOwner says that the owner has to know or act, also of a quiet case.
	NeedsOwner bool `db:"-"`
	// Do is what they can do about it, and "" if the case does not need them.
	Do string `db:"-"`
}

// Report is what is wrong, as far as the last look that succeeded saw.
type Report struct {
	// Looked is when that was, or zero if there was none.
	Looked time.Time
	// Stale says that it was too long ago to tell what is wrong now.
	Stale bool
	// Cases is what is still wrong, and Over what was in the last day and is over.
	Cases, Over []Open
}

// Report returns it.
func (s *Service) Report(ctx context.Context) (Report, error) {
	var report Report
	// Both are read as they were at the same moment.
	snapshot := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, s.pool, snapshot, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, "SELECT at FROM trouble_looks").Scan(&report.Looked)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("read the last look: %w", err)
		}
		// Query reports its own failure through the rows it returns.
		found, _ := tx.Query(ctx, `SELECT key, title, task, found_at, quiet, card, rounds FROM troubles
			WHERE handled = '' AND seen_at >= $1 ORDER BY found_at DESC, key`, report.Looked)
		all, err := pgx.CollectRows(found, pgx.RowToStructByPos[Open])
		if err != nil {
			return fmt.Errorf("read the cases: %w", err)
		}
		for _, c := range all {
			c.NeedsOwner, c.Do = needsOwner(c.Key), ownerDo(c.Key)
			if strings.HasPrefix(c.Key, overPrefix) {
				report.Over = append(report.Over, c)
			} else {
				report.Cases = append(report.Cases, c)
			}
		}
		return nil
	})
	if err != nil {
		return Report{}, err
	}
	report.Stale = time.Since(report.Looked) > gap
	return report, nil
}

// ToTell names the cases that are to be told about. A name stands for one time that
// a case happened, so whoever tells each name once tells each case once. What was
// seen too long ago is not told.
func (s *Service) ToTell(ctx context.Context) ([]string, error) {
	report, err := s.Report(ctx)
	if report.Stale {
		return nil, err
	}
	var names []string
	for _, c := range report.Cases {
		// A card tells of itself. The fixed alert is for a case that got none in time.
		// The wait counts from when its card could first be asked, so that a server
		// that has just started does not tell a case twice.
		if c.Quiet || c.Rounds > 0 || s.Ask != nil && time.Since(s.due(c.FoundAt)) < cardWait {
			continue
		}
		names = append(names, fmt.Sprintf("%s%s@%d", Prefix, c.Key, c.FoundAt.Unix()))
	}
	return names, err
}
