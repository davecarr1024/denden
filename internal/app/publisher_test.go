package app_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"maps"
	"slices"
	"testing"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/app"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// publisherSettings names a server that is not there, and the given key.
func publisherSettings(key []byte) env {
	return env{
		config.ServerURL: "http://127.0.0.1:1", config.WorkerName: "p", config.GitHubRepository: "owner/name",
		config.GitHubAppID: "1", config.GitHubInstallation: "2", config.GitHubKey: string(key),
	}
}

// usableSettings are publisherSettings with a key made for the test.
func usableSettings(t *testing.T) env {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return publisherSettings(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
}

func TestPublisherRunsUntilItIsStopped(t *testing.T) {
	t.Parallel()
	settings := usableSettings(t)
	ctx, stop := context.WithCancel(t.Context())
	logs, done := &servertest.Logs{}, make(chan int, 1)
	go func() {
		done <- app.Run(ctx, []string{"publisher"}, environment(settings), logs, logs)
	}()
	logs.Wait(t, "publishing", servertest.Fields{"repository": "owner/name"})
	stop()
	if code := <-done; code != 0 {
		t.Fatalf("exit code %d: %s", code, logs)
	}
}

func TestPublisherNeedsAUsableKeyAndASecret(t *testing.T) {
	t.Parallel()
	withoutSecret := usableSettings(t)
	withoutSecret[config.WorkerSecret] = ""
	for name, settings := range map[string]env{"no settings": {}, "no key": publisherSettings([]byte("nonsense")), "no secret": withoutSecret} {
		t.Run(name, func(t *testing.T) {
			if code, logs := run(t, settings, "publisher"); code != 1 {
				t.Errorf("exit code %d: %s", code, logs)
			}
		})
	}
}

func TestPublisherCheckTriesTheKeyAndLooksAtMain(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, nil)
	settings := usableSettings(t)
	settings[config.GitHubAPI], settings[config.GitHubRepository] = hub.URL(), githubtest.Name
	settings[config.GitHubInstallation] = "2"
	code, logs := run(t, settings, "publisher-check")
	if code != 0 {
		t.Fatalf("exit code %d: %s", code, logs)
	}
	logs.Wait(t, "the key works", servertest.Fields{"main_restricts_updates": true})

	for name, change := range map[string][2]string{
		"no settings":        {config.ServerURL, ""},
		"no key":             {config.GitHubKey, "nonsense"},
		"no installation":    {config.GitHubInstallation, "9"},
		"no such repository": {config.GitHubRepository, "owner/other"},
	} {
		wrong := maps.Clone(settings)
		wrong[change[0]] = change[1]
		if code, logs := run(t, wrong, "publisher-check"); code != 1 {
			t.Errorf("%s: exit code %d: %s", name, code, logs)
		}
	}
}

func TestPublisherReconcilesOnlyItsOwnProject(t *testing.T) {
	t.Parallel()
	for repository, want := range map[string]bool{"owner/name": false, "davecarr1024/denden": true} {
		t.Run(repository, func(t *testing.T) {
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			got := make(chan bool, 1)
			url := scheduler{offered: func(offers []*taskv1.Offer) {
				has := func(contract string) bool {
					return slices.ContainsFunc(offers, func(o *taskv1.Offer) bool { return o.Contract == contract })
				}
				reconciles := has("denden.review.v1.ProjectService.ReconcileDocuments")
				if has("denden.change.v1.ChangeService.RecordHelp") != reconciles {
					t.Error("help is recorded for another project than documents are")
				}
				select {
				case got <- reconciles:
				default:
				}
				stop()
			}}.start(t)
			settings := usableSettings(t)
			settings[config.GitHubAPI], settings[config.ServerURL], settings[config.GitHubRepository] = url, url, repository
			logs := &servertest.Logs{}
			if code := app.Run(ctx, []string{"publisher"}, environment(settings), logs, logs); code != 0 {
				t.Fatalf("exit code %d: %s", code, logs)
			}
			if offered := <-got; offered != want {
				t.Errorf("offered reconciliation = %t, want %t", offered, want)
			}
		})
	}
}
