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
)

// wishKey is the form of the keys that NewWishKey makes.
var wishKey = regexp.MustCompile(`^wish-[a-z2-7]{26}$`)

// NewWishKey returns a random name for the request that one form of a wish starts, so
// that a form that is sent twice starts one.
func NewWishKey() string { return "wish-" + strings.ToLower(rand.Text()[:26]) }

// wished reports whether the task of a key asks for a proposal about this wish for this
// project, at whatever commit. A failed lookup leaves that question open.
func wished(ctx context.Context, tasks taskv1connect.TaskServiceClient, key, wish string) (bool, error) {
	found, err := tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: key}))
	if err != nil {
		return false, err
	}
	task := found.Msg.Task
	asked := &proposalv1.ProposeRequest{}
	return task.GetContract() == Propose.Name && task.GetContractVersion() == Propose.Version &&
		task.GetCapMicrodollars() == wishCap && task.GetInput().UnmarshalTo(asked) == nil &&
		asked.Wish == wish && asked.Repository.GetName() == project.Repository, nil
}

// WishHandler takes what a person wishes for on a page, and asks for a proposal about
// this project at the commit that the server was built from.
//
// It is apart from the pages, which Denden may change by itself.
func WishHandler(tasks taskv1connect.TaskServiceClient, commit string, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// As for a decision: a browser says where a form was, and no page can alter that.
		if r.Header.Get("Sec-Fetch-Site") != "same-origin" {
			http.Error(w, "Send a wish from Denden's own page, over https or on its machine.", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Denden could not read this. Go back, and try a shorter wish.", http.StatusBadRequest)
			return
		}
		key := r.PostFormValue("key")
		// A browser sends each line break as two bytes.
		wish := strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("wish"), "\r\n", "\n"))
		var refused string
		switch {
		case commit == build.Unknown:
			refused = "Denden takes no wish here, because this server does not know which commit it was built from."
		case !wishKey.MatchString(key):
			refused = "This is not a form of Denden's. Load For you again, and send your wish from there."
		case wish == "":
			refused = "The wish is empty. Go back, and write it."
		case len(wish) > maxWish:
			refused = fmt.Sprintf("A wish has at most %d bytes. Go back, and shorten it.", maxWish)
		}
		if refused != "" {
			http.Error(w, refused, http.StatusBadRequest)
			return
		}
		_, err := work.Submit(r.Context(), work.Client{Tasks: tasks, CapMicrodollars: wishCap}, key, Propose,
			&proposalv1.ProposeRequest{Repository: &changev1.Repository{Name: project.Repository, Commit: commit}, Wish: wish})
		if err != nil {
			// Only the code, so that nothing of the wish can get into the log.
			code := connect.CodeOf(err)
			log.WarnContext(r.Context(), "a wish was not taken", "key", key, "code", code.String())
			if code == connect.CodeFailedPrecondition {
				same, readErr := wished(r.Context(), tasks, key, wish)
				switch {
				case same:
					http.Redirect(w, r, "/for-you", http.StatusSeeOther)
					return
				case readErr == nil:
					http.Error(w, "This form was sent before. Look under Being prepared for you on For you. For a new wish, load that page again.", http.StatusConflict)
					return
				case connect.CodeOf(readErr) == connect.CodeNotFound:
					http.Error(w, "Denden refused your wish, and this form started nothing. Go back, copy your wish, load For you again, and send it from there.", http.StatusConflict)
					return
				}
			}
			http.Error(w, "Denden could not confirm that it took your wish. Reload this page to send it again: one form starts one proposal.", http.StatusServiceUnavailable)
			return
		}
		http.Redirect(w, r, "/for-you", http.StatusSeeOther)
	})
}
