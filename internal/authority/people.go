package authority

import (
	"cmp"
	"context"
	"net/http"
	"strings"
)

// login is the header in which Tailscale's proxy names who sent a request. It takes away
// what a device writes there itself. A program on the server's machine can write it, and
// there Denden's own command line names the person who runs it.
const login = "Tailscale-User-Login"

const (
	// Nameless is who is recorded where nothing names people, as in a copy for development.
	Nameless = "someone on the machine"
	// maxText is the most bytes of a name, or of what an act is about, that are kept.
	maxText = 200
)

type personKey struct{}

// Entrance marks what comes in by the entrance for people. No worker reaches it, which is
// for whoever opens it to see to. If people are named, a request without a name is nobody's.
func Entrance(next http.Handler, named bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := clean(r.Header.Get(login))
		if name == "" && !named {
			name = Nameless
		}
		if name != "" {
			r = r.WithContext(context.WithValue(r.Context(), personKey{}, name))
		}
		next.ServeHTTP(w, r)
	})
}

// clean leaves of a text what the database can hold.
func clean(text string) string {
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\x00", ""), "")
	if len(text) > maxText {
		text = strings.ToValidUTF8(text[:maxText], "")
	}
	return strings.TrimSpace(text)
}

// Person returns who sent a request, if it was a person whom Den can name.
func Person(ctx context.Context) (string, bool) {
	name, ok := ctx.Value(personKey{}).(string)
	return name, ok
}

// People lets only a person send a form, and records it once it was taken. Reading a page
// is for everyone. The field of the form names what it is about, if it has one.
func People(next http.Handler, field string, record Recorder) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		who, ok := Person(r.Context())
		if !ok {
			http.Error(w, "Den cannot tell who you are. Open its page from a device that is signed in to Tailscale as a person.", http.StatusForbidden)
			return
		}
		taken := &status{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(taken, r)
		if taken.code < http.StatusBadRequest {
			act := Act{Who: who, What: r.URL.Path}
			if field != "" {
				act.Subject = r.PostFormValue(field)
			}
			record(r.Context(), act)
		}
	})
}

// status remembers what was answered.
type status struct {
	http.ResponseWriter
	code int
}

func (s *status) WriteHeader(code int) {
	s.code = code
	s.ResponseWriter.WriteHeader(code)
}

// As has a client of the command line say who runs it.
func As(person string, next http.RoundTripper) http.RoundTripper {
	return roundTripper(func(r *http.Request) (*http.Response, error) {
		r = r.Clone(r.Context())
		r.Header.Set(login, cmp.Or(person, "someone")+", on Den's machine")
		return next.RoundTrip(r)
	})
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
