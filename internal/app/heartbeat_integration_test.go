//go:build integration

package app_test

import (
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// The address of the heartbeat is secret, so no log holds any of it, and a server
// runs whatever it is given.
func TestAServerRunsAndKeepsTheHeartbeatAddressToItself(t *testing.T) {
	t.Parallel()
	for said, address := range map[string]string{
		"no heartbeat": "http://watcher.example/secret",
		"trouble: a look or its heartbeat failed": "https://127.0.0.1:1/secret",
	} {
		t.Run(said, func(t *testing.T) {
			t.Parallel()
			server := servertest.Start(t, dbtest.URL(dbtest.New(t)), map[string]string{config.Heartbeat: address})
			server.WaitReady()
			server.Logs.Wait(t, said, nil)
			if logs := server.Logs.String(); strings.Contains(logs, "secret") {
				t.Errorf("the logs hold the address:\n%s", logs)
			}
		})
	}
}
