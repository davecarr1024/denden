//go:build integration

package push_test

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/anypb"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/push"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/passkeytest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

const (
	secret = "a secret of the server"
	limit  = 30 * time.Second
)

var b64 = base64.RawURLEncoding

// phone is a browser that can read what is sent to it.
type phone struct {
	endpoint string
	private  *ecdh.PrivateKey
	auth     []byte
	// public is the server's key that it subscribed with.
	public string
}

func (p phone) json() string {
	return `{"endpoint":"` + p.endpoint + `","expirationTime":null,"keys":{"p256dh":"` +
		b64.EncodeToString(p.private.PublicKey().Bytes()) + `","auth":"` + b64.EncodeToString(p.auth) + `"},"publicKey":"` + p.public + `"}`
}

// sent is a message that reached the push service.
type sent struct {
	endpoint string
	header   http.Header
	body     []byte
}

// service stands in for the push service. No message leaves the test.
type service struct {
	mu       sync.Mutex
	messages []sent
	// answer says what comes back, after the message has arrived. Nil accepts.
	answer func() (int, error)
}

func (s *service) RoundTrip(r *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.messages = append(s.messages, sent{endpoint: r.URL.String(), header: r.Header.Clone(), body: body})
	answer := s.answer
	s.mu.Unlock()
	status := http.StatusCreated
	if answer != nil {
		if status, err = answer(); err != nil {
			return nil, err
		}
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Location": {"https://elsewhere.example/"}},
		Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
}

func (s *service) received() []sent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.messages)
}

