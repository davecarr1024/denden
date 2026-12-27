//go:build cluster

package cluster_test

import (
	"fmt"
	"net/http/httptrace"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/testkit/cluster"
	"github.com/davecarr1024/denden/internal/testkit/clusterwork"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
	"github.com/davecarr1024/denden/internal/work"
)

// taskLimit allows for several leases to expire.
const taskLimit = time.Minute

func TestTasks(t *testing.T) {
	t.Parallel()
	shared := cluster.Start(t, cluster.Servers(2), cluster.Workers(2))

	t.Run("a worker killed before it hands off leaves no duplicates", func(t *testing.T) {
		c := shared.For(t)
		study := ask(t, c.Server(1), "killed", "moss")
		first := study.waitAtGate(1)

		c.WorkerNamed(first.Worker).Kill()
		study.waitAtGate(2)
		study.openGate()

		study.expectNote("about moss")
		study.expectAttempts(tt.AttemptExpired, tt.AttemptHandedOff)
		study.expectChildren("facts", "gate", "text")
		study.expectOneEnding()
	})

	t.Run("the late result of a paused worker is refused", func(t *testing.T) {
		c := shared.For(t)
		study := ask(t, c.Server(1), "paused", clusterwork.Itself)
		first := study.waitAtGate(1)

		paused := c.WorkerNamed(first.Worker)
		paused.Pause()
		second := study.waitAtGate(2)
		study.openGate()
		study.expectNote(second.Worker)
		paused.Resume()
		// It notices by itself, or it reports its value and is refused.
		paused.WaitForLog("attempt abandoned", "result not accepted")

		// Either way, this is what the scheduler says to such a value.
		study.expectRefused(&taskv1.FinishRequest{
			Lease:  &taskv1.Lease{Task: study.id, Attempt: 1},
			Result: &taskv1.FinishRequest_Value{Value: tt.Pack(tt.Note(first.Worker))},
		})
		study.expectNote(second.Worker)
		study.expectAttempts(tt.AttemptExpired, tt.AttemptSucceeded)
		study.expectOneEnding()
	})

	t.Run("a server killed among many tasks loses and doubles nothing", func(t *testing.T) {
		c := shared.For(t)
		var studies []studied
		for i := range 12 {
			studies = append(studies, ask(t, c.Server(1+i%2), fmt.Sprintf("many-%d", i), fmt.Sprintf("topic %d", i)))
		}
		for i := range studies {
			studies[i].waitAtGate(1)
		}

		// While the database is frozen, no server can finish what it is asked.
		// So the first server dies with every one of these requests in hand.
		c.Database().Pause()
		answers := make(chan error, len(studies))
		for i := range studies {
			studies[i].server = c.Server(1)
			sent := make(chan struct{})
			go func() { answers <- studies[i].answerGate(func() { close(sent) }) }()
			select {
			case <-sent:
			case err := <-answers:
				t.Fatalf("the request ended before the server had it: %v", err)
			}
		}
		c.Server(1).Kill()
		c.Database().Resume()
		for range studies {
			if err := <-answers; err == nil {
				t.Error("the killed server answered")
			}
		}

		for i := range studies {
			studies[i].server = c.Server(2)
			studies[i].openGate()
		}

		for i, study := range studies {
			study.expectNote(fmt.Sprintf("about topic %d", i))
			study.expectChildren("facts", "gate", "text")
			study.expectOneEnding()
		}
	})
}

// studied is a Study that a test asked for, seen through one server.
type studied struct {
	t      *testing.T
	server *cluster.Server
	id     string
}

func ask(t *testing.T, server *cluster.Server, key, topic string) studied {
	t.Helper()
	h, err := work.Submit(t.Context(), work.Client{Tasks: server.Tasks()}, key, clusterwork.Study, &testingv1.StudyRequest{Topic: topic})
	if err != nil {
		t.Fatal(err)
	}
	return studied{t: t, server: server, id: h.ID}
}

// tree returns the task and its descendants by ID.
func (s studied) tree() (map[string]*taskv1.Task, error) {
	response, err := s.server.Tasks().List(s.t.Context(), connect.NewRequest(&taskv1.ListRequest{Root: s.id}))
	if err != nil {
		return nil, err
	}
	tree := map[string]*taskv1.Task{}
	for _, task := range response.Msg.Tasks {
		tree[task.Id] = task
	}
	return tree, nil
}

