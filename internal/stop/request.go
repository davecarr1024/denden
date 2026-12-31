package stop

// One request is held, let go on or ended here. It is apart from the pages, which Denden
// may change by itself.

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/task"
)

// RequestPath is where the panel of the map sends what a person does with one request.
const RequestPath = "/request"

// stoppedReason is what the record of a task says of a request that was ended here. It
// names nobody, because records can become public.
const stoppedReason = "a person stopped it from the page"

// RequestControl holds, lets go on and cancels requests, as scheduler.Service does.
type RequestControl interface {
	HoldAnew(ctx context.Context, root string, seen int64, by string) (bool, error)
	GoOn(ctx context.Context, root string, number int64, by string) error
	Get(context.Context, *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error)
	Cancel(context.Context, *connect.Request[taskv1.CancelRequest]) (*connect.Response[taskv1.CancelResponse], error)
}

// RequestHandler takes what a person does with one request. It records only what changed
// something, so that a send which comes twice leaves one act.
func RequestHandler(tasks RequestControl, record authority.Recorder, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A browser says where a form was, as for a decision.
		if r.Header.Get("Sec-Fetch-Site") != "same-origin" {
			http.Error(w, "Do this on Denden's own page, over https or on its machine.", http.StatusForbidden)
			return
		}
		who, refusal := reader(r)
		if refusal != "" {
			http.Error(w, refusal, http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		root := r.PostFormValue("id")
		if root == "" || task.Root(root) != root {
			http.Error(w, "Name a request.", http.StatusBadRequest)
			return
		}
		// The latest hold that the sender saw. Without one it is 0.
		seen, _ := strconv.ParseInt(r.PostFormValue("seen"), 10, 64)
		var what string
		var changed bool
		var err error
		switch r.PostFormValue("act") {
		case "hold":
			what = "Hold"
			changed, err = tasks.HoldAnew(r.Context(), root, seen, who)
		case "go-on":
			what = "Go on"
			err = tasks.GoOn(r.Context(), root, seen, who)
			changed = err == nil
		case "cancel":
			what = "Stop this request"
			changed, err = cancel(r.Context(), tasks, root)
		default:
			http.Error(w, "Say hold, go-on or cancel.", http.StatusBadRequest)
			return
		}
		switch {
		case errors.Is(err, scheduler.ErrHoldMoved), errors.Is(err, scheduler.ErrNotUnfinished):
			http.Error(w, "The request has ended, or was held or let go on since you looked.", http.StatusConflict)
			return
		case connect.CodeOf(err) == connect.CodeNotFound:
			http.Error(w, "There is no such request.", http.StatusNotFound)
			return
		case err != nil:
			log.WarnContext(r.Context(), "an act on a request failed", "act", what, "error", err)
			http.Error(w, "Denden cannot do this now.", http.StatusServiceUnavailable)
			return
		}
		if changed {
			record(r.Context(), authority.Act{Who: who, What: what, Subject: root})
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// cancel cancels an unfinished request as the command line does, and reports whether
// there was anything left to cancel.
func cancel(ctx context.Context, tasks RequestControl, root string) (bool, error) {
	got, err := tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: root}))
	if err != nil || task.Final(got.Msg.Task.State) {
		return false, err
	}
	_, err = tasks.Cancel(ctx, connect.NewRequest(&taskv1.CancelRequest{Id: root, Reason: stoppedReason}))
	return err == nil, err
}
