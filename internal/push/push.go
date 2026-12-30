// Package push alerts browsers that asked for it about decisions that wait for a
// person, by Web Push. An alert holds a reference, which means something to this
// server alone and gives nobody authority to answer, and may hold the title of
// the question.
//
// No error of this package or log line of it holds an endpoint, a key, a title,
// or a message, and what the network says about a delivery is not kept at all.
package push

import (
	"context"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/davecarr1024/denden/internal/trouble"

	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
)

const (
	// Path is where the routes of this package are.
	Path = "/push/"

	// pushHost is where Chrome's subscriptions are. Nothing is sent anywhere else.
	pushHost = "fcm.googleapis.com"

	maxBody          = 4096
	maxEndpoint      = 2048
	maxReference     = 64
	maxSubscriptions = 20

	refusal = "Only Denden's own page may do this."
)

// errOtherSecret means that the signing key was sealed with another secret.
var errOtherSecret = errors.New("the signing key was stored under another server secret: a browser that enrols again replaces it")

// errOtherKey means that a browser subscribed with a key that signs nothing now.
var errOtherKey = errors.New("subscribed with another key")

// errFull means that there is no room for another subscription.
var errFull = errors.New("too many subscriptions")

// lockEnrolment lets one key be made, or one browser enrol, at a time. Rounds
// only read the key, so they go on.
const lockEnrolment = "LOCK TABLE push_key IN EXCLUSIVE MODE"

// keyPurpose binds what is sealed to what it is.
var keyPurpose = []byte("signing key")

// Service keeps the subscriptions and sends the alerts. PostgreSQL holds all
// that it knows, so that any number of them can run.
type Service struct {
	// Troubles names what is wrong and is to be told about. Without it, only
	// decisions are.
	Troubles func(context.Context) ([]string, error)
	// Transport carries the messages to the push service. Nil is the usual one.
	Transport http.RoundTripper

	pool  *pgxpool.Pool
	tasks taskv1connect.TaskServiceClient
	log   *slog.Logger
	// wrapping seals what is stored, and naming makes the ids of subscriptions.
	wrapping cipher.AEAD
	naming   []byte
}

// New returns a service that protects what it stores with keys made from the
// server's secret.
func New(pool *pgxpool.Pool, tasks taskv1connect.TaskServiceClient, secret string, log *slog.Logger) *Service {
	return &Service{
		pool: pool, tasks: tasks, log: log,
		wrapping: gcm(derive([]byte(secret), nil, "denden web push wrapping v1", 32)),
		naming:   derive([]byte(secret), nil, "denden web push subscription names v1", 32),
	}
}

// seal encrypts what is stored, behind a nonce of its own.
func (s *Service) seal(plaintext, purpose []byte) []byte {
	nonce := make([]byte, s.wrapping.NonceSize())
	_, _ = rand.Read(nonce) // It does not fail.
	return s.wrapping.Seal(nonce, nonce, plaintext, purpose)
}

func (s *Service) open(sealed, purpose []byte) ([]byte, error) {
	size := s.wrapping.NonceSize()
	if len(sealed) < size {
		return nil, errors.New("too short to be sealed")
	}
	return s.wrapping.Open(nil, sealed[:size], sealed[size:], purpose)
}

// name returns the id of the subscription with an endpoint.
func (s *Service) name(endpoint string) []byte {
	mac := hmac.New(sha256.New, s.naming)
	_, _ = io.WriteString(mac, endpoint) // A hash takes everything.
	return mac.Sum(nil)
}

// database is the pool, or one transaction on it.
type database interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// signingKey returns the key that signs messages, if one is stored.
func (s *Service) signingKey(ctx context.Context, from database) (*ecdsa.PrivateKey, error) {
	var sealed []byte
	if err := from.QueryRow(ctx, "SELECT sealed FROM push_key").Scan(&sealed); err != nil {
		return nil, fmt.Errorf("read the signing key: %w", err)
	}
	raw, err := s.open(sealed, keyPurpose)
	if err != nil {
		return nil, errOtherSecret
	}
	return ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
}

// enrolmentKey returns the signing key for a browser that enrols, and makes one
// first if there is none that this server can open. Subscriptions of an earlier
// key are of no more use, so they go with it.
func (s *Service) enrolmentKey(ctx context.Context) (key *ecdsa.PrivateKey, err error) {
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, lockEnrolment)
		if err == nil {
			key, err = s.signingKey(ctx, tx)
		}
		if !errors.Is(err, pgx.ErrNoRows) && !errors.Is(err, errOtherSecret) {
			return err
		}
		// Neither of these fails.
		key, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		raw, _ := key.Bytes()
		_, err = tx.Exec(ctx, "DELETE FROM push_subscriptions")
		if err == nil {
			_, err = tx.Exec(ctx, `INSERT INTO push_key (sealed) VALUES ($1)
				ON CONFLICT (only_one) DO UPDATE SET sealed = excluded.sealed`, s.seal(raw, keyPurpose))
		}
		return err
	})
	return key, err
}

