package propose

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"strings"

	"connectrpc.com/connect"

	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/task"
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

// Resendable returns what a request of the box asked for, if it can be sent again: the
// records say that it was cancelled because this question of it lapsed, and the box can
// take its text. It returns nil for any other task.
func Resendable(root, question *taskv1.Task) (*proposalv1.ProposeRequest, error) {
	// A question that was cancelled by hand had a time to expire at too, so only the
	// recorded reason tells that it lapsed.
	if !FromBox(root.Id) || root.Origin.GetKind() != "box" || root.Contract != Propose.Name ||
		!Propose.Takes(root.ContractVersion) || root.State != taskv1.State_STATE_CANCELLED ||
		!LapsedQuestion(question) || question.Outcome.GetFailure().GetExplanation() != task.Lapsed {
		return nil, nil
	}
	asked := &proposalv1.ProposeRequest{}
	if err := root.Input.UnmarshalTo(asked); err != nil || asked.Wish == "" || len(asked.Wish) > maxWish {
		return nil, err
	}
	return asked, nil
}

// expired reads a task and why it ended, and returns what Resendable does.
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
	why := root.Outcome.GetFailure().GetCause()
	if why == "" {
		return nil, nil
	}
	cause, err := get(why)
	if connect.CodeOf(err) == connect.CodeNotFound {
		// The request is there, so this is not the same as there being no such request.
		return nil, connect.NewError(connect.CodeDataLoss, errors.New("why it ended is not recorded"))
	}
	if err != nil {
		return nil, err
	}
	return Resendable(root, cause)
}