// waitAtGate waits until the given attempt runs and the question at the gate
// has been asked, and returns the attempt.
func (s studied) waitAtGate(number int) *taskv1.Attempt {
	s.t.Helper()
	var attempt *taskv1.Attempt
	eventually.Within(s.t, taskLimit, fmt.Sprintf("attempt %d at %s to reach the gate", number, s.id), func() error {
		tree, err := s.tree()
		if err != nil {
			return err
		}
		task := tree[s.id]
		if task.State != tt.Running || len(task.Attempts) != number || tree[s.id+"/"+clusterwork.Gate].GetState() != tt.Ready {
			return fmt.Errorf("it is {%v}", task)
		}
		attempt = task.Attempts[number-1]
		return nil
	})
	return attempt
}

// openGate answers the question at the gate. A server that has just lost another
// one, or its database, may need a moment.
func (s studied) openGate() {
	s.t.Helper()
	eventually.Within(s.t, taskLimit, "the gate of "+s.id+" to open", func() error {
		return s.answerGate(func() {})
	})
}

// answerGate answers the question once. It calls sent when the whole request has
// been written to the server.
func (s studied) answerGate(sent func()) error {
	var once sync.Once // A request can be written again over a new connection.
	ctx := httptrace.WithClientTrace(s.t.Context(), &httptrace.ClientTrace{
		WroteRequest: func(wrote httptrace.WroteRequestInfo) {
			if wrote.Err == nil {
				once.Do(sent)
			}
		},
	})
	_, err := s.server.Tasks().Answer(ctx, connect.NewRequest(&taskv1.AnswerRequest{
		Id: s.id + "/" + clusterwork.Gate, By: "test", ContractVersion: clusterwork.Review.Version, Value: tt.Pack(tt.Yes),
	}))
	return err
}

func (s studied) expectNote(want string) {
	s.t.Helper()
	eventually.Within(s.t, taskLimit, s.id+" to return "+want, func() error {
		tree, err := s.tree()
		if err != nil {
			return err
		}
		note := &testingv1.Note{}
		if task := tree[s.id]; task.Outcome.GetValue().UnmarshalTo(note) != nil || note.Text != want {
			return fmt.Errorf("it is {%v}", task)
		}
		return nil
	})
}

func (s studied) mustTree() map[string]*taskv1.Task {
	s.t.Helper()
	tree, err := s.tree()
	if err != nil {
		s.t.Fatal(err)
	}
	return tree
}

func (s studied) expectAttempts(want ...taskv1.AttemptState) {
	s.t.Helper()
	var got []taskv1.AttemptState
	for _, attempt := range s.mustTree()[s.id].Attempts {
		got = append(got, attempt.State)
	}
	if !slices.Equal(got, want) {
		s.t.Errorf("attempts at %s ended as %v, want %v", s.id, got, want)
	}
}

func (s studied) expectChildren(want ...string) {
	s.t.Helper()
	var got []string
	for id := range s.mustTree() {
		if key, below := strings.CutPrefix(id, s.id+"/"); below {
			got = append(got, key)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		s.t.Errorf("the children of %s are %q, want %q", s.id, got, want)
	}
}

// expectRefused sends a result that must come too late.
func (s studied) expectRefused(late *taskv1.FinishRequest) {
	s.t.Helper()
	if _, err := s.server.Tasks().Finish(s.t.Context(), connect.NewRequest(late)); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		s.t.Errorf("finishing late = %v, want a refusal", err)
	}
}

// expectOneEnding checks that the recorded transitions of every task form one
// unbroken chain, which ends once, in the state that is stored.
func (s studied) expectOneEnding() {
	s.t.Helper()
	response, err := s.server.Tasks().History(s.t.Context(), connect.NewRequest(&taskv1.HistoryRequest{Root: s.id}))
	if err != nil {
		s.t.Fatal(err)
	}
	reached, endings := map[string]taskv1.State{}, map[string]int{}
	for _, moved := range response.Msg.Transitions {
		if moved.From != reached[moved.Task] {
			s.t.Errorf("%s moved from %s, but was %s", moved.Task, moved.From, reached[moved.Task])
		}
		reached[moved.Task] = moved.To
		if moved.To == tt.Succeeded {
			endings[moved.Task]++
		}
	}
	for id, task := range s.mustTree() {
		if task.State != tt.Succeeded || reached[id] != tt.Succeeded || endings[id] != 1 {
			s.t.Errorf("%s is %s after %d endings, and its history stops at %s", id, task.State, endings[id], reached[id])
		}
	}
}
