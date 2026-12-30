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
	send := func(method, body string) *httptest.ResponseRecorder {
		got := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/wish", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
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
}
