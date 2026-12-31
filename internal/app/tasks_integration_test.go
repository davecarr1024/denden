//go:build integration

package app_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
	"github.com/davecarr1024/denden/internal/app"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	limit  = 30 * time.Second
	review = "denden.testing.v1.WritingService.Review"
)

var look = contract.Must[*testingv1.LookRequest, *testingv1.Note]("denden.testing.v1.WritingService.Look")

func submit(t *testing.T, server *servertest.Server, key string, work tt.Work) *taskv1.Task {
	t.Helper()
	response, err := server.Tasks.Submit(t.Context(), connect.NewRequest(work.Request(key, nil)))
	if err != nil {
		t.Fatalf("submit %s: %v", key, err)
	}
	return response.Msg.Task
}

// waitFor waits until a server says that a task is in a state. Asking does not
// itself make anything happen.
func waitFor(t *testing.T, server *servertest.Server, id string, want taskv1.State) *taskv1.Task {
	t.Helper()
	var last *taskv1.Task
	eventually.Within(t, limit, fmt.Sprintf("%s to be %s", id, want), func() error {
		response, err := server.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
		if err != nil {
			return err
		}
		if last = response.Msg.Task; last.State != want {
			return fmt.Errorf("it is {%v}", last)
		}
		return nil
	})
	return last
}

func TestServeFreesTheTasksOfSilentWorkers(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), env{config.Lease: "100ms"})
	submit(t, server, "job", tt.Look("rail"))
	claimed, err := server.Tasks.Claim(t.Context(), connect.NewRequest(&taskv1.ClaimRequest{
		Worker: "silent", Offers: []*taskv1.Offer{{Contract: look.Name, ContractVersion: look.Version, Implementation: "none", ImplementationVersion: "1"}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := claimed.Msg.LeaseDuration.AsDuration(); got != 100*time.Millisecond {
		t.Errorf("the lease lasts %v, want what the settings say", got)
	}

	freed := waitFor(t, server, "job", tt.Ready)

	if len(freed.Attempts) != 1 || freed.Attempts[0].State != tt.AttemptExpired {
		t.Errorf("attempts are %v, want one that expired", freed.Attempts)
	}
}

func TestServeKeepsAWorkersJobForWorkers(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)))
	server.WaitReady()
	tasks := taskv1connect.NewTaskServiceClient(http.DefaultClient, server.URL)
	items := knowledgev1connect.NewKnowledgeServiceClient(http.DefaultClient, server.URL)
	views := viewv1connect.NewViewServiceClient(http.DefaultClient, server.URL)
	readings := planv1connect.NewPlanServiceClient(http.DefaultClient, server.URL)

	_, submitErr := tasks.Submit(t.Context(), connect.NewRequest(tt.Look("rail").Request("job", nil)))
	_, listErr := tasks.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{}))
	_, claimErr := tasks.Claim(t.Context(), connect.NewRequest(&taskv1.ClaimRequest{}))
	_, putErr := items.PutVersion(t.Context(), connect.NewRequest(&knowledgev1.PutVersionRequest{}))
	_, viewErr := views.PutView(t.Context(), connect.NewRequest(&viewv1.PutViewRequest{}))
	_, readingErr := readings.ReportReading(t.Context(), connect.NewRequest(&planv1.ReportReadingRequest{}))

	if submitErr != nil || listErr != nil {
		t.Errorf("submit = %v and list = %v, want both open to everyone", submitErr, listErr)
	}
	for name, err := range map[string]error{"claim": claimErr, "put version": putErr, "put view": viewErr, "report reading": readingErr} {
		if connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Errorf("%s without the secret = %v, want a refusal", name, err)
		}
	}
	if strings.Contains(server.Logs.String(), servertest.Secret) {
		t.Error("the server logs its secret")
	}
}

