package push

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/trouble"
)

const (
	// maxWaiting is how many waiting tasks, oldest first, one round looks at.
	maxWaiting    = 500
	sendsPerRound = 20
	sendTimeout   = 10 * time.Second
	roundTimeout  = 5 * time.Minute
	// claimTime is how long a sender has for one message. After it, the message
	// counts as abandoned, and another sender may take it.
	claimTime   = time.Minute
	maxAttempts = 8
	firstDelay  = 30 * time.Second
	maxDelay    = time.Hour
	// messageLife is how long a push service keeps a message for a browser that
	// it cannot reach.
	messageLife = "86400" // seconds
)

// Watch sends what is due, again and again, until ctx ends. A failure stops
// nothing else, and the next round tries again.
func (s *Service) Watch(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		round, cancel := context.WithTimeout(ctx, roundTimeout)
		if err := s.Round(round); err != nil && ctx.Err() == nil {
			s.log.WarnContext(ctx, "alerts: a round failed", "error", err)
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// claimed is a message that this sender has taken on.
type claimed struct {
	subscription []byte
	task, claim  string
}

// Round finds the decisions that wait, and sends some of the alerts that are due
// about them. Without a subscription it does nothing.
func (s *Service) Round(ctx context.Context) error {
	var subscribed bool
	err := s.pool.QueryRow(ctx, "SELECT EXISTS (SELECT FROM push_subscriptions)").Scan(&subscribed)
	if err != nil || !subscribed {
		return err
	}
	key, err := s.signingKey(ctx, s.pool)
	if err != nil {
		return err
	}
	waiting, err := s.waiting(ctx)
	if err != nil {
		return err
	}
	if s.Troubles != nil {
		troubles, err := s.Troubles(ctx)
		if err != nil {
			// The decisions are told all the same.
			s.log.WarnContext(ctx, "push: no troubles", "error", err)
		}
		waiting = append(waiting, troubles...)
	}
	if err := s.schedule(ctx, waiting); err != nil {
		return fmt.Errorf("schedule alerts: %w", err)
	}
	for range sendsPerRound {
		next := claimed{claim: rand.Text()}
		err := s.pool.QueryRow(ctx, `
			UPDATE push_deliveries SET claim = $1, due_at = now() + make_interval(secs => $2)
			WHERE (subscription, task) = (
				SELECT subscription, task FROM push_deliveries
				WHERE NOT done AND attempts < $3 AND due_at <= now() AND task = ANY($4)
				ORDER BY due_at, task, subscription LIMIT 1 FOR UPDATE SKIP LOCKED)
			RETURNING subscription, task`,
			next.claim, claimTime.Seconds(), maxAttempts, waiting).Scan(&next.subscription, &next.task)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("claim an alert: %w", err)
		}
		if err := s.deliver(ctx, key, next); err != nil {
			return fmt.Errorf("deliver an alert: %w", err)
		}
	}
	return nil
}

// answerable reports whether a task asks a person for a decision now, with a
// brief, in a version that this server can take the answer to.
func answerable(t *taskv1.Task) bool {
	return t.Human && t.State == taskv1.State_STATE_READY && briefOf(t) != nil
}

// briefOf returns the brief of a task that asks for a decision, in a version
// that this server knows.
func briefOf(t *taskv1.Task) *decisionv1.Brief {
	asked, ofOwner := &decisionv1.DecideRequest{}, &decisionv1.ApproveRequest{}
	switch {
	case t.Contract == decision.Decide.Name && decision.Decide.Takes(t.ContractVersion) &&
		t.CompleteInput.UnmarshalTo(asked) == nil:
		return asked.Brief
	case t.Contract == decision.Approve.Name && decision.Approve.Takes(t.ContractVersion) &&
		t.CompleteInput.UnmarshalTo(ofOwner) == nil:
		return ofOwner.Brief
	}
	return nil
}

// waiting returns the decisions that can be answered now.
func (s *Service) waiting(ctx context.Context) ([]string, error) {
	listed, err := s.tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{WaitingForPerson: true, Limit: maxWaiting}))
	if err != nil {
		return nil, fmt.Errorf("list waiting tasks: %w", err)
	}
	var ids []string
	for _, t := range listed.Msg.Tasks {
		if answerable(t) {
			ids = append(ids, t.Id)
		}
	}
	return ids, nil
}

