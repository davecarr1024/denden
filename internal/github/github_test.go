package github_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
)

func TestABranchIsMadeOnceThoughTheAnswerIsLost(t *testing.T) {
	hub := githubtest.New(t, nil)
	client := hub.Client()
	hub.LoseAnswers(1)
	for range 2 {
		if err := client.CreateBranch(t.Context(), "denden/a", hub.Base); err != nil {
			t.Fatal(err)
		}
	}
	at, found, err := client.Branch(t.Context(), "denden/a")
	if err != nil || !found || at != hub.Base {
		t.Fatalf("got %q, %v, %v", at, found, err)
	}
}

func TestWhatLandedIsRead(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	commits, total, err := answering(t, http.StatusOK, `{"total_commits":3,"commits":[{"sha":"a","commit":{"message":"m"}}]}`).Compare(ctx, "b", "c", 1, 1)
	if err != nil || total != 3 || len(commits) != 1 || commits[0].SHA != "a" || commits[0].Commit.Message != "m" {
		t.Errorf("compared: %v, %d, %v", commits, total, err)
	}
	pulls, err := answering(t, http.StatusOK, `[{"number":2,"merged_at":null,"merge_commit_sha":"d"}]`).PullsOf(ctx, "a")
	if err != nil || len(pulls) != 1 || !pulls[0].MergedAt.IsZero() || pulls[0].MergeCommit != "d" {
		t.Errorf("pulls: %v, %v", pulls, err)
	}
	full := "[" + strings.Repeat(`{"sha":"a"},`, 99) + `{"sha":"a"}]`
	if all, err := answering(t, http.StatusOK, full).PullCommits(ctx, 2); err != nil || len(all) != 300 {
		t.Errorf("commits of a pull request: %d, %v", len(all), err)
	}
	if _, err := answering(t, http.StatusBadGateway, `{}`).PullCommits(ctx, 2); err == nil {
		t.Error("a failure was not said")
	}
	if _, found, err := answering(t, http.StatusNotFound, `{}`).CommentNumbered(ctx, 1); found || err != nil {
		t.Errorf("a comment that is gone: %t, %v", found, err)
	}
	if c, found, err := answering(t, http.StatusOK, `{"body":"b"}`).CommentNumbered(ctx, 1); !found || err != nil || c.Body != "b" {
		t.Errorf("a comment: %v, %t, %v", c, found, err)
	}
}

// answering is a client of a server that answers every request the same way,
// after giving a token.
func answering(t *testing.T, status int, body string) github.Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return github.Client{HTTP: server.Client(), API: server.URL, Repository: githubtest.Name, Tokens: fixed{}}
}

type fixed struct{ err error }

func (f fixed) Token(context.Context) (string, error) { return "secret-token", f.err }

// every makes one call of each kind, and returns their errors.
func every(ctx context.Context, c github.Client) []error {
	_, _, branch := c.Branch(ctx, "a")
	create := c.CreateBranch(ctx, "a", "b")
	_, runs := c.Runs(ctx, "a")
	_, jobs := c.Jobs(ctx, 1)
	_, log := c.JobLog(ctx, 1, 10)
	_, _, open := c.OpenPull(ctx, "a", "main")
	_, pull := c.CreatePull(ctx, "a", "main", "t", "b")
	_, rules := c.Rules(ctx, "main")
	_, _, made := c.BranchMade(ctx, "a")
	_, one := c.Pull(ctx, 1)
	_, base := c.MergeBase(ctx, "a", "b")
	_, comments := c.Comments(ctx, time.Now())
	_, say := c.Say(ctx, 1, "a")
	return []error{branch, create, runs, jobs, log, open, pull, rules, made, one, base, comments, say}
}

func TestErrorsSayWhatFailedAndNeverTheToken(t *testing.T) {
	unreachable := answering(t, http.StatusOK, "")
	unreachable.API = "http://127.0.0.1:1"
	unreadable := answering(t, http.StatusOK, "")
	unreadable.API = "://"
	tokenless := answering(t, http.StatusOK, "")
	tokenless.Tokens = fixed{errors.New("no token")}
	for name, client := range map[string]github.Client{
		"refused":     answering(t, http.StatusForbidden, `{"message":"no"}`),
		"unreachable": unreachable,
		"unreadable":  unreadable,
		"tokenless":   tokenless,
	} {
		for i, err := range every(t.Context(), client) {
			if err == nil || strings.Contains(err.Error(), "secret-token") {
				t.Errorf("%s, call %d: got %v", name, i, err)
			}
		}
	}
	garbled := answering(t, http.StatusOK, "nonsense")
	if _, err := garbled.Runs(t.Context(), "a"); err == nil {
		t.Error("nonsense was accepted")
	}
}