func (s *service) answers(answer func() (int, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answer = answer
}

func status(code int) func() (int, error) { return func() (int, error) { return code, nil } }

type den struct {
	t     *testing.T
	pool  *pgxpool.Pool
	tasks taskv1connect.TaskServiceClient
	push  *service
	logs  *servertest.Logs
}

func newDen(t *testing.T) *den {
	t.Helper()
	d := &den{t: t, pool: dbtest.New(t), push: &service{}, logs: &servertest.Logs{}}
	review := tt.Review("x").Request("x", nil).Contract
	d.tasks = scheduler.NewService(d.pool, d.logs.Logger(), scheduler.Options{
		Lease: time.Hour, Human: func(name string) bool {
			return name == decision.Decide.Name || name == decision.Approve.Name || name == review
		},
	})
	return d
}

// server returns one server's alerts.
func (d *den) server(pool *pgxpool.Pool, tasks taskv1connect.TaskServiceClient, secret string) *push.Service {
	s := push.New(pool, tasks, secret, d.logs.Logger())
	s.Transport = d.push
	return s
}

func (d *den) alerts() *push.Service { return d.server(d.pool, d.tasks, secret) }

func (d *den) must(err error) {
	d.t.Helper()
	if err != nil {
		d.t.Fatal(err)
	}
}

func (d *den) exec(statement string) {
	d.t.Helper()
	_, err := d.pool.Exec(d.t.Context(), statement)
	d.must(err)
}

func (d *den) count(query string) (n int) {
	d.t.Helper()
	d.must(d.pool.QueryRow(d.t.Context(), query).Scan(&n))
	return n
}

// later lets every pause and claim end.
func (d *den) later() { d.exec("UPDATE push_deliveries SET due_at = now()") }

func (d *den) round(s *push.Service) {
	d.t.Helper()
	d.must(s.Round(d.t.Context()))
}

func (d *den) ask(id string) {
	d.t.Helper()
	brief := &decisionv1.Brief{Title: "Private title of " + id, Summary: "Private summary",
		Options: []*decisionv1.Option{{Key: "yes", Label: "Yes"}}}
	work := tt.Any(decision.Decide.Name, &decisionv1.DecideRequest{Brief: brief})
	_, err := d.tasks.Submit(d.t.Context(), connect.NewRequest(work.Request(id, nil)))
	d.must(err)
}

func (d *den) answer(id string) {
	d.t.Helper()
	value, err := anypb.New(&decisionv1.Response{Choice: "yes"})
	d.must(err)
	_, err = d.tasks.Answer(d.t.Context(), connect.NewRequest(&taskv1.AnswerRequest{
		Id: id, By: "a test", ContractVersion: decision.Decide.Version, Value: value,
	}))
	d.must(err)
}

func (d *den) newPhone(name string) phone {
	d.t.Helper()
	private, err := ecdh.P256().GenerateKey(rand.Reader)
	d.must(err)
	auth := make([]byte, 16)
	_, err = rand.Read(auth)
	d.must(err)
	return phone{endpoint: "https://fcm.googleapis.com/fcm/send/" + name, private: private, auth: auth}
}

// call makes a request as a page of the server would, unless the headers differ.
func (d *den) call(s *push.Service, method, path, body string, header ...string) *httptest.ResponseRecorder {
	d.t.Helper()
	r := httptest.NewRequestWithContext(d.t.Context(), method, "https://den.example"+path, strings.NewReader(body))
	r.Header.Set("Origin", "https://den.example")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func (d *den) expect(got *httptest.ResponseRecorder, want int) {
	d.t.Helper()
	if got.Code != want {
		d.t.Fatalf("status %d, want %d: %s", got.Code, want, got.Body)
	}
}

func (d *den) enrol(s *push.Service, name string) phone {
	d.t.Helper()
	p := d.newPhone(name)
	p.public = d.publicKey(s)
	d.expect(d.call(s, http.MethodPost, "/push/subscribe", p.json()), http.StatusNoContent)
	return p
}

func (d *den) publicKey(s *push.Service) string {
	d.t.Helper()
	got := d.call(s, http.MethodPost, "/push/key", "")
	d.expect(got, http.StatusOK)
	var said struct{ PublicKey string }
	d.must(json.Unmarshal(got.Body.Bytes(), &said))
	return said.PublicKey
}

func mac(key []byte, parts ...[]byte) []byte {
	h := hmac.New(sha256.New, key)
	for _, part := range parts {
		_, _ = h.Write(part)
	}
	return h.Sum(nil)
}

// read decrypts a message as RFC 8291 tells a browser to, with its own HKDF.
func (d *den) read(p phone, m sent) (reference string) {
	d.t.Helper()
	plain := d.plain(p, m)
	var said map[string]string
	d.must(json.Unmarshal(plain, &said))
	if len(said) != 2 || said["decision"] == "" || !strings.HasPrefix(said["title"], "Decide: Private title of ") {
		d.t.Fatalf("the message is %q, want only a reference and the title", plain)
	}
	return said["decision"]
}

// plain returns what a message says to the phone that it was encrypted for.
func (d *den) plain(p phone, m sent) []byte {
	d.t.Helper()
	salt, rest := m.body[:16], m.body[20:]
	sender, sealed := rest[1:1+int(rest[0])], rest[1+int(rest[0]):]
	from, err := ecdh.P256().NewPublicKey(sender)
	d.must(err)
	shared, err := p.private.ECDH(from)
	d.must(err)
	one := []byte{1}
	input := mac(mac(p.auth, shared), []byte("WebPush: info\x00"), p.private.PublicKey().Bytes(), sender, one)
	prk := mac(salt, input)
	block, err := aes.NewCipher(mac(prk, []byte("Content-Encoding: aes128gcm\x00"), one)[:16])
	d.must(err)
	aead, err := cipher.NewGCM(block)
	d.must(err)
	plain, err := aead.Open(nil, mac(prk, []byte("Content-Encoding: nonce\x00"), one)[:12], sealed, nil)
	d.must(err)
	if plain[len(plain)-1] != 2 {
		d.t.Fatalf("the record does not end as the last one: %q", plain)
	}
	return plain[:len(plain)-1]
}

// signedBy checks the VAPID header of a message against a public key.
func (d *den) signedBy(m sent, public string) {
	d.t.Helper()
	token, key, found := strings.Cut(strings.TrimPrefix(m.header.Get("Authorization"), "vapid t="), ", k=")
	if !found || key != public {
		d.t.Fatalf("the header names the key %q, want %q", key, public)
	}
	point, err := b64.DecodeString(key)
	d.must(err)
	verifier, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
	d.must(err)
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		d.t.Fatal("the token has not three parts")
	}
	signature, err := b64.DecodeString(parts[2])
	d.must(err)
	hash := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if len(signature) != 64 || !ecdsa.Verify(verifier, hash[:], new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
		d.t.Fatal("the signature is wrong")
	}
	claims, err := b64.DecodeString(parts[1])
	d.must(err)
	var said struct {
		Aud, Sub string
		Exp      int64
	}
	d.must(json.Unmarshal(claims, &said))
	left := time.Until(time.Unix(said.Exp, 0))
	if said.Aud != "https://fcm.googleapis.com" || said.Sub == "" || left <= 0 || left > 24*time.Hour {
		d.t.Fatalf("the claims are %s", claims)
	}
}

func TestEachWaitingDecisionIsAlertedOnceAndLeadsToItsOwnPage(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	alerts := d.alerts()

	// Without a subscription, nothing is sent or noted.
	d.ask("first")
	d.round(alerts)
	if n := d.count("SELECT count(*) FROM push_decisions"); n != 0 || len(d.push.received()) != 0 {
		t.Fatalf("%d decisions were noted without a subscription", n)
	}

	public := d.publicKey(alerts)
	p := d.enrol(alerts, "one")
	d.ask("second")
	// Neither other work nor another kind of question is alerted.
	for _, other := range []struct {
		key  string
		work tt.Work
	}{{"job", tt.Look("rail")}, {"review", tt.Review("draft")}} {
		_, err := d.tasks.Submit(t.Context(), connect.NewRequest(other.work.Request(other.key, nil)))
		d.must(err)
	}
	d.round(alerts)
	d.round(alerts)
	// Another server, or this one after a restart, has the same key and records.
	restarted := d.alerts()
	d.later()
	d.round(restarted)
	if got := d.publicKey(restarted); got != public {
		t.Errorf("the key changed from %s to %s", public, got)
	}

	messages := d.push.received()
	if len(messages) != 2 {
		t.Fatalf("%d messages were sent, want one for each decision", len(messages))
	}
	pages := []string{}
	for _, m := range messages {
		d.signedBy(m, public)
		reference := d.read(p, m)
		if m.endpoint != p.endpoint || m.header.Get("Topic") == "" || m.header.Get("Topic") == reference || m.header.Get("TTL") == "" || m.header.Get("Urgency") != "high" || m.header.Get("Content-Encoding") != "aes128gcm" {
			t.Errorf("the message went to %s with %v", m.endpoint, m.header)
		}
		got := d.call(alerts, http.MethodGet, "/push/decision?ref="+reference, "")
		d.expect(got, http.StatusSeeOther)
		pages = append(pages, got.Header().Get("Location"))
	}
	slices.Sort(pages)
	if !slices.Equal(pages, []string{"/decision?id=first", "/decision?id=second"}) {
		t.Errorf("the alerts lead to %v", pages)
	}

	// Nothing stored shows the endpoint or the keys.
	var stored []byte
	d.must(d.pool.QueryRow(t.Context(), "SELECT sealed FROM push_subscriptions").Scan(&stored))
	if strings.Contains(string(stored), "fcm.googleapis.com") || strings.Contains(string(stored), b64.EncodeToString(p.auth)) {
		t.Error("the subscription is stored as it is")
	}
}

func TestAnAlertSaysWhatIsNeededAndNothingElseOfTheBrief(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	alerts := d.alerts()
	p := d.enrol(alerts, "one")
	long := "May a second model approve pages before they are shown to the owner of this Den"
	cases := map[string]struct{ title, says string }{
		"ask":          {"May a second model approve pages?", "Decide: May a second model approve pages?"},
		"trouble-card": {"A request gave nothing", "Fix: A request gave nothing"},
		"long":         {long, "Decide: May a second model approve pages before they are shown to…"},
		"link":         {"Open https://elsewhere.example/private?", ""},
		"mail":         {"Write to someone@elsewhere.example?", ""},
		"untitled":     {"", ""},
	}
	for key, c := range cases {
		brief := &decisionv1.Brief{Title: c.title, Summary: "Private summary", Reply: "Private reply",
			Facts:    []*decisionv1.Fact{{Label: "Private", Value: "fact"}},
			Sections: []*decisionv1.Section{{Heading: "Private", Text: "section"}},
			Options:  []*decisionv1.Option{{Key: "yes", Label: "Private option"}}}
		work := tt.Any(decision.Decide.Name, &decisionv1.DecideRequest{Brief: brief})
		_, err := d.tasks.Submit(t.Context(), connect.NewRequest(work.Request(key, nil)))
		d.must(err)
	}
	// A question for a signed yes is a change to review.
	passkeytest.Ask(t, d.tasks, "a", &decisionv1.ApproveRequest{Brief: &decisionv1.Brief{
		Title: "May this change land?", Options: []*decisionv1.Option{{Key: decision.Yes, Label: "Yes"}}}})
	// The key is the task's name, a/approve, as the address of its page holds it.
	cases["a%2Fapprove"] = struct{ title, says string }{"May this change land?", "Review: May this change land?"}
	d.round(alerts)

	messages := d.push.received()
	if len(messages) != len(cases) {
		t.Fatalf("%d messages were sent", len(messages))
	}
	for _, m := range messages {
		var said map[string]string
		d.must(json.Unmarshal(d.plain(p, m), &said))
		got := d.call(alerts, http.MethodGet, "/push/decision?ref="+said["decision"], "")
		d.expect(got, http.StatusSeeOther)
		key := strings.TrimPrefix(got.Header().Get("Location"), "/decision?id=")
		want := map[string]string{"decision": said["decision"]}
		if says := cases[key].says; says != "" {
			want["title"] = says
		}
		if !maps.Equal(said, want) {
			t.Errorf("%s: the message says %v, want %v", key, said, want)
		}
	}
	if logs := d.logs.String(); strings.Contains(logs, "second model") || strings.Contains(logs, "elsewhere.example/private") {
		t.Errorf("the log holds a title: %s", logs)
	}
}

func TestTheOwnersQuestionsAreAlertedToo(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	alerts := d.alerts()
	d.publicKey(alerts)
	d.enrol(alerts, "one")
	brief := &decisionv1.Brief{Title: "A change", Options: []*decisionv1.Option{{Key: decision.Yes, Label: "Yes"}}}
	passkeytest.Ask(t, d.tasks, "a", &decisionv1.ApproveRequest{Brief: brief})
	passkeytest.Ask(t, d.tasks, "b", &decisionv1.ApproveRequest{})
	d.round(alerts)
	if n := len(d.push.received()); n != 1 {
		t.Errorf("%d alerts were sent, want one for the question that has a brief", n)
	}
}

func TestOnlyThisServersPagesRegisterWhatChromeGives(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	alerts := d.alerts()
	p := d.newPhone("one")
	p.public = d.publicKey(alerts)

	for _, origin := range []string{"", "https://evil.example", "null", "http://den.example", "ftp://den.example", "%"} {
		for _, path := range []string{"/push/key", "/push/subscribe", "/push/unsubscribe"} {
			d.expect(d.call(alerts, http.MethodPost, path, p.json(), "Origin", origin), http.StatusForbidden)
		}
	}
	good := p.json()
	bad := map[string]string{
		"no JSON":        "{",
		"two values":     good + good,
		"too large":      `{"endpoint":"` + strings.Repeat("a", 5000) + `"}`,
		"unknown field":  `{"other":1}`,
		"long endpoint":  strings.Replace(good, "/one", "/"+strings.Repeat("a", 2100), 1),
		"no path":        strings.Replace(good, "/fcm/send/one", "/", 1),
		"plain":          strings.Replace(good, "https:", "http:", 1),
		"another host":   strings.Replace(good, "fcm.googleapis.com", "fcm.googleapis.com.evil.example", 1),
		"another port":   strings.Replace(good, "fcm.googleapis.com", "fcm.googleapis.com:8443", 1),
		"a user":         strings.Replace(good, "fcm.googleapis.com", "me@fcm.googleapis.com", 1),
		"a fragment":     strings.Replace(good, "/one", "/one#x", 1),
		"a bad key":      strings.Replace(good, `"p256dh":"`, `"p256dh":"!`, 1),
		"no point":       strings.Replace(good, b64.EncodeToString(p.private.PublicKey().Bytes()), "AAAA", 1),
		"a short secret": strings.Replace(good, b64.EncodeToString(p.auth), "AAAA", 1),
	}
	for name, body := range bad {
		if got := d.call(alerts, http.MethodPost, "/push/subscribe", body); got.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d", name, got.Code)
		}
	}
	d.expect(d.call(alerts, http.MethodPost, "/push/unsubscribe", "{}"), http.StatusBadRequest)
	if n := d.count("SELECT count(*) FROM push_subscriptions"); n != 0 {
		t.Fatalf("%d subscriptions were stored", n)
	}

	// On the machine itself, a browser has no https.
	d.expect(d.call(alerts, http.MethodPost, "/push/subscribe", good, "Origin", "https://DEN.example"), http.StatusNoContent)
	local := httptest.NewServer(alerts.Handler())
	t.Cleanup(local.Close)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, local.URL+"/push/subscribe", strings.NewReader(good))
	d.must(err)
	request.Header.Set("Origin", local.URL)
	response, err := local.Client().Do(request)
	d.must(err)
	d.must(response.Body.Close())
	if response.StatusCode != http.StatusNoContent || d.count("SELECT count(*) FROM push_subscriptions") != 1 {
		t.Fatalf("registering twice gave %d", response.StatusCode)
	}

	for _, path := range []string{"/push/key", "/push/subscribe"} {
		d.expect(d.call(alerts, http.MethodGet, path, ""), http.StatusMethodNotAllowed)
	}
	d.expect(d.call(alerts, http.MethodPost, "/push/unsubscribe", good), http.StatusNoContent)
	if n := d.count("SELECT count(*) FROM push_subscriptions"); n != 0 {
		t.Errorf("%d subscriptions are left", n)
	}

	d.expect(d.call(alerts, http.MethodGet, "/push/decision?ref=x", "", "Sec-Fetch-Site", "cross-site"), http.StatusForbidden)
	d.expect(d.call(alerts, http.MethodGet, "/push/decision?ref=x", "", "Sec-Fetch-Site", "none"), http.StatusNotFound)
	d.expect(d.call(alerts, http.MethodGet, "/push/decision?ref="+strings.Repeat("a", 100), ""), http.StatusNotFound)
	d.expect(d.call(alerts, http.MethodGet, "/push/decision?ref=%00", ""), http.StatusServiceUnavailable)
}