// shown returns the public key as browsers take it.
func shown(key *ecdsa.PrivateKey) string {
	public, _ := key.PublicKey.Bytes() // The key was parsed or just made, so it is sound.
	return base64url.EncodeToString(public)
}

// subscription is what a browser says of itself, as PushSubscription.toJSON does,
// and the key that it used.
type subscription struct {
	Endpoint       string   `json:"endpoint"`
	ExpirationTime *float64 `json:"expirationTime"`
	Keys           struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
	// PublicKey is the key of this server that the browser subscribed with. The
	// page adds it.
	PublicKey string `json:"publicKey"`
}

// keys returns what a message to the browser is encrypted with.
func (s subscription) keys() (*ecdh.PublicKey, []byte, error) {
	point, err := base64url.DecodeString(strings.TrimRight(s.Keys.P256dh, "="))
	if err != nil {
		return nil, nil, err
	}
	public, err := ecdh.P256().NewPublicKey(point)
	if err != nil {
		return nil, nil, err
	}
	auth, err := base64url.DecodeString(strings.TrimRight(s.Keys.Auth, "="))
	if err == nil && len(auth) != 16 {
		err = errors.New("the authentication secret has the wrong length")
	}
	return public, auth, err
}

// allowed reports whether a message may be sent to an endpoint.
func allowed(endpoint string) bool {
	at, err := url.Parse(endpoint)
	return err == nil && len(endpoint) <= maxEndpoint && at.Scheme == "https" && at.Host == pushHost &&
		at.User == nil && at.Fragment == "" && len(at.Path) > 1
}

// Handler serves the public key, the registration and removal of this browser's
// subscription, a test alert to it, and the way from an alert to its decision.
// Nothing lists the subscriptions.
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+Path+"key", s.publicKey)
	mux.HandleFunc("POST "+Path+"subscribe", s.register)
	mux.HandleFunc("POST "+Path+"unsubscribe", s.remove)
	mux.HandleFunc("POST "+Path+"test", s.sendTest)
	mux.HandleFunc("GET "+Path+"decision", s.find)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}

// unavailable answers a request that the database could not serve.
func (s *Service) unavailable(w http.ResponseWriter, r *http.Request, err error) {
	s.log.WarnContext(r.Context(), "alerts: a request failed", "error", err)
	http.Error(w, "Denden cannot do this now.", http.StatusServiceUnavailable)
}

