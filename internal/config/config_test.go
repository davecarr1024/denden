package config_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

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
			"database from the environment, defaults for the rest",
			map[string]string{config.DatabaseURL: "postgres://env"},
			config.Config{DatabaseURL: "postgres://env", ListenAddr: "127.0.0.1:8080", Command: "denden", ServerNames: []string{}, HumanContracts: []string{}, Lease: 30 * time.Second},
		},
		{
			"database from a file, without its final newline",
			map[string]string{config.DatabaseURLFile: secretFile(t, "postgres://file\n")},
			config.Config{DatabaseURL: "postgres://file", ListenAddr: "127.0.0.1:8080", Command: "denden", ServerNames: []string{}, HumanContracts: []string{}, Lease: 30 * time.Second},
		},
		{
			"chosen address",
			map[string]string{config.DatabaseURL: "postgres://env", config.ListenAddr: "127.0.0.1:9"},
			config.Config{DatabaseURL: "postgres://env", ListenAddr: "127.0.0.1:9", Command: "denden", ServerNames: []string{}, HumanContracts: []string{}, Lease: 30 * time.Second},
		},
		{
			"names, contracts for a person, and the shortest lease",
			map[string]string{config.DatabaseURL: "postgres://env", config.HumanContracts: "a.B, c.D,", config.ServerNames: "server,home", config.PublicName: "den.example", config.PeopleAddr: "entrance:1", config.Instance: "Den", config.Lease: "100ms"},
			config.Config{DatabaseURL: "postgres://env", ListenAddr: "127.0.0.1:8080", Command: "denden", ServerNames: []string{"server", "home"}, PublicName: "den.example", PeopleAddr: "entrance:1", HumanContracts: []string{"a.B", "c.D"}, Instance: "Den", Lease: 100 * time.Millisecond},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, err := config.Load(env(test.env))
			if err != nil || !reflect.DeepEqual(got, test.want) {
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
			"a public name without an entrance for people",
			map[string]string{config.DatabaseURL: "postgres://env", config.PublicName: "den.example"},
			"set DENDEN_PEOPLE_ADDR",
		},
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
		{
			"lease that is not a duration", map[string]string{config.DatabaseURL: "postgres://env", config.Lease: "30"},
			`DENDEN_LEASE must be a duration of at least 100ms, not "30"`,
		},
		{
			"lease that is too short", map[string]string{config.DatabaseURL: "postgres://env", config.Lease: "99ms"},
			`DENDEN_LEASE must be a duration of at least 100ms, not "99ms"`,
		},
		{
			"monthly budget that is not a number", map[string]string{config.DatabaseURL: "postgres://env", config.MonthlyBudget: "$60"},
			`DENDEN_MONTHLY_BUDGET must be a number of dollars from 0 to 1000000, not "$60"`,
		},
		{
			"monthly budget below nothing", map[string]string{config.DatabaseURL: "postgres://env", config.MonthlyBudget: "-1"},
			`DENDEN_MONTHLY_BUDGET must be a number of dollars`,
		},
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

func TestLoadWorker(t *testing.T) {
	t.Parallel()
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		env  map[string]string
		want config.Worker
	}{
		{
			"named after its host",
			map[string]string{config.ServerURL: "http://server:8080"},
			config.Worker{ServerURL: "http://server:8080", Name: host, Compare: "rules", Write: "none", ClaudeModel: "sonnet", JudgeModel: "opus", ClaudeBudget: 500_000, CodexPlanCeiling: 80, Review: "none", CodexModel: "gpt-6.2-astra", CodexCharge: 500_000},
		},
		{
			"chosen name",
			map[string]string{config.ServerURL: "https://server", config.WorkerName: "ann", config.ClaudeQuota: "claude-plan"},
			config.Worker{ServerURL: "https://server", Name: "ann", Compare: "rules", Write: "none", ClaudeModel: "sonnet", JudgeModel: "opus", ClaudeBudget: 500_000, ClaudeQuota: "claude-plan", CodexPlanCeiling: 80, Review: "none", CodexModel: "gpt-6.2-astra", CodexCharge: 500_000},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, err := config.LoadWorker(env(test.env))
			if err != nil || got != test.want {
				t.Errorf("LoadWorker = %+v, %v; want %+v", got, err, test.want)
			}
		})
	}
}