func TestSubscriptionsAndTheWorkOfARoundAreBounded(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	alerts := d.alerts()
	first := d.enrol(alerts, "0")
	for i := 1; i < 20; i++ {
		d.enrol(alerts, strconv.Itoa(i))
	}
	more := d.newPhone("more")
	more.public = first.public
	d.expect(d.call(alerts, http.MethodPost, "/push/subscribe", more.json()), http.StatusInsufficientStorage)
	d.expect(d.call(alerts, http.MethodPost, "/push/subscribe", first.json()), http.StatusNoContent)

	d.ask("first")
	d.ask("second")
	d.round(alerts)
	if n := len(d.push.received()); n != 20 {
		t.Fatalf("one round sent %d messages, want 20", n)
	}
	d.round(alerts)
	if n := len(d.push.received()); n != 40 {
		t.Fatalf("two rounds sent %d messages, want 40", n)
	}
}

func TestBrowsersThatEnrolAtOnceKeepTheLimit(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	paused, pause := dbtest.Pausing(t, d.pool, "INSERT INTO push_subscriptions")
	one, two := d.server(paused, d.tasks, secret), d.alerts()
	for i := range 19 {
		d.enrol(two, strconv.Itoa(i))
	}
	left, right := d.newPhone("left"), d.newPhone("right")
	left.public = d.publicKey(two)
	right.public = left.public

	enrol := func(s *push.Service, p phone, to chan<- int) {
		r := httptest.NewRequestWithContext(context.WithoutCancel(t.Context()), http.MethodPost, "https://den.example/push/subscribe", strings.NewReader(p.json()))
		r.Header.Set("Origin", "https://den.example")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		to <- w.Code
	}
	first, second := make(chan int, 1), make(chan int, 1)
	go enrol(one, left, first)
	pause.Wait()
	go enrol(two, right, second)
	dbtest.WaitUntilBlocked(t, d.pool)
	pause.End()
	a, b := eventually.Receive(t, limit, "the first answer", first), eventually.Receive(t, limit, "the second answer", second)
	if a != http.StatusNoContent || b != http.StatusInsufficientStorage {
		t.Errorf("the servers gave %d and %d", a, b)
	}
	if n := d.count("SELECT count(*) FROM push_subscriptions"); n != 20 {
		t.Errorf("%d subscriptions were stored, want 20", n)
	}
}

