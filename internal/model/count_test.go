package model_test

import (
	"encoding/json"
	"testing"

	"github.com/davecarr1024/denden/internal/model"
)

func TestOnlyACountIsReadAsOne(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"", "null", `"3"`, "-1", "1.5", "{}"} {
		if got := model.Count(json.RawMessage(raw)); got != nil {
			t.Errorf("%q is read as %d, want not known", raw, *got)
		}
	}
	for raw, want := range map[string]int64{"0": 0, "12": 12} {
		if got := model.Count(json.RawMessage(raw)); got == nil || *got != want {
			t.Errorf("%q is read as %v, want %d", raw, got, want)
		}
	}
}
