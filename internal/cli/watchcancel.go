package cli

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/show"
	"github.com/davecarr1024/denden/internal/task"
)

// cancelCategories are the reasons for which a watching session cancels.
var cancelCategories = []string{"wrong-scope", "repeated-failure", "no-longer-wanted"}

// cancelLine is one line about a cancellation, to stand in the log of a watch.
type cancelLine struct {
	At       string `json:"at"`
	Event    string `json:"event"`
	Root     string `json:"root"`
	State    string `json:"state,omitempty"`
	Category string `json:"category,omitempty"`
	Call     string `json:"call,omitempty"`
	Reply    string `json:"reply,omitempty"`
	By       string `json:"cancelled_by,omitempty"`
	Why      string `json:"why,omitempty"`
}

// watchCancel cancels a root task that a watch showed, if it still has the state
// that was seen. It writes what it intends before it asks, and asks once. No line
// and no error holds what the server said, which can be private.
func (c CLI) watchCancel(ctx context.Context, args []string) error {
	root, observed, category := args[0], args[1], args[2]
	if !slices.Contains(cancelCategories, category) {
		return ErrUsage
	}
	record := func(line cancelLine) error {
		line.At, line.Root = c.Now().UTC().Format(time.RFC3339), cmp.Or(line.Root, root)
		return json.NewEncoder(c.Out).Encode(line)
	}
	refuse := func(why, state string) error {
		err := record(cancelLine{Event: "cancel_refused", Root: refusedID(root), State: state, Why: why})
		return errors.Join(fmt.Errorf("nothing was cancelled: %s", why), err)
	}
	read := func() (*taskv1.Task, error) {
		ctx, cancel := context.WithTimeout(ctx, readTimeout)
		defer cancel()
		found, err := c.Tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: root}))
		if err != nil {
			return nil, err
		}
		return found.Msg.Task, nil
	}

	if strings.Contains(root, "/") {
		return refuse("not_a_root", "")
	}
	// A mistyped ID can name a task that no watch shows.
	if !fromRequest(root) {
		return refuse("not_a_request", "")
	}
	if !knownState(observed) {
		return refuse("unknown_state", "")
	}
	before, err := read()
	switch {
	case connect.CodeOf(err) == connect.CodeNotFound:
		return refuse("missing", "")
	case err != nil:
		return refuse("unread", "")
	}
	switch now := show.StateName(before.GetState()); {
	case !knownState(now):
		return refuse("unknown_state", "")
	case task.Final(before.State):
		return refuse("ended", now)
	case now != observed:
		return refuse("changed_state", now)
	}

	// The call's own ID is what later shows that it was this call that cancelled.
	call := rand.Text()
	if err := record(cancelLine{Event: "cancel_intent", State: observed, Category: category, Call: call}); err != nil {
		return fmt.Errorf("nothing was cancelled, because the intent could not be written: %w", err)
	}
	response, err := c.Tasks.Cancel(ctx, connect.NewRequest(&taskv1.CancelRequest{
		Id: root, Reason: "watching session: " + category + ", call " + call,
	}))
	reply := cancelLine{Event: "cancel_reply", Category: category, Call: call, Reply: "unknown"}
	if err == nil {
		reply.Reply = "received"
		reply.State, reply.By = ending(response.Msg.Task, call)
	}
	unwritten := record(reply)

	seen := cancelLine{Event: "cancel_observed", Category: category, Call: call, State: "unknown"}
	if after, err := read(); err == nil {
		seen.State, seen.By = ending(after, call)
	}
	if err := errors.Join(unwritten, record(seen)); err != nil {
		return fmt.Errorf("the cancellation was sent, but not all that came of it could be written, so read the task: %w", err)
	}
	if reply.By != byThisCall && seen.By != byThisCall {
		return errors.New("the cancellation was sent and is not confirmed: read the task before doing anything else")
	}
	return nil
}

// maxLoggedID is how many bytes of a refused ID are logged.
const maxLoggedID = 100

// refusedID is how the ID of a refused cancellation stands in the log. A short name
// of a request stands as it is, to be found beside the lines of the watch. Anything
// else is quoted in ASCII and cut, so that it cannot forge a line or fill the log.
func refusedID(id string) string {
	switch {
	case len(id) > maxLoggedID:
		return strconv.QuoteToASCII(id[:maxLoggedID]) + "..."
	case !fromRequest(id):
		return strconv.QuoteToASCII(id)
	}
	return id
}

// knownState reports whether this program knows a state of this name.
func knownState(name string) bool {
	for number := range taskv1.State_name {
		if state := taskv1.State(number); state != taskv1.State_STATE_UNSPECIFIED && show.StateName(state) == name {
			return true
		}
	}
	return false
}

// byThisCall says that the record of a cancelled task names the call.
const byThisCall = "this_call"

// ending returns a task's state and, if it is cancelled, whether its record shows
// that the call did that.
func ending(t *taskv1.Task, call string) (state, by string) {
	state = show.StateName(t.GetState())
	if t.GetState() == taskv1.State_STATE_CANCELLED {
		by = "not_shown"
		if strings.Contains(t.GetOutcome().GetFailure().GetExplanation(), call) {
			by = byThisCall
		}
	}
	return state, by
}
