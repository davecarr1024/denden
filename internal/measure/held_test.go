package measure_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/internal/measure"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/scheduler"
)

// read returns what /metrics tells, and what is logged meanwhile, if what holds planning
// back is read as given.
func read(t *testing.T, held plans.Held, failure error) (told, logged string) {
	t.Helper()
	var log bytes.Buffer
	measures := measure.New("abc", func(http.Header) string { return "" }, measure.Sources{
		Counts:   func(context.Context) ([]scheduler.Count, error) { return nil, nil },
		Seen:     func(context.Context) ([]scheduler.Seen, error) { return nil, nil },
		Readings: func(context.Context) ([]*planv1.Reading, error) { return nil, nil },
		Size:     func(context.Context) (int64, error) { return 1, nil },
		Held:     func(context.Context) (plans.Held, error) { return held, failure },
	}, slog.New(slog.NewTextHandler(&log, nil)))
	answer := httptest.NewRecorder()
	measures.Handler().ServeHTTP(answer, httptest.NewRequest(http.MethodGet, measure.Path, nil))
	return answer.Body.String(), log.String()
}

func TestMetricsTellTheLimitThatHolds(t *testing.T) {
	t.Parallel()
	for _, held := range append([]plans.Held{""}, plans.EveryHeld...) {
		told, _ := read(t, held, nil)
		for _, by := range plans.EveryHeld {
			value := 0
			if by == held {
				value = 1
			}
			if line := fmt.Sprintf("den_planning_held{by=%q} %d\n", by, value); !strings.Contains(told, line) {
				t.Errorf("held by %q: %q is not in:\n%s", held, line, told)
			}
		}
	}
}

func TestMetricsTellNoLimitThatCannotBeRead(t *testing.T) {
	t.Parallel()
	told, logged := read(t, "", errors.Join(connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))))
	if !strings.Contains(told, `den_read_success{source="planning"} 0`) || strings.Contains(told, "den_planning_held{") {
		t.Errorf("told:\n%s", told)
	}
	if !strings.Contains(logged, "code=unavailable") || strings.Contains(logged, "secret") {
		t.Errorf("logged: %s", logged)
	}
}
