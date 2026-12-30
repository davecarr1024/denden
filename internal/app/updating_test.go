package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWhatIsSentDuringAnUpdateComesBack(t *testing.T) {
	taken := 0
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { taken++ })
	var held bool
	var failure error
	handler := unlessUpdating(func(context.Context) (bool, time.Time, error) { return held, time.Time{}, failure },
		next)
	from := "same-origin"
	send := func(method, body string) *httptest.ResponseRecorder {
		got := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/wish", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Sec-Fetch-Site", from)
		handler.ServeHTTP(got, r)
		return got
	}
	send(http.MethodPost, "wish=x")
	held = true
	send(http.MethodGet, "")
	failure = errors.New("broken")
	send(http.MethodPost, "wish=x")
	failure = nil
	if taken != 3 {
		t.Fatal(taken)
	}
	got := send(http.MethodPost, "key=wish-a&wish=%3Cmine%3E")
	if body := got.Body.String(); got.Code != http.StatusServiceUnavailable || taken != 3 ||
		!strings.Contains(body, `<textarea name="wish" rows="6">&lt;mine&gt;</textarea>`) ||
		!strings.Contains(body, `name="key" value="wish-a"`) || !strings.Contains(body, `action="/wish"`) {
		t.Fatal(got.Code, body)
	}
	if got := send(http.MethodPost, "wish="+strings.Repeat("a", 70<<10)); got.Code != http.StatusServiceUnavailable || taken != 3 {
		t.Fatal(got.Code)
	}
	for body, button := range map[string]string{
		"choice=no":         "Send again: no<",
		"say=defer":         "Send again: Not now<",
		"say=text&text=why": "Send again<",
	} {
		if page := send(http.MethodPost, body).Body.String(); !strings.Contains(page, button) {
			t.Error(body, page)
		}
	}
	// What another site's page sent is not made into a form of Den's own.
	from, taken = "cross-site", 0
	if got := send(http.MethodPost, "wish=theirs"); taken != 1 || strings.Contains(got.Body.String(), "theirs") {
		t.Fatal(taken, got.Body.String())
	}
}
