package scheduler

import (
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

func TestRoutingHistoryDoesNotForecastAMissingOrUsedUpPlan(t *testing.T) {
	t.Parallel()
	routes := []string{"first", "second"}
	offers := map[string]alternative{"second": {best: &taskv1.Offer{}}}
	left := map[string]int32{"first": 1050}
	if got := why(routes, "first", left, offers, nil, nil, time.Time{}); got != "second had no recent reading" {
		t.Errorf("without a reading: %q", got)
	}
	left["second"] = 0
	if got := why(routes, "first", left, offers, nil, nil, time.Time{}); got != "second was used up" {
		t.Errorf("with a used-up plan: %q", got)
	}
}
