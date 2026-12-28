package claude_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/model"
)

// The line about the plan is as version 2.1.358 printed it against a made-up
// server. No answer of the real one was recorded.
const planLine = `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","resetsAt":1798460598,"rateLimitType":"five_hour","unifiedWindows":{"five_hour":{"utilization":0.12,"resetsAt":1798460598},"seven_day":{"utilization":1.3},"seven_day_opus":{"utilization":0.5},"unsaid":{}}}}`

func TestWhatTheProgramSaysAboutThePlanIsReported(t *testing.T) {
	t.Parallel()
	answered := `echo '{"type":"result","structured_output":{},"total_cost_usd":0}'`
	want := []model.Window{
		{Name: "5-hour", UsedPercent: 12, Resets: time.Unix(1798460598, 0)},
		{Name: "weekly", UsedPercent: 100},
		{Name: "seven_day_opus", UsedPercent: 50},
	}
	for name, test := range map[string]struct {
		script string
		want   []model.Window
		fails  bool
	}{
		"among other events":               {`echo '{"type":"system"}'; echo '` + planLine + `'; echo 'not an event'; ` + answered, want, false},
		"last of its kind":                 {`echo '` + planLine + `'; echo '{"type":"rate_limit_event","rate_limit_info":{}}'; ` + answered, want, false},
		"not said":                         {answered, nil, false},
		"a refused answer":                 {`echo '` + planLine + `'; echo '{"type":"result","is_error":true,"api_error_status":429}'; exit 1`, want, true},
		"an answer without an end of line": {`printf '%s\n%s' '` + planLine + `' '{"type":"result","structured_output":{}}'`, want, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cli, _ := program(t, "cat >/dev/null; "+test.script)
			var got []model.Window
			cli.Report = func(_ context.Context, windows []model.Window) { got = windows }

			_, err := cli.Ask(t.Context(), "?", "{}")

			if (err != nil) != test.fails || !slices.Equal(got, test.want) {
				t.Errorf("reported %v, %v; want %v", got, err, test.want)
			}
		})
	}
}

// An edit prints far more than is kept.
func TestALongRunOfEventsStillEndsInTheAnswer(t *testing.T) {
	t.Parallel()
	cli, _ := program(t, `cat >/dev/null
head -c 6000000 /dev/zero | tr '\0' x; echo
i=0; while [ $i -lt 100 ]; do head -c 60000 /dev/zero | tr '\0' y; echo; i=$((i+1)); done
echo '{"type":"result","structured_output":{},"total_cost_usd":0.5}'`)

	answer, err := cli.Ask(t.Context(), "?", "{}")

	if err != nil || answer.Usage.Microdollars != 500_000 {
		t.Errorf("answer %v, %v", answer, err)
	}
}
