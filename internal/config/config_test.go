package config_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/config"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

// secretFile writes a file as a mounted secret would appear.
func secretFile(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "database-url")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		env  map[string]string
		want config.Config
	}{
		{
			"database from the environment, default address",
			map[string]string{config.DatabaseURL: "postgres://env"},
			config.Config{DatabaseURL: "postgres://env", ListenAddr: ":8080"},
		},
		{
			"database from a file, without its final newline",
			map[string]string{config.DatabaseURLFile: secretFile(t, "postgres://file\n")},
			config.Config{DatabaseURL: "postgres://file", ListenAddr: ":8080"},
		},
		{
			"chosen address",
			map[string]string{config.DatabaseURL: "postgres://env", config.ListenAddr: "127.0.0.1:9"},
			config.Config{DatabaseURL: "postgres://env", ListenAddr: "127.0.0.1:9"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, err := config.Load(env(test.env))
			if err != nil || got != test.want {
				t.Errorf("Load = %+v, %v; want %+v", got, err, test.want)
			}
		})
	}
}

func TestLoadRejects(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"no database", nil, "set DENDEN_DATABASE_URL or DENDEN_DATABASE_URL_FILE"},
		{
			"two databases",
			map[string]string{config.DatabaseURL: "postgres://env", config.DatabaseURLFile: "/file"},
			"set only one of",
		},
		{
			"blank file",
			map[string]string{config.DatabaseURLFile: secretFile(t, " \n")},
			"DENDEN_DATABASE_URL_FILE names an empty file",
		},
		{"another format", map[string]string{config.DatabaseURL: "host=db"}, "must start with postgres://"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := config.Load(env(test.env))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestLoadReportsAMissingFile(t *testing.T) {
	t.Parallel()
	_, err := config.Load(env(map[string]string{
		config.DatabaseURLFile: filepath.Join(t.TempDir(), "absent"),
	}))
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), config.DatabaseURLFile) {
		t.Errorf("error = %v, want a missing file named by its setting", err)
	}
}