// publicKey may make a key and so end every subscription of an old one, which is
// why no GET does it.
func (s *Service) publicKey(w http.ResponseWriter, r *http.Request) {
	if !ownOrigin(r) {
		http.Error(w, refusal, http.StatusForbidden)
		return
	}
	key, err := s.enrolmentKey(r.Context())
	if err != nil {
		s.unavailable(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	// A failed write means the caller has gone, and there is nobody to tell.
	_ = json.NewEncoder(w).Encode(map[string]string{"publicKey": shown(key)})
}

// ownOrigin reports whether a page of this server sent a request. A browser
// says where a page is from, and no page can alter that. Push works only on
// https and on the machine itself.
func ownOrigin(r *http.Request) bool {
	origin, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || origin.Host == "" || !strings.EqualFold(origin.Host, r.Host) {
		return false
	}
	host := origin.Hostname()
	return origin.Scheme == "https" || origin.Scheme == "http" && (host == "localhost" || net.ParseIP(host).IsLoopback())
}

// read takes the subscription that a page of this server sent, or refuses it.
func read(w http.ResponseWriter, r *http.Request) (subscription, bool) {
	var sent subscription
	if !ownOrigin(r) {
		http.Error(w, refusal, http.StatusForbidden)
		return sent, false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	decoder.DisallowUnknownFields()
	// The cause is not shown, because it may quote what was sent.
	if decoder.Decode(&sent) != nil || !errors.Is(decoder.Decode(&struct{}{}), io.EOF) || !allowed(sent.Endpoint) {
		http.Error(w, "This is not a subscription that Denden can use.", http.StatusBadRequest)
		return sent, false
	}
	return sent, true
}

func (s *Service) register(w http.ResponseWriter, r *http.Request) {
	sent, ok := read(w, r)
	if !ok {
		return
	}
	if _, _, err := sent.keys(); err != nil {
		http.Error(w, "This is not a subscription that Denden can use.", http.StatusBadRequest)
		return
	}
	id := s.name(sent.Endpoint)
	stored, _ := json.Marshal(sent) // It was decoded, so it can be encoded.
	err := pgx.BeginFunc(r.Context(), s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(r.Context(), lockEnrolment)
		var key *ecdsa.PrivateKey
		if err == nil {
			key, err = s.signingKey(r.Context(), tx)
		}
		if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, errOtherSecret) || err == nil && sent.PublicKey != shown(key) {
			return errOtherKey
		}
		if err != nil {
			return err
		}
		done, err := tx.Exec(r.Context(), `
			INSERT INTO push_subscriptions (id, sealed)
			SELECT $1, $2 WHERE (SELECT count(*) FROM push_subscriptions) < $3
				OR EXISTS (SELECT FROM push_subscriptions WHERE id = $1)
			ON CONFLICT (id) DO UPDATE SET sealed = excluded.sealed`,
			id, s.seal(stored, id), maxSubscriptions)
		if err == nil && done.RowsAffected() == 0 {
			err = errFull
		}
		return err
	})
	switch {
	case errors.Is(err, errOtherKey):
		http.Error(w, "This subscription is for another key. Unsubscribe, ask for the key, and subscribe with it.", http.StatusConflict)
	case errors.Is(err, errFull):
		http.Error(w, "Denden has as many subscriptions as it takes.", http.StatusInsufficientStorage)
	case err != nil:
		s.unavailable(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request) {
	sent, ok := read(w, r)
	if !ok {
		return
	}
	if _, err := s.pool.Exec(r.Context(), "DELETE FROM push_subscriptions WHERE id = $1", s.name(sent.Endpoint)); err != nil {
		s.unavailable(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sendTest tries once to send an alert that asks nothing to the browser that
// asks for it. Of what was sent, only the endpoint counts, to find the stored
// subscription, which alone says where the alert goes and how it is encrypted.
// Nothing is stored or removed.
func (s *Service) sendTest(w http.ResponseWriter, r *http.Request) {
	sent, ok := read(w, r)
	if !ok {
		return
	}
	id := s.name(sent.Endpoint)
	var sealed []byte
	var key *ecdsa.PrivateKey
	err := s.pool.QueryRow(r.Context(), "SELECT sealed FROM push_subscriptions WHERE id = $1", id).Scan(&sealed)
	if err == nil {
		key, err = s.signingKey(r.Context(), s.pool)
	}
	status := http.StatusGone
	switch {
	case errors.Is(err, pgx.ErrNoRows) || errors.Is(err, errOtherSecret):
		// The device is not enrolled, or no key can sign for it.
	case err != nil:
		s.unavailable(w, r, err)
		return
	default:
		message, _ := json.Marshal(map[string]string{"test": "alert"}) // Text can be encoded.
		// Its own purpose keeps it from replacing the alert of a decision.
		status = s.send(r.Context(), key, id, sealed, message, derive(nil, id, "denden web push test topic v1", 24))
	}
	switch status {
	case http.StatusOK, http.StatusCreated, http.StatusAccepted:
		w.WriteHeader(http.StatusNoContent)
	case http.StatusNotFound, http.StatusGone:
		http.Error(w, "Denden cannot alert this device any more.", http.StatusGone)
	default:
		s.log.WarnContext(r.Context(), "alerts: a test alert was not accepted", "status", status)
		http.Error(w, "The test alert was not accepted.", http.StatusBadGateway)
	}
}

// find leads from the reference in an alert to the page of its decision.
func (s *Service) find(w http.ResponseWriter, r *http.Request) {
	// "none" is what a browser says when it opens a window itself.
	if from := r.Header.Get("Sec-Fetch-Site"); from != "same-origin" && from != "none" {
		http.Error(w, "Open this from Denden's alert, over https or on its machine.", http.StatusForbidden)
		return
	}
	reference := r.URL.Query().Get("ref")
	if len(reference) > maxReference {
		http.NotFound(w, r)
		return
	}
	var task string
	err := s.pool.QueryRow(r.Context(), "SELECT task FROM push_decisions WHERE reference = $1", reference).Scan(&task)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		http.NotFound(w, r)
	case err != nil:
		s.unavailable(w, r, err)
	case strings.HasPrefix(task, trouble.Prefix):
		http.Redirect(w, r, "/trouble", http.StatusSeeOther)
	default:
		http.Redirect(w, r, "/decision?id="+url.QueryEscape(task), http.StatusSeeOther)
	}
}