func TestServersThatLookAtOnceSendOnce(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	one := d.alerts()
	two := d.server(dbtest.Another(t, d.pool), d.tasks, secret)
	d.enrol(one, "one")
	d.ask("first")

	arrived, release := make(chan struct{}), make(chan struct{})
	d.push.answers(func() (int, error) {
		close(arrived)
		<-release
		return http.StatusCreated, nil
	})
	done := make(chan error, 1)
	go func() { done <- one.Round(context.WithoutCancel(t.Context())) }()
	eventually.Receive(t, limit, "the message to be on its way", arrived)
	d.round(two)
	close(release)
	d.must(eventually.Receive(t, limit, "the first round to end", done))
	d.later()
	d.round(two)
	if n := len(d.push.received()); n != 1 {
		t.Errorf("%d messages were sent", n)
	}
}

func TestALostReplyAndATemporaryFailureAreTriedAgainLater(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	alerts := d.alerts()
	p := d.enrol(alerts, "private-endpoint")
	d.ask("first")

	d.push.answers(func() (int, error) { return 0, errors.New("the reply was lost") })
	d.round(alerts)
	d.round(alerts) // Too early for another try.
	if n := len(d.push.received()); n != 1 {
		t.Fatalf("%d messages were sent", n)
	}
	d.push.answers(status(http.StatusServiceUnavailable))
	d.later()
	d.round(alerts)
	if n := d.count("SELECT count(*) FROM push_deliveries WHERE due_at > now() + interval '1 minute' AND NOT done"); n != 1 {
		t.Error("the second pause is not longer")
	}
	d.push.answers(nil)
	d.later()
	d.round(alerts)
	d.later()
	d.round(alerts)
	messages := d.push.received()
	if len(messages) != 3 || d.read(p, messages[0]) != d.read(p, messages[2]) || messages[0].header.Get("Topic") != messages[2].header.Get("Topic") {
		t.Fatalf("%d messages were sent, want three with one reference and topic", len(messages))
	}

	// A push service that never recovers is given up.
	d.push.answers(status(http.StatusTooManyRequests))
	d.ask("second")
	for range 12 {
		d.round(alerts)
		d.later()
	}
	if n := len(d.push.received()) - 3; n != 8 {
		t.Errorf("there were %d tries, want 8", n)
	}
	if strings.Contains(d.logs.String(), "private-endpoint") {
		t.Error("the log names an endpoint")
	}
}