func TestRunsThatAreNotAllShownAreAnError(t *testing.T) {
	t.Parallel()
	runs, err := answering(t, http.StatusOK, `{"total_count": 2, "workflow_runs": [{"id": 1}]}`).Runs(t.Context(), "abc")
	if err == nil || !strings.Contains(err.Error(), "2 runs") {
		t.Errorf("got %v, %v", runs, err)
	}
}

func TestALogThatBreaksOffIsAnError(t *testing.T) {
	client := answering(t, http.StatusOK, "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte("short"))
	}))
	t.Cleanup(server.Close)
	client.API = server.URL
	if _, err := client.JobLog(t.Context(), 1, 10); err == nil {
		t.Fatal("half a log was accepted")
	}
}

func TestALongLogIsCutFromTheStart(t *testing.T) {
	long := strings.Repeat("x", 100<<10) + "end"
	log, err := answering(t, http.StatusOK, long).JobLog(t.Context(), 1, 5)
	if err != nil || string(log) != "xxend" {
		t.Fatalf("got %q, %v", log, err)
	}
}

func TestKeys(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	other, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	encoded := func(der []byte, err error) []byte {
		if err != nil {
			t.Fatal(err)
		}
		return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	}
	for name, key := range map[string][]byte{
		"PKCS 1": encoded(x509.MarshalPKCS1PrivateKey(rsaKey), nil),
		"PKCS 8": encoded(x509.MarshalPKCS8PrivateKey(rsaKey)),
	} {
		if parsed, err := github.ParseKey(key); err != nil || !parsed.Equal(rsaKey) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, key := range map[string][]byte{
		"not PEM": []byte("secret"),
		"not RSA": encoded(x509.MarshalPKCS8PrivateKey(other)),
		"garbage": encoded([]byte("secret"), nil),
	} {
		if _, err := github.ParseKey(key); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestAnAppKeepsItsTokenUntilItIsNearlyOver(t *testing.T) {
	var asked int
	answer := `{"token":"t","expires_at":"2030-01-01T01:00:00Z"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if asked == 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"repositories":["project"]`) || strings.Contains(string(body), "workflows") {
			t.Errorf("asked for %s", body)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(server.Close)
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	app := githubtest.New(t, nil).App()
	app.HTTP, app.API, app.Now = server.Client(), server.URL, func() time.Time { return now }
	token := func() error {
		_, err := app.Token(t.Context())
		return err
	}
	if err := errors.Join(token(), token()); err != nil || asked != 1 {
		t.Fatalf("asked %d times: %v", asked, err)
	}
	now = now.Add(56 * time.Minute)
	if err := token(); err != nil || asked != 2 {
		t.Fatalf("asked %d times: %v", asked, err)
	}
	if err := token(); err == nil {
		t.Fatal("a refusal gave a token")
	}
	answer = `{}`
	if err := token(); err == nil {
		t.Fatal("an empty answer gave a token")
	}
	// A key this short cannot sign with this hash.
	app.Key = &rsa.PrivateKey{PublicKey: rsa.PublicKey{N: big.NewInt(1), E: 3}, D: big.NewInt(1)}
	if err := token(); err == nil {
		t.Fatal("a broken key signed")
	}
}

func TestAnAppSaysWhichAccountItCommentsAs(t *testing.T) {
	app := githubtest.New(t, nil).App()
	if login, err := app.Login(t.Context()); err != nil || login != githubtest.Bot {
		t.Fatalf("got %q, %v", login, err)
	}
	for _, client := range []github.Client{answering(t, http.StatusOK, "{}"), answering(t, http.StatusForbidden, "{}")} {
		app.HTTP, app.API = client.HTTP, client.API
		if login, err := app.Login(t.Context()); err == nil {
			t.Errorf("got %q", login)
		}
	}
	app.Key = &rsa.PrivateKey{PublicKey: rsa.PublicKey{N: big.NewInt(1), E: 3}, D: big.NewInt(1)}
	if _, err := app.Login(t.Context()); err == nil {
		t.Error("a broken key signed")
	}
}
