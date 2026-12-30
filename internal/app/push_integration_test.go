//go:build integration

package app_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// The route of a test alert is behind the same guards as the other push routes.
func TestOnlyAServerWithAPublicNameSendsTestAlerts(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	unnamed := servertest.Start(t, dbtest.URL(pool))
	unnamed.WaitReady()
	named := servertest.Start(t, dbtest.URL(pool), env{config.PublicName: "den.example", config.PeopleAddr: "localhost:0", config.People: "ann"})
	named.WaitReady()

	for _, sent := range []struct {
		server *servertest.Server
		host   string // Empty is the server's own address.
		want   int
	}{
		{server: unnamed, want: http.StatusNotFound},
		{server: named, host: "evil.example", want: http.StatusMisdirectedRequest},
		// It has the route, and no such subscription.
		{server: named, want: http.StatusGone},
	} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, sent.server.Entrance+"/push/test",
			strings.NewReader(`{"endpoint":"https://fcm.googleapis.com/fcm/send/nobody"}`))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Origin", sent.server.Entrance)
		request.Header.Set("Tailscale-User-Login", "ann")
		if sent.host != "" {
			request.Host = sent.host
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != sent.want {
			t.Errorf("a test alert at %q gave %s, want %d", sent.host, response.Status, sent.want)
		}
	}
}