func TestLoadWorkerNeedsAServerAddress(t *testing.T) {
	t.Parallel()
	for _, url := range []string{"", "server:8080", "ftp://server", "http://", "http://ann:hunter2@server:port"} {
		_, err := config.LoadWorker(env(map[string]string{config.ServerURL: url}))
		if err == nil || !strings.Contains(err.Error(), "set DENDEN_SERVER_URL to an address") {
			t.Errorf("error for %q = %v, want how to set the address", url, err)
		}
		if err != nil && strings.Contains(err.Error(), "hunter2") {
			t.Errorf("error %q shows the password", err)
		}
	}
}

func TestAddressHidesSecrets(t *testing.T) {
	t.Parallel()
	worker, err := config.LoadWorker(env(map[string]string{config.ServerURL: "https://ann:hunter2@server:8080/?token=hunter2"}))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := worker.Address(), "https://server:8080"; got != want {
		t.Errorf("address is %q, want %q", got, want)
	}
}

func TestTheMonthlyBudgetIsInDollars(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]int64{"": 0, "0": 0, "60": 60_000_000, "0.25": 250_000} {
		got, err := config.Load(env(map[string]string{config.DatabaseURL: "postgres://env", config.MonthlyBudget: text}))
		if err != nil || got.MonthlyBudget != want {
			t.Errorf("%q allows %d, %v; want %d", text, got.MonthlyBudget, err, want)
		}
	}
}

func TestTheCodexPlanCeilingStaysUnderItsMost(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]int{"": 80, "1": 1, "90": 90, "91": 0, "0": 0, "-5": 0, "80%": 0, "lots": 0} {
		worker, err := config.LoadWorker(env(map[string]string{
			config.ServerURL: "http://server", config.CodexPlanCeiling: value,
		}))
		if worker.CodexPlanCeiling != want || (err == nil) != (want != 0) {
			t.Errorf("a ceiling of %q is %d, %v; want %d", value, worker.CodexPlanCeiling, err, want)
		}
	}
}

func TestWhatAWorkerReviewsWith(t *testing.T) {
	t.Parallel()
	load := func(charge string) (config.Worker, error) {
		return config.LoadWorker(env(map[string]string{
			config.ServerURL: "http://server", config.Review: "codex", config.CodexModel: "made-up", config.CodexCharge: charge,
		}))
	}
	if got, err := load("0.07"); err != nil || got.Review != "codex" || got.CodexModel != "made-up" || got.CodexCharge != 70_000 {
		t.Errorf("the worker is %+v, %v", got, err)
	}
	if _, err := load("free"); err == nil {
		t.Error("a charge that is no number was taken")
	}
}

func TestLoadWorkerSecret(t *testing.T) {
	t.Parallel()
	const long = "0123456789abcdef"
	for _, test := range []struct{ name, secret, instance, refused string }{
		{"long enough", long, "Den", ""},
		{"the one for development", config.DevelopmentSecret, "", ""},
		{"none", "", "", "set DENDEN_WORKER_SECRET"},
		{"too short", long[1:], "", "at least 16"},
		{"two lines", long + "\n" + long, "", "one line"},
		{"the one for development in Den", config.DevelopmentSecret, "Den", "with the scripts/den.sh of this version"},
	} {
		got, err := config.LoadWorkerSecret(env(map[string]string{config.WorkerSecret: test.secret, config.Instance: test.instance}))
		if test.refused == "" {
			if got != test.secret || err != nil {
				t.Errorf("%s = %q, %v; want it as it is", test.name, got, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), test.refused) {
			t.Errorf("%s = %v, want %q", test.name, err, test.refused)
		} else if test.secret != "" && strings.Contains(err.Error(), test.secret) {
			t.Errorf("%s: the error shows the secret: %v", test.name, err)
		}
	}
}