func TestServeShowsItsTasksAndRefusesOtherNames(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), env{config.HumanContracts: review, config.ServerNames: "home"})
	submit(t, server, "ask", tt.Review("draft"))
	for _, path := range []string{"/", "/task?id=ask", "/denden.task.v1.TaskService/List"} {
		for host, refused := range map[string]bool{"home": false, "evil.example": true} {
			request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+path, nil)
			if err != nil {
				t.Fatal(err)
			}
			request.Host = host
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			_ = response.Body.Close()
			if got := response.StatusCode == http.StatusMisdirectedRequest; got != refused {
				t.Errorf("%s at %s = %s, want refused: %v", path, host, response.Status, refused)
			}
		}
	}
	if status, body := servertest.Get(t, server.URL+"/overview"); status != http.StatusOK || !strings.Contains(body, "waits for you") {
		t.Errorf("the overview = %d %s, want the question", status, body)
	}
	if _, body := servertest.Get(t, server.URL+"/overview"); !strings.Contains(body, "1 request waits for you") {
		t.Errorf("the overview = %s, want what holds work back", body)
	}
}

// An upgrade is tried on a copy that has Den's data and secret.
func TestOnlyAServerWithAPublicNameAlerts(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	// This key cannot be opened, so a round fails at once, and nothing is sent.
	if _, err := pool.Exec(t.Context(), "INSERT INTO push_subscriptions (id, sealed) VALUES ('x', 'x')"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "INSERT INTO push_key (sealed) VALUES ('x')"); err != nil {
		t.Fatal(err)
	}
	unnamed := servertest.Start(t, dbtest.URL(pool))
	unnamed.WaitReady()
	named := servertest.Start(t, dbtest.URL(pool), env{config.PublicName: "den.example", config.PeopleAddr: "localhost:0", config.People: "ann"})
	const looked = "alerts: a round failed"
	eventually.Within(t, 30*time.Second, "the named server to look for alerts", func() error {
		if len(named.Logs.Find(looked, nil)) == 0 {
			return errors.New("it has not looked yet")
		}
		return nil
	})
	if len(unnamed.Logs.Find(looked, nil)) != 0 {
		t.Error("the server without a public name looks for alerts to send")
	}

	for server, want := range map[*servertest.Server]int{unnamed: http.StatusNotFound, named: http.StatusOK} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.Entrance+"/push/key", nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Origin", server.Entrance)
		request.Header.Set("Tailscale-User-Login", "ann")
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != want {
			t.Errorf("asking for the key gave %s, want %d", response.Status, want)
		}
	}
}

func TestServeKnowsWhichContractsArePeoples(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), env{config.HumanContracts: review})
	if asked := submit(t, server, "ask", tt.Review("draft")); !asked.Human {
		t.Error("the review is for a worker, want a person")
	}
	if job := submit(t, server, "job", tt.Look("rail")); job.Human {
		t.Error("the other task is for a person, want a worker")
	}
}

func TestWorkFulfilsTasksUntilItIsStopped(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)))
	answer := work.Implement(look, "echo", "v1", func(_ context.Context, _ *work.Task, r *testingv1.LookRequest) (work.Result[*testingv1.Note], error) {
		return work.Return(tt.Note("seen: " + r.Topic))
	})
	settings := env{config.ServerURL: server.URL, config.WorkerName: "ann"}
	ctx, stop := context.WithCancel(t.Context())
	logs, exited := &servertest.Logs{}, make(chan int, 1)
	go func() {
		exited <- app.Run(ctx, []string{"work"}, environment(settings), logs, logs, answer)
	}()
	submit(t, server, "job", tt.Look("rail"))

	done := waitFor(t, server, "job", tt.Succeeded)

	want := &testingv1.Note{}
	if err := done.Outcome.GetValue().UnmarshalTo(want); err != nil || want.Text != "seen: rail" {
		t.Errorf("the value is {%v}, %v; want the worker's", want, err)
	}
	if worker := done.Attempts[0].Worker; worker != "ann" {
		t.Errorf("the worker was %q, want the name in its settings", worker)
	}
	stop()
	if code := eventually.Receive(t, limit, "the worker to stop", exited); code != 0 {
		t.Errorf("exit code = %d, want 0; logs:\n%s", code, logs)
	}
	logs.Wait(t, "working", servertest.Fields{"worker": "ann", "server": server.URL})
	logs.Wait(t, "stopped", nil)
}
