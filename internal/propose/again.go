package propose

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"strings"

	"connectrpc.com/connect"

	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
)

// AgainKey returns the name of the request that sends an expired one again. It follows
// from the name of the expired one, so that however often that is sent, one starts.
func AgainKey(original string) string {
	sum := sha256.Sum256([]byte(original))
	return "wish-" + strings.ToLower(base32.StdEncoding.EncodeToString(sum[:]))[:26]
}

// LapsedQuestion reports whether a task is a question that lapsed, which cancels its
// request and is named as the cause. It reads no text, because a reader sees none.
func LapsedQuestion(t *taskv1.Task) bool {
	return t.GetState() == taskv1.State_STATE_CANCELLED && t.GetExpiresAt() != nil
}

// expired returns what a request of the box asked for, if it was cancelled because its
// question lapsed, and nil for any other task.
func expired(ctx context.Context, tasks taskv1connect.TaskServiceClient, id string) (*proposalv1.ProposeRequest, error) {
	get := func(id string) (*taskv1.Task, error) {
		found, err := tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: id}))
		if err != nil {
			return nil, err
		}
		return found.Msg.Task, nil
	}
	root, err := get(id)
	if err != nil {
		return nil, err
	}
	asked, why := &proposalv1.ProposeRequest{}, root.Outcome.GetFailure().GetCause()
	if !FromBox(id) || root.Contract != Propose.Name || !Propose.Takes(root.ContractVersion) ||
		root.State != taskv1.State_STATE_CANCELLED || why == "" || root.Input.UnmarshalTo(asked) != nil {
		return nil, nil
	}
	cause, err := get(why)
	if err != nil || !LapsedQuestion(cause) {
		return nil, err
	}
	return asked, nil
}
