package pages_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestTheWorldIsTheFirstPage(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/", "/world", "/?id=open", "/world?id=open"} {
		answer, _ := open(&flaky{}, path)
		body := answer.Body.String()
		for _, want := range []string{
			"· World · Den</title>",
			`<a class="name" href="/" aria-label="Denden world · Den">`,
			`<a href="/overview">Overview</a>`,
			`<a href="/world" aria-current="page">World</a>`,
		} {
			if answer.Code != http.StatusOK || !strings.Contains(body, want) {
				t.Errorf("%s = %d, want 200 and %s:\n%s", path, answer.Code, want, body)
			}
		}
	}
	answer, _ := open(&flaky{}, "/overview")
	for _, want := range []string{`<a href="/overview" aria-current="page">Overview</a>`, `href="/overview#unfinished"`} {
		if body := answer.Body.String(); !strings.Contains(body, want) {
			t.Errorf("the overview does not show %s:\n%s", want, body)
		}
	}
}
