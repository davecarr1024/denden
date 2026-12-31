//go:build integration

package trouble_test

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	"github.com/davecarr1024/denden/internal/propose"
)

func TestACauseThatWasDismissedComesBackWhenItHappensAgain(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	d.fail("ask-1", "Review this.", "too large")
	d.look()
	tap(t, d.s, "same-origin", "cause|ask-1|too large")
	id, _ := d.card()
	d.answer(id, &decisionv1.Response{Choice: "no"})
	d.look()
	if got := report(t, d.s).Cases; len(got) != 0 {
		t.Fatal(got)
	}
	d.fail("ask-2", "Review that.", "too large")
	d.look()
	got := report(t, d.s).Cases
	if len(got) != 1 || got[0].Key != "cause|ask-2|too large" || !strings.HasPrefix(got[0].Title, "too large (2 times ") {
		t.Fatal(got)
	}
}

func TestWhatIsOverIsListedApartAndNeverToldOrAsked(t *testing.T) {
	t.Parallel()
	d := newDen(t)
	wish := propose.NewWishKey()
	d.fail(wish, "A wish.", "broke")
	d.look()
	card, _ := d.card()
	if err := propose.Ask(t.Context(), d.tasks, propose.NewWishKey(), strings.Repeat("a", 40), "Once more.\nAgain: "+wish); err != nil {
		t.Fatal(err)
	}
	d.look()
	got := report(t, d.s)
	if len(got.Cases) != 0 || len(got.Over) != 1 || got.Over[0].Key != "over|ended|"+wish || got.Over[0].Card != "" || !got.Over[0].Quiet {
		t.Fatal(card, got)
	}
	d.exec("UPDATE troubles SET found_at = found_at - interval '6 minutes'")
	d.s.Settle = -time.Hour
	if told := d.told(); len(told) != 0 {
		t.Fatal(told)
	}
	over := report(t, d.s).Over[0]
	form := url.Values{"key": {over.Key}, "found": {strconv.FormatInt(over.FoundAt.UnixNano(), 10)}}
	if code := send(t, d.s, "same-origin", form); code != http.StatusNotFound {
		t.Fatal(code)
	}
}
