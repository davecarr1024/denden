//go:build integration

package scheduler_test

import (
	"testing"

	"google.golang.org/protobuf/proto"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestARecordMayLeaveOutAFilledInInputThatIsTheInput(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("one", tt.Look("rail"))
	// It is stored that way.
	var record []byte
	if err := left.pool.QueryRow(t.Context(), "SELECT record FROM tasks WHERE id = 'one'").Scan(&record); err != nil {
		t.Fatal(err)
	}
	stored := &taskv1.Task{}
	if err := proto.Unmarshal(record, stored); err != nil || stored.CompleteInput != nil || !stored.CompleteInputIsInput {
		t.Errorf("stored %v and %t, %v, want the input once", stored.CompleteInput, stored.CompleteInputIsInput, err)
	}
	// A worker gets its input all the same, and so does a reader.
	claimed, err := left.tryClaim("ann", offer(look))
	if err != nil {
		t.Fatal(err)
	}
	got := left.get("one")
	for _, read := range []*taskv1.Task{claimed.Task, got} {
		if read.CompleteInputIsInput || !proto.Equal(read.CompleteInput, read.Input) {
			t.Errorf("read %v and %t, want the input %v", read.CompleteInput, read.CompleteInputIsInput, read.Input)
		}
	}
}