func TestARefusalOrARedirectIsNotTriedAgain(t *testing.T) {
	t.Parallel()
	for _, code := range []int{http.StatusBadRequest, http.StatusTemporaryRedirect} {
		d := newDen(t)
		alerts := d.alerts()
		d.enrol(alerts, "private-endpoint")
		d.ask("first")
		d.push.answers(status(code))
		d.round(alerts)
		d.later()
		d.round(alerts)
		if n := len(d.push.received()); n != 1 {
			t.Errorf("%d: %d requests were made", code, n)
		}
		if logs := d.logs.String(); !strings.Contains(logs, "refused") || strings.Contains(logs, "private-endpoint") {
			t.Errorf("%d: the log is %s", code, logs)
		}
	}
}

func TestASubscriptionThatIsGoneIsRetired(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(*den){
		"expired":    func(d *den) { d.push.answers(status(http.StatusGone)) },
		"unknown":    func(d *den) { d.push.answers(status(http.StatusNotFound)) },
		"unreadable": func(d *den) { d.exec("UPDATE push_subscriptions SET sealed = 'spoilt'") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := newDen(t)
			alerts := d.alerts()
			d.enrol(alerts, "one")
			d.ask("first")
			spoil(d)
			d.round(alerts)
			if n := d.count("SELECT (SELECT count(*) FROM push_subscriptions) + (SELECT count(*) FROM push_deliveries)"); n != 0 {
				t.Errorf("%d rows are left", n)
			}
		})
	}
}

