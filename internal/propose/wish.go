package propose

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	// WishPath is where the form of a wish is sent.
	WishPath = "/wish"
	// maxWish is the most bytes of a wish.
	maxWish = 4000
	// wishCap is the most that the proposal of a wish may count: 2 dollars.
	wishCap = 2_000_000
	// BoxWarning is what to say beside a button that starts a request.
	BoxWarning = "A button that starts a request lets its proposal count up to 2 dollars, " +
		"and what it says can become public on GitHub."
)

// wishKey is the form of the keys that NewWishKey makes.
var wishKey = regexp.MustCompile(`^wish-[a-z2-7]{26}$`)

// NewWishKey returns a random name for the request that one form of a wish starts, so
// that a form that is sent twice starts one.
func NewWishKey() string { return "wish-" + strings.ToLower(rand.Text()[:26]) }

// FromBox reports whether a key has the form of one of the box of a request.
func FromBox(key string) bool { return wishKey.MatchString(key) }

// BoxTemplate defines "request-box", the form of a wish, for a template that is
// given a show.Header with its key and the page that goes along, and that has the
// function "text". The pages and the page that stops Denden both show it.
//
// The box takes 1333 characters as a browser counts them. Each is at most 3 bytes,
// and one of two halves at most 2 for each half, so that what fits is within maxWish.
const BoxTemplate = `{{define "request-box"}}
<form id="request" method="post" action="/wish" popover aria-label="Request">
<input type="hidden" name="key" value="{{.RequestKey}}">
<div class="write"><textarea name="wish" rows="1" maxlength="1333" required aria-label="Your request" placeholder="Your request"></textarea><button>Send request</button></div>
<p class="why">What you write can become public on GitHub. Sending it lets its proposal count up to 2 dollars. The box takes 1333 characters: check the end of what you paste.</p>
{{with .From}}<div class="along"><input type="hidden" name="page" value="{{.Address}}"><p class="why">Goes along as context: the page {{.Title}}{{with .Subject}} · {{text .}}{{end}}{{with .Name}} · “{{text .}}”{{end}}</p></div>
{{end}}</form>
{{end}}`

// boxClient asks for what comes from the box.
func boxClient(tasks taskv1connect.TaskServiceClient) work.Client {
	return work.Client{Tasks: tasks, CapMicrodollars: wishCap, Origin: &taskv1.Origin{Kind: "box"}}
}

// Ask starts a request as the box does, for the same most, under a key in the form
// that NewWishKey makes. Asking again with the same key and wish starts nothing new.
func Ask(ctx context.Context, tasks taskv1connect.TaskServiceClient, key, commit, wish string) error {
	_, err := work.Submit(ctx, boxClient(tasks), key, Propose,
		&proposalv1.ProposeRequest{Repository: &changev1.Repository{Name: project.Repository, Commit: commit}, Wish: wish})
	if connect.CodeOf(err) == connect.CodeFailedPrecondition {
		// It was started by an earlier version of this server, at its own commit.
		if same, _ := wished(ctx, tasks, key, wish); same {
			return nil
		}
	}
	return err
}

// Asker is Ask for a server built from one commit.
func Asker(tasks taskv1connect.TaskServiceClient, commit string) func(context.Context, string, string) error {
	return func(ctx context.Context, key, wish string) error { return Ask(ctx, tasks, key, commit, wish) }
}

// wished reports whether the task of a key asks for a proposal about this wish for this
// project, at whatever commit. A failed lookup leaves that question open.
func wished(ctx context.Context, tasks taskv1connect.TaskServiceClient, key, wish string) (bool, error) {
	found, err := tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: key}))
	if err != nil {
		return false, err
	}
	task := found.Msg.Task
	asked := &proposalv1.ProposeRequest{}
	return task.GetContract() == Propose.Name && Propose.Takes(task.GetContractVersion()) &&
		task.GetCapMicrodollars() == wishCap && task.GetInput().UnmarshalTo(asked) == nil &&
		asked.Wish == wish && asked.Repository.GetName() == project.Repository, nil
}

// WishHandler takes what a person wishes for on a page, and asks for a proposal about
// this project at the commit that the server was built from. A form that names an expired
// request sends that one again, with the text and the page that are recorded on it.
//
// It is apart from the pages, which Denden may change by itself.
func WishHandler(tasks taskv1connect.TaskServiceClient, commit string, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// As for a decision: a browser says where a form was, and no page can alter that.
		if r.Header.Get("Sec-Fetch-Site") != "same-origin" {
			http.Error(w, "Send a request from Denden's own page, over https or on its machine.", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Denden could not read this. Go back, and try a shorter request.", http.StatusBadRequest)
			return
		}
		key := r.PostFormValue("key")
		// A browser sends each line break as two bytes.
		wish := strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("wish"), "\r\n", "\n"))
		again := r.PostFormValue("again")
		var refused string
		switch {
		case commit == build.Unknown:
			refused = "Denden takes no request here, because this server does not know which commit it was built from."
		case !wishKey.MatchString(key) || again != "" && key != AgainKey(again):
			refused = "This is not a form of Denden's. Load a page of Den again, and send your request from there."
		case again == "" && wish == "":
			refused = "The request is empty. Go back, and write it."
		case len(wish) > maxWish:
			refused = fmt.Sprintf("A request has at most %d bytes. Go back, and shorten it.", maxWish)
		}
		if refused != "" {
			http.Error(w, refused, http.StatusBadRequest)
			return
		}
		// The page says from this that it was taken. The key has the form checked above.
		taken := "/for-you?sent=" + key
		var page *proposalv1.Page
		if again == "" {
			// Only the address comes from the browser, and only what is a page of Den is kept.
			// A form that is sent again keeps the page that was taken first, because wished
			// does not compare it.
			page = PageAt(r.PostFormValue("page"))
			lookUpName(r.Context(), tasks, page)
		} else {
			asked, err := expired(r.Context(), tasks, again)
			switch {
			case connect.CodeOf(err) == connect.CodeNotFound || err == nil && asked == nil:
				http.Error(w, "There is no expired request to send again. Load For you again.", http.StatusConflict)
				return
			case err != nil:
				log.WarnContext(r.Context(), "an expired request could not be read", "key", key, "code", connect.CodeOf(err).String())
				http.Error(w, "Denden could not read the expired request, or why it ended. Reload this page to try again.", http.StatusServiceUnavailable)
				return
			}
			wish, page = asked.Wish, asked.Page
		}
		_, err := work.Submit(r.Context(), boxClient(tasks), key, Propose,
			&proposalv1.ProposeRequest{Repository: &changev1.Repository{Name: project.Repository, Commit: commit}, Wish: wish, Page: page})
		if err != nil {
			// Only the code, so that nothing of the wish can get into the log.
			code := connect.CodeOf(err)
			log.WarnContext(r.Context(), "a request was not taken", "key", key, "code", code.String())
			if code == connect.CodeFailedPrecondition {
				same, readErr := wished(r.Context(), tasks, key, wish)
				if same {
					http.Redirect(w, r, taken, http.StatusSeeOther)
					return
				}
				if readErr == nil || connect.CodeOf(readErr) == connect.CodeNotFound {
					http.Error(w, "This form was sent before. Look under Being prepared for you on For you. For a new request, load a page of Den again.", http.StatusConflict)
					return
				}
			}
			http.Error(w, "Denden could not confirm that it took your request. Reload this page to send it again: one form starts one proposal.", http.StatusServiceUnavailable)
			return
		}
		http.Redirect(w, r, taken, http.StatusSeeOther)
	})
}
