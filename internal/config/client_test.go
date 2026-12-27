package config_test

import (
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/config"
)

func TestAPersonIsNamedByTheSettingOrTheLogin(t *testing.T) {
	t.Parallel()
	for want, values := range map[string]map[string]string{
		"dave": {config.Person: "dave", "USER": "root"},
		"root": {"USER": "root"},
	} {
		values[config.ServerURL] = "http://server"
		got, err := config.LoadClient(func(key string) string { return values[key] })
		if err != nil || got != (config.Client{ServerURL: "http://server", Person: want, Command: "DENDEN_SERVER_URL=http://server denden"}) {
			t.Errorf("client is %+v, %v; want the person %s", got, err, want)
		}
	}
}

func TestClaudeSettings(t *testing.T) {
	t.Parallel()
	load := func(model, budget string) (config.Worker, error) {
		values := map[string]string{config.ServerURL: "http://server", config.ClaudeModel: model, config.ClaudeBudget: budget}
		return config.LoadWorker(func(key string) string { return values[key] })
	}
	if got, err := load("", ""); err != nil || got.ClaudeModel != "sonnet" || got.ClaudeBudget != 500_000 {
		t.Errorf("by default, the worker is %+v, %v; want sonnet and half a dollar", got, err)
	}
	if got, err := load("haiku", "0.07"); err != nil || got.ClaudeModel != "haiku" || got.ClaudeBudget != 70_000 {
		t.Errorf("the worker is %+v, %v; want haiku and seven cents", got, err)
	}
	for _, budget := range []string{"lots", "0", "0.0000001", "-1", "101", "NaN"} {
		if _, err := load("", budget); err == nil || !strings.Contains(err.Error(), "DENDEN_CLAUDE_BUDGET must be a number") {
			t.Errorf("budget %q gave the error %v, want it refused", budget, err)
		}
	}
}

func TestCommandsGoHomeUnlessToldOtherwise(t *testing.T) {
	t.Parallel()
	got, err := config.LoadClient(func(string) string { return "" })
	if err != nil || got.ServerURL != "http://localhost:7373" || got.Command != "DENDEN_SERVER_URL=http://localhost:7373 denden" {
		t.Errorf("client is %+v, %v; want it to use Home", got, err)
	}
	if _, err := config.LoadWorker(func(string) string { return "" }); err == nil {
		t.Error("a worker without a server used some other one")
	}
	values := map[string]string{config.ServerURL: "http://ann:hunter2@server:8080/?token=hunter2", config.Command: "scripts/denden"}
	got, err = config.LoadClient(func(key string) string { return values[key] })
	if err != nil || got.Address() != "http://server:8080" || got.Command != "scripts/denden" {
		t.Errorf("client is %+v at %s, %v; want the server without its secrets, and the command", got, got.Address(), err)
	}
	delete(values, config.Command)
	if got, err = config.LoadClient(func(key string) string { return values[key] }); err != nil || got.Command != "DENDEN_SERVER_URL='the same as before' denden" {
		t.Errorf("the command is %q, %v; want it to say that the server is another one, without its secrets", got.Command, err)
	}
	values[config.ServerURL] = "the same as before"
	if _, err = config.LoadClient(func(key string) string { return values[key] }); err == nil {
		t.Error("a command that somebody still has to fill in would run")
	}
}