func TestAnAbandonedSendIsRecovered(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	alerts := d.alerts()
	d.enrol(alerts, "one")
	d.ask("first")

	// The server stops while the message is on its way.
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	d.push.answers(func() (int, error) {
		stop()
		return 0, context.Canceled
	})
	if err := alerts.Round(ctx); err == nil {
		t.Fatal("the stopped round noted its result")
	}
	d.push.answers(nil)
	d.round(alerts)
	if n := len(d.push.received()); n != 1 {
		t.Fatalf("a claimed message was sent again at once: %d", n)
	}
	d.later()
	d.round(alerts)
	if n := len(d.push.received()); n != 2 || d.count("SELECT count(*) FROM push_deliveries WHERE done") != 1 {
		t.Errorf("%d messages were sent", n)
	}
}

// meddling does something between a claim and the check before sending, or fails.
type meddling struct {
	taskv1connect.TaskServiceClient
	beforeGet   func()
	list, reads error
}

func (m meddling) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if m.list != nil {
		return nil, m.list
	}
	return m.TaskServiceClient.List(ctx, r)
}

func (m meddling) Get(ctx context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	if m.reads != nil {
		return nil, m.reads
	}
	if m.beforeGet != nil {
		m.beforeGet()
	}
	return m.TaskServiceClient.Get(ctx, r)
}

func TestWhatIsNoLongerWantedIsNotSent(t *testing.T) {
	t.Parallel()
	for name, meddle := range map[string]func(*den){
		"answered": func(d *den) { d.answer("first") },
		"removed":  func(d *den) { d.exec("DELETE FROM push_subscriptions") },
		"taken":    func(d *den) { d.exec("UPDATE push_deliveries SET claim = 'another sender'") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := newDen(t)
			alerts := d.server(d.pool, meddling{TaskServiceClient: d.tasks, beforeGet: func() { meddle(d) }}, secret)
			d.enrol(alerts, "one")
			d.ask("first")
			d.round(alerts)
			if n := len(d.push.received()); n != 0 {
				t.Errorf("%d messages were sent", n)
			}
		})
	}
	// Nor is a retry, once the decision has been made.
	d := newDen(t)
	alerts := d.alerts()
	d.enrol(alerts, "one")
	d.ask("first")
	d.push.answers(status(http.StatusInternalServerError))
	d.round(alerts)
	d.answer("first")
	d.later()
	d.round(alerts)
	if n := len(d.push.received()); n != 1 {
		t.Errorf("%d messages were sent", n)
	}
}

func TestOnlyWhatWasSentCountsAsATry(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	alerts := d.alerts()
	d.enrol(alerts, "one")
	d.ask("first")
	unreadable := errors.New("the tasks cannot be read")
	failing := d.server(d.pool, meddling{TaskServiceClient: d.tasks, reads: unreadable}, secret)
	for range 9 {
		if err := failing.Round(t.Context()); !errors.Is(err, unreadable) {
			t.Fatalf("the round gave %v", err)
		}
		d.later()
	}
	d.round(alerts)
	if n := len(d.push.received()); n != 1 {
		t.Errorf("%d messages were sent", n)
	}
}

func TestAnotherSecretNeedsANewKeyAndEnrolment(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	before := d.alerts()
	old := d.enrol(before, "one")
	public := old.public
	d.ask("first")

	after := d.server(d.pool, d.tasks, "another secret of the server")
	if err := after.Round(t.Context()); err == nil || !strings.Contains(err.Error(), "another server secret") {
		t.Fatalf("the round gave %v", err)
	}
	if n := d.count("SELECT count(*) FROM push_subscriptions"); n != 1 {
		t.Fatal("a round removed the subscription")
	}
	d.expect(d.call(after, http.MethodPost, "/push/subscribe", old.json()), http.StatusConflict)
	if n := d.count("SELECT count(*) FROM push_subscriptions"); n != 1 {
		t.Fatal("a refused browser removed the subscription")
	}
	replaced := d.publicKey(after)
	if replaced == public || d.count("SELECT count(*) FROM push_subscriptions") != 0 {
		t.Fatal("the old key or its subscription is still there")
	}
	d.expect(d.call(after, http.MethodPost, "/push/subscribe", old.json()), http.StatusConflict)
	p := d.enrol(after, "one")
	d.round(after)
	messages := d.push.received()
	if len(messages) != 1 {
		t.Fatalf("%d messages were sent", len(messages))
	}
	d.read(p, messages[0])
	d.signedBy(messages[0], replaced)

	// What is too short to have been sealed is replaced as well.
	d.exec("UPDATE push_key SET sealed = 'x'")
	if got := d.publicKey(after); got == replaced {
		t.Error("the spoilt key is still there")
	}
}

