package config_test

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/config"
)

func TestLoadPublisher(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(file, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	good := map[string]string{
		config.ServerURL: "http://server:8080", config.WorkerName: "p", config.GitHubRepository: "owner/name",
		config.GitHubAppID: "1", config.GitHubInstallation: "2", config.GitHubKeyFile: file,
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
		"no key file":   {config.GitHubKeyFile, ""},
		"a lost key":    {config.GitHubKeyFile, file + "x"},
	} {
		wrong := maps.Clone(good)
		wrong[change[0]] = change[1]
		if _, err := config.LoadPublisher(env(wrong)); err == nil || !strings.Contains(err.Error(), change[0]) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
