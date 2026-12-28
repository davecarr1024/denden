package github

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// App gets tokens for one installation of a GitHub App. A token is limited to
// one repository and to the permissions that publishing needs, whatever else
// the App was granted.
type App struct {
	HTTP *http.Client
	API  string
	// ID and Installation name the App and where it is installed.
	ID, Installation int64
	// Repository is the name of the repository, without its owner.
	Repository string
	Key        *rsa.PrivateKey
	Now        func() time.Time

	mu      sync.Mutex
	token   string
	expires time.Time
}

// Permissions are what a token may do. None of them reaches workflow files or
// settings.
var Permissions = map[string]string{"contents": "write", "pull_requests": "write", "actions": "read"}

// ParseKey reads the private key that GitHub gives for an App. Its errors do
// not repeat any of it.
func ParseKey(text []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(text)
	if block == nil {
		return nil, errors.New("the key of the GitHub App is not in PEM form")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ok := parsed.(*rsa.PrivateKey)
	if err != nil || !ok {
		return nil, errors.New("the key of the GitHub App is not an RSA private key")
	}
	return key, nil
}

// Token returns a token that lasts for at least five more minutes.
func (a *App) Token(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.Now()
	if a.expires.Sub(now) > 5*time.Minute {
		return a.token, nil
	}
	signed, err := a.sign(now)
	if err != nil {
		return "", err
	}
	path := "/app/installations/" + strconv.FormatInt(a.Installation, 10) + "/access_tokens"
	response, err := send(ctx, a.HTTP, http.MethodPost, a.API, path, signed, map[string]any{
		"repositories": []string{a.Repository}, "permissions": Permissions,
	})
	if err != nil {
		return "", err
	}
	defer func() { _ = response.Body.Close() }()
	var answer struct {
		Token   string    `json:"token"`
		Expires time.Time `json:"expires_at"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxAnswer)).Decode(&answer); err != nil || answer.Token == "" {
		return "", errors.New("GitHub gave no token for the App")
	}
	a.token, a.expires = answer.Token, answer.Expires
	return a.token, nil
}

// Login returns the account name that the App comments under.
func (a *App) Login(ctx context.Context) (string, error) {
	signed, err := a.sign(a.Now())
	if err != nil {
		return "", err
	}
	response, err := send(ctx, a.HTTP, http.MethodGet, a.API, "/app", signed, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = response.Body.Close() }()
	var answer struct {
		Slug string `json:"slug"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxAnswer)).Decode(&answer); err != nil || answer.Slug == "" {
		return "", errors.New("GitHub does not say what the App is called")
	}
	return answer.Slug + "[bot]", nil
}

// sign makes the short-lived statement by which an App says who it is.
func (a *App) sign(now time.Time) (string, error) {
	// The start is set back, in case GitHub's clock is behind.
	claims := fmt.Sprintf(`{"iat":%d,"exp":%d,"iss":"%d"}`,
		now.Add(-time.Minute).Unix(), now.Add(9*time.Minute).Unix(), a.ID)
	encode := base64.RawURLEncoding.EncodeToString
	signing := encode([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + encode([]byte(claims))
	sum := sha256.Sum256([]byte(signing))
	signature, err := rsa.SignPKCS1v15(rand.Reader, a.Key, crypto.SHA256, sum[:])
	if err != nil {
		return "", fmt.Errorf("sign as the GitHub App: %w", err)
	}
	return signing + "." + encode(signature), nil
}