func TestServersThatNeedAKeyAtOnceMakeOne(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	paused, pause := dbtest.Pausing(t, d.pool, "INSERT INTO push_key")
	one, two := d.server(paused, d.tasks, secret), d.alerts()

	ask := func(s *push.Service, to chan<- string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequestWithContext(context.WithoutCancel(t.Context()), http.MethodPost, "https://den.example/push/key", nil)
		r.Header.Set("Origin", "https://den.example")
		s.Handler().ServeHTTP(w, r)
		to <- w.Body.String()
	}
	first, second := make(chan string, 1), make(chan string, 1)
	go ask(one, first)
	pause.Wait()
	go ask(two, second)
	dbtest.WaitUntilBlocked(t, d.pool)
	pause.End()
	a, b := eventually.Receive(t, limit, "the first key", first), eventually.Receive(t, limit, "the second key", second)
	if a != b || !strings.Contains(a, "publicKey") {
		t.Errorf("the servers gave %q and %q", a, b)
	}
}

func TestAFailingDatabaseIsReportedAndHoldsNothingUp(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	alerts := d.alerts()
	p := d.enrol(alerts, "one")
	d.ask("first")
	broken := func(text string) *push.Service { return d.server(dbtest.Breaking(t, d.pool, text), d.tasks, secret) }

	for _, request := range []struct{ broken, path string }{
		{"LOCK TABLE push_key", "/push/key"},
		{"SELECT sealed FROM push_key", "/push/key"},
		{"LOCK TABLE push_key", "/push/subscribe"},
		{"SELECT sealed FROM push_key", "/push/subscribe"},
		{"INSERT INTO push_subscriptions", "/push/subscribe"},
		{"DELETE FROM push_subscriptions WHERE", "/push/unsubscribe"},
	} {
		d.expect(d.call(broken(request.broken), http.MethodPost, request.path, p.json()), http.StatusServiceUnavailable)
	}
	for _, text := range []string{
		"SELECT EXISTS", "SELECT sealed FROM push_key", "INSERT INTO push_decisions",
		"UPDATE push_deliveries SET claim", "SET attempts = attempts + 1",
	} {
		d.later()
		if err := broken(text).Round(t.Context()); err == nil {
			t.Errorf("a round without %q succeeded", text)
		}
	}
	unreadable := errors.New("the tasks cannot be read")
	for name, tasks := range map[string]meddling{
		"list": {TaskServiceClient: d.tasks, list: unreadable},
		"get":  {TaskServiceClient: d.tasks, reads: unreadable},
	} {
		d.later()
		if err := d.server(d.pool, tasks, secret).Round(t.Context()); !errors.Is(err, unreadable) {
			t.Errorf("%s: the round gave %v", name, err)
		}
	}
	if n := len(d.push.received()); n != 0 {
		t.Errorf("%d messages were sent", n)
	}
}

func TestATestAlertGoesOnlyToTheStoredSubscriptionOfTheDeviceThatAsks(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	alerts := d.alerts()
	public := d.publicKey(alerts)
	one := d.enrol(alerts, "one")
	d.enrol(alerts, "two")

	// Keys and a message in the request count for nothing.
	claimed := one
	claimed.private = d.newPhone("other").private
	d.expect(d.call(alerts, http.MethodPost, "/push/test", claimed.json()), http.StatusNoContent)
	d.expect(d.call(alerts, http.MethodPost, "/push/test", `{"endpoint":"`+one.endpoint+`","message":"mine"}`), http.StatusBadRequest)

	messages := d.push.received()
	if len(messages) != 1 || messages[0].endpoint != one.endpoint {
		t.Fatalf("the messages are %v, want one to the device that asked", messages)
	}
	d.signedBy(messages[0], public)
	if got := string(d.plain(one, messages[0])); got != `{"test":"alert"}` {
		t.Errorf("the message is %q", got)
	}
	if n := d.count("SELECT (SELECT count(*) FROM push_decisions) + (SELECT count(*) FROM push_deliveries)"); n != 0 {
		t.Errorf("the test left %d records", n)
	}

	// A real alert is as before, and the test cannot replace it.
	d.ask("first")
	d.round(alerts)
	alerted := d.push.received()[1:]
	if len(alerted) != 2 {
		t.Fatalf("%d alerts were sent about the decision", len(alerted))
	}
	for _, m := range alerted {
		if m.header.Get("Topic") == messages[0].header.Get("Topic") || messages[0].header.Get("Topic") == "" {
			t.Errorf("the topics are %q and %q", m.header.Get("Topic"), messages[0].header.Get("Topic"))
		}
		if m.endpoint == one.endpoint {
			d.read(one, m)
		}
	}
}

