// Package heartbeat tells a watcher outside the machine that Denden is alive, so
// that the watcher can say when it no longer is. The signal carries nothing.
package heartbeat

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// patience is how long the watcher may take to answer.
const patience = 10 * time.Second

// Sender sends the signal. Its address is a secret: whoever knows it can say that
// Denden is alive. So no error of this package holds it, or any part of it.
type Sender struct {
	// Client sends it. Tests give their own.
	Client  *http.Client
	address string
}

// New returns a sender to an https address.
func New(address string) (*Sender, error) {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return nil, errors.New("the heartbeat address is not an https address")
	}
	return &Sender{Client: &http.Client{Timeout: patience}, address: address}, nil
}

// stay follows no redirect. Following one would name the address to whoever it
// leads to.
func stay(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// Send sends one signal.
func (s *Sender) Send(ctx context.Context) error {
	// New has parsed the address, so only the sending can fail.
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.address, nil)
	var response *http.Response
	if err == nil {
		client := *s.Client
		client.CheckRedirect = stay
		response, err = client.Do(request)
	}
	if err != nil {
		return errors.New("the heartbeat could not be sent") // What Do says holds the address.
	}
	_ = response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return fmt.Errorf("the watcher answered the heartbeat with %d", response.StatusCode)
	}
	return nil
}
