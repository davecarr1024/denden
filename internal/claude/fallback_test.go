package claude_test

import (
	"errors"
	"testing"

	"github.com/davecarr1024/denden/internal/work"
)

func TestOnlyAConfirmedPlanRefusalAllowsAnotherWriter(t *testing.T) {
	t.Parallel()
	const rejected = `{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","rateLimitType":"five_hour"}}`
	const limited = `{"type":"result","is_error":true,"api_error_status":429}`
	for name, c := range map[string]struct {
		events, result string
		fallback       bool
	}{
		"rejected":       {rejected, limited, true},
		"weekly":         {`{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","rateLimitType":"seven_day"}}`, limited, true},
		"missing window": {`{"type":"rate_limit_event","rate_limit_info":{"status":"rejected"}}`, limited, false},
		"missing status": {rejected, `{"type":"result","is_error":true,"result":"usage limit"}`, false},
		"unknown window": {`{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","rateLimitType":"other"}}`, limited, false},
		"transient":      {"", limited, false},
		"later allowed":  {rejected + "\n" + planLine, limited, false},
		"login":          {rejected, `{"type":"result","is_error":true,"api_error_status":401}`, false},
		"free text":      {"", `{"type":"result","is_error":true,"result":"weekly limit"}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			cli, _ := program(t, "cat >/dev/null; echo '"+c.events+"'; echo '"+c.result+"'; exit 1")
			_, err := cli.Edit(t.Context(), "?", "{}", in(t.TempDir()))
			var delay *work.Postponement
			if !errors.As(err, &delay) || delay.QuotaLimited != c.fallback || !delay.Unavailable {
				t.Fatalf("got %#v, want verified quota refusal %v, and no other plan held", err, c.fallback)
			}
		})
	}
}