func TestATestAlertThatCannotBeSentIsSaidToFail(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	alerts := d.alerts()
	p := d.enrol(alerts, "private-endpoint")
	try := func(s *push.Service, body string, want int, header ...string) {
		t.Helper()
		got := d.call(s, http.MethodPost, "/push/test", body, header...)
		d.expect(got, want)
		if strings.Contains(got.Body.String(), "private-endpoint") {
			t.Errorf("the answer names the endpoint: %s", got.Body)
		}
	}

	try(alerts, d.newPhone("unknown").json(), http.StatusGone)
	for _, origin := range []string{"", "https://evil.example"} {
		try(alerts, p.json(), http.StatusForbidden, "Origin", origin)
	}
	try(alerts, `{"endpoint":"`+strings.Repeat("a", 5000)+`"}`, http.StatusBadRequest)
	for _, broken := range []string{"SELECT sealed FROM push_subscriptions", "SELECT sealed FROM push_key"} {
		try(d.server(dbtest.Breaking(t, d.pool, broken), d.tasks, secret), p.json(), http.StatusServiceUnavailable)
	}
	if n := len(d.push.received()); n != 0 {
		t.Fatalf("%d messages were sent", n)
	}

	for _, refusal := range []struct {
		answer func() (int, error)
		want   int
	}{
		{status(http.StatusGone), http.StatusGone},
		{status(http.StatusNotFound), http.StatusGone},
		{status(http.StatusInternalServerError), http.StatusBadGateway},
		{status(http.StatusTemporaryRedirect), http.StatusBadGateway},
		{func() (int, error) { return 0, errors.New("the reply was lost") }, http.StatusBadGateway},
	} {
		before := len(d.push.received())
		d.push.answers(refusal.answer)
		try(alerts, p.json(), refusal.want)
		if n := len(d.push.received()) - before; n != 1 {
			t.Errorf("%d attempts were made", n)
		}
	}
	d.push.answers(nil)
	if strings.Contains(d.logs.String(), "private-endpoint") {
		t.Error("the log names an endpoint")
	}
	if n := d.count("SELECT count(*) FROM push_subscriptions"); n != 1 {
		t.Fatalf("a test left %d subscriptions", n)
	}

	before := len(d.push.received())
	d.exec("UPDATE push_key SET sealed = 'x'")
	try(alerts, p.json(), http.StatusGone)
	d.exec("DELETE FROM push_key")
	try(alerts, p.json(), http.StatusGone)
	d.expect(d.call(alerts, http.MethodPost, "/push/unsubscribe", p.json()), http.StatusNoContent)
	try(alerts, p.json(), http.StatusGone)
	if n := len(d.push.received()) - before; n != 0 {
		t.Errorf("%d messages were sent without an enrolment", n)
	}
}

func TestAServerKeepsLookingUntilItStops(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	alerts := d.alerts()
	d.enrol(alerts, "one")
	d.ask("first")

	watch := func(s *push.Service, what string, seen func() bool) {
		ctx, stop := context.WithCancel(t.Context())
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			s.Watch(ctx, 10*time.Millisecond)
		}()
		eventually.Within(t, limit, what, func() error {
			if !seen() {
				return errors.New("not yet")
			}
			return nil
		})
		stop()
		eventually.Receive(t, limit, "the watch to stop", stopped)
	}
	watch(alerts, "the alert", func() bool { return len(d.push.received()) == 1 })
	watch(d.server(dbtest.Breaking(t, d.pool, "SELECT EXISTS"), d.tasks, secret), "the failure in the log",
		func() bool { return strings.Contains(d.logs.String(), "a round failed") })
}

func TestACaseOfTroubleIsAlertedOnceAndLeadsToThePage(t *testing.T) {
	d := newDen(t)
	s := d.alerts()
	p := d.enrol(s, "pixel")
	s.Troubles = func(context.Context) ([]string, error) { return []string{"trouble:stuck|month@1"}, nil }
	d.round(s)
	d.later()
	d.round(s)
	messages := d.push.received()
	if len(messages) != 1 {
		t.Fatalf("%d messages", len(messages))
	}
	var said map[string]string
	d.must(json.Unmarshal(d.plain(p, messages[0]), &said))
	if said["trouble"] == "" || said["decision"] != said["trouble"] {
		t.Fatalf("said %v", said)
	}
	got := d.call(s, http.MethodGet, "/push/decision?ref="+said["trouble"], "", "Sec-Fetch-Site", "none")
	d.expect(got, http.StatusSeeOther)
	if to := got.Header().Get("Location"); to != "/trouble" {
		t.Errorf("leads to %q", to)
	}
	// A case that is gone before its alert is sent is not told.
	looks := 0
	s.Troubles = func(context.Context) ([]string, error) {
		if looks++; looks > 1 {
			return nil, nil
		}
		return []string{"trouble:stuck|month@2"}, nil
	}
	d.later()
	d.round(s)
	if n := len(d.push.received()); n != 1 {
		t.Errorf("%d messages", n)
	}
	// Decisions are told even when the cases cannot be read.
	s.Troubles = func(context.Context) ([]string, error) { return nil, errors.New("broken") }
	d.ask("ask-1")
	d.round(s)
	if n := len(d.push.received()); n != 2 {
		t.Errorf("%d messages", n)
	}
}
