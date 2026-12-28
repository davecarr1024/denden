package app_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"github.com/davecarr1024/denden/internal/app"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// publisherSettings names a server that is not there, and a key file with the
// given contents.
func publisherSettings(t *testing.T, key []byte) env {
	t.Helper()
	file := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(file, key, 0o600); err != nil {
		t.Fatal(err)
	}
	return env{
		config.ServerURL: "http://127.0.0.1:1", config.WorkerName: "p", config.GitHubRepository: "owner/name",
		config.GitHubAppID: "1", config.GitHubInstallation: "2", config.GitHubKeyFile: file,
	}
}

func TestPublisherRunsUntilItIsStopped(t *testing.T) {
	t.Parallel()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	settings := publisherSettings(t, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	ctx, stop := context.WithCancel(t.Context())
	logs, done := &servertest.Logs{}, make(chan int, 1)
	go func() {
		done <- app.Run(ctx, []string{"publisher"}, func(key string) string { return settings[key] }, logs, logs)
	}()
	logs.Wait(t, "publishing", servertest.Fields{"repository": "owner/name"})
	stop()
	if code := <-done; code != 0 {
		t.Fatalf("exit code %d: %s", code, logs)
	}
}

func TestPublisherNeedsAUsableKey(t *testing.T) {
	t.Parallel()
	for name, settings := range map[string]env{"no settings": {}, "no key": publisherSettings(t, []byte("nonsense"))} {
		t.Run(name, func(t *testing.T) {
			if code, logs := run(t, settings, "publisher"); code != 1 {
				t.Errorf("exit code %d: %s", code, logs)
			}
		})
	}
}