// schedule notes an alert for each subscription and decision that has none yet.
func (s *Service) schedule(ctx context.Context, decisions []string) error {
	references := make([]string, len(decisions))
	for i := range references {
		references[i] = rand.Text()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO push_decisions (task, reference) SELECT * FROM unnest($1::text[], $2::text[])
		ON CONFLICT (task) DO NOTHING`, decisions, references)
	if err == nil {
		_, err = s.pool.Exec(ctx, `
			INSERT INTO push_deliveries (subscription, task)
			SELECT id, task FROM push_subscriptions CROSS JOIN unnest($1::text[]) AS waiting (task)
			ON CONFLICT DO NOTHING`, decisions)
	}
	return err
}

// deliver sends one claimed alert, if it is still wanted, and notes what came of it.
func (s *Service) deliver(ctx context.Context, key *ecdsa.PrivateKey, next claimed) error {
	// What an alert says it is about.
	troubled := strings.HasPrefix(next.task, trouble.Prefix)
	// It is read now, only to be sent: it is neither stored nor logged.
	var title string
	if troubled {
		// A case can be gone while the alerts before this one were sent.
		names, err := s.Troubles(ctx)
		if err != nil || !slices.Contains(names, next.task) {
			return err
		}
	} else {
		found, err := s.tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: next.task}))
		if err != nil || !answerable(found.Msg.Task) {
			return err
		}
		verb := "Decide"
		switch {
		case found.Msg.Task.Contract == decision.Approve.Name:
			verb = "Review" // A change, and a yes to it needs the passkey.
		case strings.HasPrefix(next.task, trouble.CardPrefix):
			verb = "Fix"
		}
		title = titleLine(verb, briefOf(found.Msg.Task).Title)
	}
	var sealed []byte
	var reference string
	var attempts int
	// Only now is it a try, and the claim lasts for all of it.
	err := s.pool.QueryRow(ctx, `
		UPDATE push_deliveries SET attempts = attempts + 1, due_at = now() + make_interval(secs => $4)
		FROM push_subscriptions, push_decisions
		WHERE subscription = $1 AND push_deliveries.task = $2 AND claim = $3
			AND push_subscriptions.id = subscription AND push_decisions.task = push_deliveries.task
		RETURNING push_subscriptions.sealed, reference, attempts`,
		next.subscription, next.task, next.claim, claimTime.Seconds()).Scan(&sealed, &reference, &attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // The subscription was removed, or another sender has taken over.
	}
	if err != nil {
		return err
	}

	// A worker from before troubles takes one for a decision, and its tap still
	// leads there.
	says := map[string]string{"decision": reference}
	if troubled {
		says["trouble"] = reference
	}
	// A worker from before titles passes over it.
	if title != "" {
		says["title"] = title
	}
	message, _ := json.Marshal(says) // Text can be encoded.
	// A repeat replaces a message that still waits at the push service, which
	// learns nothing else from it.
	topic := derive([]byte(reference), next.subscription, "denden web push topic v1", 24)
	switch status := s.send(ctx, key, next.subscription, sealed, message, topic); {
	case status == http.StatusOK || status == http.StatusCreated || status == http.StatusAccepted:
		// Whoever claimed it since, it has arrived.
		_, err = s.pool.Exec(ctx, "UPDATE push_deliveries SET done = true WHERE subscription = $1 AND task = $2",
			next.subscription, next.task)
	case status == http.StatusNotFound || status == http.StatusGone:
		// Unless the browser has registered again meanwhile.
		_, err = s.pool.Exec(ctx, "DELETE FROM push_subscriptions WHERE id = $1 AND sealed = $2", next.subscription, sealed)
	case status == 0 || status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500:
		delay := min(firstDelay<<(2*(attempts-1)), maxDelay)
		_, err = s.pool.Exec(ctx, `UPDATE push_deliveries SET due_at = now() + make_interval(secs => $4)
			WHERE subscription = $1 AND task = $2 AND claim = $3`, next.subscription, next.task, next.claim, delay.Seconds())
	default:
		s.log.WarnContext(ctx, "alerts: a push service refused a message", "status", status)
		_, err = s.pool.Exec(ctx, "UPDATE push_deliveries SET attempts = $4 WHERE subscription = $1 AND task = $2 AND claim = $3",
			next.subscription, next.task, next.claim, maxAttempts)
	}
	return err
}

// send returns the status that the push service answered with, or 0 if it did
// not answer. A subscription that cannot be read is as good as gone. What goes
// wrong on the way is not passed on, because it names the endpoint.
func (s *Service) send(ctx context.Context, key *ecdsa.PrivateKey, id, sealed, message, topic []byte) int {
	var to subscription
	var public *ecdh.PublicKey
	var auth []byte
	stored, err := s.open(sealed, id)
	if err == nil {
		err = json.Unmarshal(stored, &to)
	}
	if err == nil {
		public, auth, err = to.keys()
	}
	if err != nil || !allowed(to.Endpoint) {
		return http.StatusGone
	}
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	// It cannot fail, because the endpoint has just been parsed.
	request, _ := http.NewRequestWithContext(ctx, http.MethodPost, to.Endpoint, bytes.NewReader(encrypt(message, public, auth)))
	for name, value := range map[string]string{
		"Authorization":    vapid(key, "https://"+pushHost, time.Now()),
		"Content-Encoding": "aes128gcm",
		"Content-Type":     "application/octet-stream",
		"TTL":              messageLife,
		// An alert is always shown, so it should not wait for an idle phone to wake.
		"Urgency": "high",
		"Topic":   base64url.EncodeToString(topic),
	} {
		request.Header.Set(name, value)
	}
	client := &http.Client{
		Transport: s.Transport,
		// A redirect could lead anywhere.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(request)
	if err != nil {
		return 0
	}
	// Nothing in the answer is read, so a failure to close it changes nothing.
	_ = response.Body.Close()
	return response.StatusCode
}
