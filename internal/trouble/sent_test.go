package trouble_test

import (
	"slices"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/knowledge"
	"github.com/davecarr1024/denden/internal/trouble"
)

func TestACopyThatDoesNotArriveOrIsOldIsACase(t *testing.T) {
	fresh, old := now.Add(-49*time.Hour), now.Add(-51*time.Hour)
	for name, test := range map[string]struct {
		last          *knowledge.Sent
		listed, phone []string
	}{
		"no place to send it":  {},
		"arrived":              {last: &knowledge.Sent{At: fresh}},
		"failed once":          {last: &knowledge.Sent{At: fresh, Problem: knowledge.NotSent}, listed: []string{"copy|failed"}},
		"cannot be restored":   {last: &knowledge.Sent{At: fresh, Problem: knowledge.NotRestored}, listed: []string{"copy|unrestored"}},
		"failed for days":      {last: &knowledge.Sent{At: old, Problem: knowledge.NotSent}, listed: []string{"copy|failed"}, phone: []string{"copy|old"}},
		"never tried again":    {last: &knowledge.Sent{At: old}, phone: []string{"copy|old"}},
		"never arrived":        {last: &knowledge.Sent{Problem: knowledge.NotSent}, listed: []string{"copy|failed"}, phone: []string{"copy|old"}},
		"a public repository":  {last: &knowledge.Sent{At: fresh, Problem: knowledge.PlacePublic}, phone: []string{"copy|public"}},
		"a changed repository": {last: &knowledge.Sent{At: fresh, Problem: knowledge.PlaceChanged}, phone: []string{"copy|changed"}},
		"a secret":             {last: &knowledge.Sent{At: fresh, Problem: knowledge.SecretFound}, phone: []string{"copy|secret"}},
		"lost versions":        {last: &knowledge.Sent{At: fresh, Problem: knowledge.VersionsLost}, phone: []string{"copy|lost"}},
	} {
		var listed, phone []string
		for _, c := range trouble.Unsent(test.last, now) {
			if c.Title == "" || c.Task != "" || c.Waits {
				t.Errorf("%s: %+v", name, c)
			}
			if c.Phone {
				phone = append(phone, c.Key)
			} else {
				listed = append(listed, c.Key)
			}
		}
		if !slices.Equal(listed, test.listed) || !slices.Equal(phone, test.phone) {
			t.Errorf("%s: listed %q and told %q, want %q and %q", name, listed, phone, test.listed, test.phone)
		}
	}
}
