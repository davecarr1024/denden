package heartbeat_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/heartbeat"
)

func TestOnlyAnHTTPSAddressIsTaken(t *testing.T) {
	for _, address := range []string{"", "secret", "http://watcher.example/secret", "https:///secret", "https://%secret"} {
		if _, err := heartbeat.New(address); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("New(%q) = %v", address, err)
		}
	}
}

func TestASignalCarriesNothingAndNoErrorHoldsItsAddress(t *testing.T) {
	status := http.StatusOK
	var seen []string
	watcher := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.String())
		if r.ContentLength > 0 {
			t.Error("the signal carries something")
		}
		w.Header().Set("Location", "/elsewhere")
		w.WriteHeader(status)
	}))
	defer watcher.Close()
	s, err := heartbeat.New(watcher.URL + "/secret")
	if err != nil {
		t.Fatal(err)
	}
	s.Client = watcher.Client()
	if err := s.Send(t.Context()); err != nil || len(seen) != 1 || seen[0] != "GET /secret" {
		t.Fatal(err, seen)
	}
	status = http.StatusNoContent
	if err := s.Send(t.Context()); err != nil {
		t.Error(err)
	}
	// A redirect is not followed: it would say the address to another host.
	status, seen = http.StatusFound, nil
	if err := s.Send(t.Context()); err == nil || !strings.Contains(err.Error(), "302") || len(seen) != 1 {
		t.Error(err, seen)
	}
	status = http.StatusNotFound
	if err := s.Send(t.Context()); err == nil || !strings.Contains(err.Error(), "404") || strings.Contains(err.Error(), "secret") {
		t.Error(err)
	}
	watcher.Close()
	if err := s.Send(t.Context()); err == nil || strings.Contains(err.Error(), "secret") {
		t.Error(err)
	}
}
