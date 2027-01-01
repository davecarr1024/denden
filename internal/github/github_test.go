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
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
)

func TestABranchIsMadeOnceThoughTheAnswerIsLost(t *testing.T) {
	hub := githubtest.New(t, nil)
	client := hub.Client()
	hub.LoseAnswers(1)
	for range 2 {
		if err := client.CreateBranch(githubtest.As(t.Context(), publish.PublishChange.Name, publish.PublishChange.Version), "denden/a", hub.Base); err != nil {
			t.Fatal(err)
		}
	}
	at, found, err := client.Branch(t.Context(), "denden/a")
	if err != nil || !found || at != hub.Base {
		t.Fatalf("got %q, %v, %v", at, found, err)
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
	_, pulls := c.OpenPulls(ctx)
	return []error{branch, create, runs, jobs, log, open, pull, rules, made, one, base, comments, say, pulls}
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

func TestOnlyWhatGitHubCannotAnswerNowIsAway(t *testing.T) {
	t.Parallel()
	asked := func(client github.Client) error {
		_, err := client.Runs(t.Context(), "a")
		return err
	}
	for name, test := range map[string]struct {
		status int
		body   string
		away   bool
	}{
		"408":          {http.StatusRequestTimeout, `{}`, true},
		"429":          {http.StatusTooManyRequests, `{}`, true},
		"500":          {http.StatusInternalServerError, `{}`, true},
		"503":          {http.StatusServiceUnavailable, `nonsense`, true},
		"a rate limit": {http.StatusForbidden, `{"message":"You have exceeded a secondary Rate Limit"}`, true},
		"403":          {http.StatusForbidden, `{"message":"no"}`, false},
		"401":          {http.StatusUnauthorized, `{}`, false},
		"404":          {http.StatusNotFound, `{}`, false},
		"422":          {http.StatusUnprocessableEntity, `{}`, false},
		"nonsense":     {http.StatusOK, `nonsense`, false},
		"half of JSON": {http.StatusOK, `{"total_count":`, false},
		"success":      {http.StatusOK, `{}`, false},
	} {
		if err := asked(answering(t, test.status, test.body)); github.Away(err) != test.away {
			t.Errorf("%s: got %v", name, err)
		}
	}
	unreachable := answering(t, http.StatusOK, "")
	unreachable.API = "http://127.0.0.1:1"
	for i, err := range every(t.Context(), unreachable) {
		if !github.Away(err) {
			t.Errorf("unreachable, call %d: got %v", i, err)
		}
	}
	cut := answering(t, http.StatusOK, "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte(`{"total_count":`))
	}))
	t.Cleanup(server.Close)
	cut.API = server.URL
	_, log := cut.JobLog(t.Context(), 1, 10)
	app := githubtest.New(t, nil).App()
	app.HTTP, app.API = server.Client(), server.URL
	_, token := app.Token(t.Context())
	for name, err := range map[string]error{"an answer": asked(cut), "a log": log, "a token": token} {
		if !github.Away(err) {
			t.Errorf("%s that is cut off: got %v", name, err)
		}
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

// What a caller may write, as GitHub itself sees it from the token, and who may move main.
func TestATokenAllowsWhatTheContractPermits(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		contract                  string
		version                   int32
		branch, pull, say, moving bool
	}{
		"publishing":                  {publish.PublishChange.Name, publish.PublishChange.Version, true, true, true, false},
		"landing":                     {publish.LandChange.Name, publish.LandChange.Version, true, false, false, true},
		"reading":                     {publish.AssessChange.Name, publish.AssessChange.Version, false, false, false, false},
		"a version that nobody knows": {publish.PublishChange.Name, 1 << 20, false, false, false, false},
		"outside of an attempt":       {"", 0, false, true, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			hub := githubtest.New(t, nil)
			hub.LetIn()
			client, ctx := hub.Client(), t.Context()
			if test.contract != "" {
				ctx = githubtest.As(ctx, test.contract, test.version)
			}
			_, pull := client.CreatePull(ctx, "a", "main", "t", "b")
			_, say := client.Say(ctx, 1, "a")
			for what, one := range map[string]struct {
				err  error
				want bool
			}{
				"a branch":       {client.CreateBranch(ctx, "a", hub.Base), test.branch},
				"a pull request": {pull, test.pull},
				"a comment":      {say, test.say},
				"main":           {client.Advance(ctx, "main", hub.Base), test.moving},
			} {
				if (one.err == nil) != one.want {
					t.Errorf("%s: got %v", what, one.err)
				}
			}
			// Everyone may read.
			if _, _, err := client.Branch(ctx, "main"); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestATokenIsNotPassedOnToAnotherContract(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, nil)
	client := hub.Client()
	publishing := githubtest.As(t.Context(), publish.PublishChange.Name, publish.PublishChange.Version)
	reading := githubtest.As(t.Context(), publish.AssessChange.Name, publish.AssessChange.Version)
	if err := client.CreateBranch(publishing, "a", hub.Base); err != nil {
		t.Fatal(err)
	}
	if err := client.CreateBranch(reading, "b", hub.Base); err == nil {
		t.Error("a contract that only reads wrote with another's token")
	}
	if err := client.CreateBranch(publishing, "c", hub.Base); err != nil {
		t.Error(err)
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

func TestAllOpenPullRequestsAreRead(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		size, number := map[string]int{"1": 100, "2": 1}[r.URL.Query().Get("page")], `{"number": 7}`
		_, _ = w.Write([]byte("[" + strings.TrimSuffix(strings.Repeat(number+",", size), ",") + "]"))
	}))
	t.Cleanup(server.Close)
	client := github.Client{HTTP: server.Client(), API: server.URL, Repository: githubtest.Name, Tokens: fixed{}}
	pulls, err := client.OpenPulls(t.Context())
	if err != nil || len(pulls) != 101 || pulls[100].Number != 7 {
		t.Errorf("got %d pull requests, %v", len(pulls), err)
	}
}
