package push

import (
	"regexp"
	"strings"
	"unicode"
)

// maxTitle is how many characters of a title an alert holds at most.
const maxTitle = 60

// addresses finds what an alert must not hold: a link, a path of a web address,
// or an e-mail address. It errs towards finding one, so that a file name such as
// design.md, which looks like the name of a host, counts too.
//
// Its lines are: links without a host, the name of a host, the number of one,
// paths and queries, and e-mail.
var addresses = regexp.MustCompile(`(?i)` +
	`\b(mailto|tel|sms|data|file|javascript|magnet):\S|\blocalhost[:/]` +
	`|[\p{L}\p{M}\p{N}_-]\.\p{L}[\p{L}\p{M}]+` +
	`|\b\d{1,3}(\.\d{1,3}){3}\b` +
	`|(^|[^\p{L}\p{M}\p{N}])/[\p{L}\p{N}_~.%-]|/[^\s/]*/|\?[\p{L}\p{N}_%-]+=` +
	`|\S@\S`)

// titleLine returns what an alert says of a question: what to do, and its title,
// on one line. It returns nothing if there is no title or it may not be sent.
func titleLine(verb, title string) string {
	title = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r): // Some are control characters too.
			return ' '
		case unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r):
			return -1
		}
		return r
	}, title)
	title = strings.Join(strings.Fields(title), " ")
	if title == "" || addresses.MatchString(title) {
		return ""
	}
	if runes := []rune(title); len(runes) > maxTitle {
		// One character more than is kept shows whether a word ends there.
		cut := string(runes[:maxTitle+1])
		if end := strings.LastIndexByte(cut, ' '); end > 0 {
			cut = cut[:end]
		} else {
			cut = string(runes[:maxTitle])
		}
		title = cut + "…"
	}
	return verb + ": " + title
}
