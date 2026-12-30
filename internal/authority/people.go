package authority

import (
	"cmp"
	"context"
	"net/http"
	"strings"

	"github.com/davecarr1024/denden/internal/httpserver"
)

// login is the header in which Tailscale's proxy names who sent a request. It takes away
// what a device writes there itself. A program on the server's machine can write it, and
// there Denden's own command line names the person who runs it.
const login = "Tailscale-User-Login"

const (
	// Nameless is who is recorded if nothing named a person.
	Nameless = "someone whom nothing named"
	// maxText is the most bytes of a name, or of what an act is about, that are kept.
	maxText = 200
)

type personKey struct{}

// person is who came in by the entrance for people.
type person struct {
	name string
	// acts says that they may do what is for people.
	acts bool
}

// Entrance marks what comes in by the entrance for people. No worker reaches it, which is
// for whoever opens it to see to. If names are needed, whoever has none can only do what is
// for everyone. They are not needed where no proxy gives them, such as in development.
func Entrance(needsName bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			name := clean(r.Header.Get(login))
			who := person{name: cmp.Or(name, Nameless), acts: name != "" || !needsName}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), personKey{}, who)))
		})
	}
}

// clean leaves of a text what the database can hold.
func clean(text string) string {
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\x00", ""), "")
	if len(text) > maxText {
		text = strings.ToValidUTF8(text[:maxText], "")
	}
	return strings.TrimSpace(text)
}

// Person returns who sent a request, and whether they may do what is for people. The name
// is empty if the request did not come in by the entrance for people.
func Person(ctx context.Context) (name string, acts bool) {
	who, _ := ctx.Value(personKey{}).(person)
	return who.name, who.acts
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
			refusal := "Only a person may do this, on Den's own page. This address is for its workers."
			if who != "" {
				refusal = "Den does not know who you are. Open it at its address in the private network, from a device where you are signed in."
			}
			http.Error(w, refusal, http.StatusForbidden)
			return
		}
		taken := &httpserver.StatusRecorder{ResponseWriter: w, Status: http.StatusOK}
		next.ServeHTTP(taken, r)
		if taken.Status < http.StatusBadRequest {
			act := Act{Who: who, What: r.URL.Path}
			if field != "" {
				act.Subject = r.PostFormValue(field)
			}
			record(r.Context(), act)
		}
	})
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
