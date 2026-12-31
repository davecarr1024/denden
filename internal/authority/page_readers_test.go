package authority_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"

	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
)

func TestAReaderDoesNotSeeWhereARequestWasWritten(t *testing.T) {
	t.Parallel()
	page := &proposalv1.Page{Address: "/task?id=private-job", Title: "Private title", Subject: "private-job", Name: "Private name"}
	tasks := authority.ReadTasks{TaskServiceClient: oneTask{task: &taskv1.Task{Id: "ask-1", Input: pack(t, &proposalv1.ProposeRequest{Page: page})}}}
	got, err := tasks.Get(comesIn(t, "eve"), connect.NewRequest(&taskv1.GetRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	asked := &proposalv1.ProposeRequest{}
	if err := got.Msg.Task.Input.UnmarshalTo(asked); err != nil {
		t.Fatal(err)
	}
	if shown := asked.String(); strings.Contains(strings.ToLower(shown), "private") {
		t.Errorf("a reader is shown %s", shown)
	}
}
