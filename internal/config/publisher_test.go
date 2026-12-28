package config_test

import (
	"maps"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/config"
)

func TestLoadPublisher(t *testing.T) {
	t.Parallel()
	good := map[string]string{
		config.ServerURL: "http://server:8080", config.WorkerName: "p", config.GitHubRepository: "owner/name",
		config.GitHubAppID: "1", config.GitHubInstallation: "2", config.GitHubKey: "key",
	}
	got, err := config.LoadPublisher(env(good))
	if err != nil || got.AppID != 1 || got.Installation != 2 || string(got.Key) != "key" || got.Repository != "owner/name" {
		t.Fatalf("got %+v, %v", got, err)
	}
	for name, change := range map[string][2]string{
		"no server":     {config.ServerURL, ""},
		"no owner":      {config.GitHubRepository, "name"},
		"no app":        {config.GitHubAppID, ""},
		"no such place": {config.GitHubInstallation, "-1"},
		"no key":        {config.GitHubKey, ""},
	} {
		wrong := maps.Clone(good)
		wrong[change[0]] = change[1]
		if _, err := config.LoadPublisher(env(wrong)); err == nil || !strings.Contains(err.Error(), change[0]) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
