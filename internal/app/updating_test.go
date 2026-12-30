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
	from, kind := "same-origin", "application/x-www-form-urlencoded"
	send := func(method, body string) *httptest.ResponseRecorder {
		got := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/wish", strings.NewReader(body))
		r.Header.Set("Content-Type", kind)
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
	if page := send(http.MethodPost, "text=note").Body.String(); !strings.Contains(page, "can become public on GitHub") {
		t.Error(page)
	}
	// What is not a form of a page is left to the handler, which can read it.
	kind, taken = "application/json", 0
	if send(http.MethodPost, "{}"); taken != 1 {
		t.Fatal(taken)
	}
	kind = "application/x-www-form-urlencoded"
	// An update that begins while the handler is at work gives back what it failed on.
	for _, failed := range []bool{true, false} {
		held = false
		fails := unlessUpdating(func(context.Context) (bool, time.Time, error) { return held, time.Time{}, nil },
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				held = true
				if failed {
					http.Error(w, "no", http.StatusServiceUnavailable)
				} else {
					http.Redirect(w, httptest.NewRequest(http.MethodGet, "/", nil), "/for-you", http.StatusSeeOther)
				}
			}))
		r := httptest.NewRequest(http.MethodPost, "/wish", strings.NewReader("wish=late"))
		r.Header.Set("Content-Type", kind)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		got := httptest.NewRecorder()
		fails.ServeHTTP(got, r)
		if failed != strings.Contains(got.Body.String(), ">late</textarea>") || !failed && got.Code != http.StatusSeeOther {
			t.Error(failed, got.Code, got.Body.String())
		}
	}
	held = true
	// What another site's page sent is not made into a form of Den's own.
	from, taken = "cross-site", 0
	if got := send(http.MethodPost, "wish=theirs"); taken != 1 || strings.Contains(got.Body.String(), "theirs") {
		t.Fatal(taken, got.Body.String())
	}
}
