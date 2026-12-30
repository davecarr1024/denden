package push

import (
	"strings"
	"testing"
)

func TestATitleIsPlainTextOnOneShortLine(t *testing.T) {
	t.Parallel()
	word := strings.Repeat("é", 70)
	exact := strings.Repeat("a", 55) + " four"
	for _, c := range []struct{ title, want string }{
		{"May a second model approve pages?", "May a second model approve pages?"},
		{"  Two\nlines,\tand\u2028more\r\n", "Two lines, and more"},
		{"Turn\u202e it\u200f\u2066 a\x00round\x1b?", "Turn it around?"},
		{"Yes and/or no, e.g. by 3.5 points?", "Yes and/or no, e.g. by 3.5 points?"},
		{exact, exact},
		{exact + " more", exact + "…"},
		{exact + "teen", strings.Repeat("a", 55) + "…"},
		{word, strings.Repeat("é", 60) + "…"},
		{"", ""},
		{" \n\u202e ", ""},
		{"See https://den.example", ""},
		{"See www.example.org", ""},
		{"Move to example.com?", ""},
		{"Move to exam\u202eple.com?", ""},
		{"Reach 10.0.0.7 again?", ""},
		{"Open localhost:8080?", ""},
		{"Send mailto:someone", ""},
		{"Remove /push/decision?", ""},
		{"Remove (/trouble)?", ""},
		{"Keep static/alerts/worker?", ""},
		{"Keep decision?id=ask", ""},
		{"Write to someone@example?", ""},
		{"A long title whose address comes only after the cut, at https://den.example", ""},
	} {
		want := c.want
		if want != "" {
			want = "Decide: " + want
		}
		if got := titleLine("Decide", c.title); got != want {
			t.Errorf("%q gave %q, want %q", c.title, got, want)
		}
	}
}
