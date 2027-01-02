//go:build integration

package propose_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
	_ "unsafe" // To stand in for the linker.

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/work"
)

//go:linkname stamped github.com/davecarr1024/denden/internal/build.commit
var stamped string

// stampWished makes the program one that was built from wishedAt, until the test ends.
// A test that calls it does not run beside others, because the commit is the program's.
func stampWished(t *testing.T) {
	t.Helper()
	before := stamped
	stamped = wishedAt
	t.Cleanup(func() { stamped = before })
}

// atticWish is longer than what a page shows of a request.
const atticWish = "Make the brass bell on the attic stairs ring twice when the purple kettle boils, " +
	"and not at all while the made-up cat sleeps.\nThe second line says: only on odd Tuesdays."

func atticPage() *proposalv1.Page {
	return &proposalv1.Page{Address: "/task?id=made-up-bell", Title: "Task", Subject: "made-up-bell", Name: "The brass bell"}
}

// boxedFromAttic submits a request of the box with the page that went along.
func (s system) boxedFromAttic(tasks taskv1connect.TaskServiceClient) string {
	s.t.Helper()
	key := propose.NewWishKey()
	box := work.Client{Tasks: tasks, CapMicrodollars: 2_000_000, Origin: &taskv1.Origin{Kind: "box"}}
	in := &proposalv1.ProposeRequest{Repository: s.at(s.hub.Base), Wish: atticWish, Page: atticPage()}
	if _, err := work.Submit(s.t.Context(), box, key, propose.Propose, in); err != nil {
		s.t.Fatal(err)
	}
	return key
}

// lapsedRequest starts a server, and on it a request whose question lapses. No worker
// runs afterwards, so what is sent later stays as it was sent.
func lapsedRequest(t *testing.T, settings map[string]string, submitter func(*servertest.Server) taskv1connect.TaskServiceClient) (system, string) {
	t.Helper()
	db := dbtest.New(t)
	environment := map[string]string{config.HumanContracts: decision.Decide.Name}
	for name, value := range settings {
		environment[name] = value
	}
	s := system{
		t: t, hub: githubtest.New(t, map[string]string{"code.go": "package code\n"}), asked: make(chan string, 20), db: db,
		server: servertest.Start(t, dbtest.URL(db), environment),
	}
	stop := s.run("drafter", propose.Implementations(writer{output: unsure, questions: s.asked}, "made-up-plan",
		propose.Repositories{Local: s.hub.Repositories})...)
	key := s.boxedFromAttic(submitter(s.server))
	question := s.question()
	eventually.Within(t, limit, "the request to hand off", func() error {
		if s.read(key).State != taskv1.State_STATE_HANDED_OFF {
			return errors.New("it still runs")
		}
		return nil
	})
	s.age(question.Id, week+time.Second)
	eventually.Within(t, limit, "the request to end", func() error {
		if s.read(key).State != taskv1.State_STATE_CANCELLED {
			return errors.New("it has not ended")
		}
		return nil
	})
	stop()
	return s, key
}

// proposals counts the requests for a proposal.
func (s system) proposals() (n int) {
	s.t.Helper()
	listed, err := s.server.Tasks.List(s.t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true}))
	if err != nil {
		s.t.Fatal(err)
	}
	for _, t := range listed.Msg.Tasks {
		if t.Contract == propose.Propose.Name {
			n++
		}
	}
	return n
}

// visit sends a request as somebody who came in under a login, and follows nothing.
func visit(t *testing.T, login, method, address string, form url.Values) (int, string) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), method, address, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Sec-Fetch-Site", "same-origin")
	if login != "" {
		request.Header.Set("Tailscale-User-Login", login)
	}
	client := &http.Client{Timeout: limit, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, string(body)
}

func againForm(original string) url.Values {
	return url.Values{"key": {propose.AgainKey(original)}, "again": {original}}
}

func TestAnExpiredRequestIsSentAgainByHand(t *testing.T) {
	for name, phone := range map[string]bool{"a mouse on a desktop": false, "a finger on a phone": true} {
		t.Run(name, func(t *testing.T) {
			stampWished(t)
			s, original := lapsedRequest(t, nil, func(server *servertest.Server) taskv1connect.TaskServiceClient { return server.Tasks })
			byHand := s.boxedFromAttic(s.server.Tasks)
			if _, err := s.server.Tasks.Cancel(t.Context(), connect.NewRequest(&taskv1.CancelRequest{Id: byHand, Reason: "not wanted"})); err != nil {
				t.Fatal(err)
			}
			before := s.tree(original)

			tab := browser.Open(t, s.server.URL+"/for-you")
			if phone {
				tab.Phone(390, 844)
			} else {
				tab.Resize(1280, 800)
			}
			// Only the one that expired offers it, and the button is where a hand reaches it.
			tab.Wait(`(() => {
				const buttons = document.querySelectorAll("#unprepared button");
				if (document.readyState !== "complete" || buttons.length !== 1 ||
					document.querySelectorAll("#unprepared article").length !== 2) return false;
				buttons[0].scrollIntoView({ block: "center" });
				const box = buttons[0].getBoundingClientRect();
				return document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2) === buttons[0];
			})()`)
			if got := s.proposals(); got != 2 {
				t.Fatalf("after reading the page there are %d requests", got)
			}
			if phone {
				tab.Tap(tab.Middle("#unprepared button"))
			} else {
				tab.Click(tab.Middle("#unprepared button"))
			}
			again := propose.AgainKey(original)
			eventually.Within(t, limit, "the new request", func() error {
				_, err := s.server.Tasks.Get(context.Background(), connect.NewRequest(&taskv1.GetRequest{Id: again}))
				return err
			})

			made, asked := s.read(again), &proposalv1.ProposeRequest{}
			if err := made.Input.UnmarshalTo(asked); err != nil {
				t.Fatal(err)
			}
			want := &proposalv1.ProposeRequest{Repository: s.at(wishedAt), Wish: atticWish, Page: atticPage()}
			want.Repository.Name = project.Repository
			if !proto.Equal(asked, want) {
				t.Errorf("it asks %v, want %v", asked, want)
			}
			if made.Contract != propose.Propose.Name || !propose.FromBox(made.Id) || made.Origin.GetKind() != "box" ||
				made.CapMicrodollars != 2_000_000 || made.Outcome != nil {
				t.Errorf("the new request is %v", made)
			}

			form := againForm(original)
			if status, said := visit(t, "", http.MethodPost, s.server.URL+propose.WishPath, form); status != http.StatusSeeOther {
				t.Errorf("the same send again gave %d: %s", status, said)
			}
			later := propose.WishHandler(s.server.Tasks, strings.Repeat("f", 40), s.server.Logs.Logger())
			if status, to, said := send(t, later, "same-origin", form.Encode()); status != http.StatusSeeOther || to != "/for-you?sent="+again {
				t.Errorf("the same send after an upgrade gave %d to %q: %s", status, to, said)
			}
			if got := s.proposals(); got != 3 {
				t.Errorf("there are %d requests, want the two and one more", got)
			}
			after := s.tree(original)
			if len(after) != len(before) {
				t.Fatalf("the old request has %d tasks, not %d", len(after), len(before))
			}
			for i := range before {
				if !proto.Equal(before[i], after[i]) {
					t.Errorf("the old request changed from %v to %v", before[i], after[i])
				}
			}
			if _, body := servertest.Get(t, s.server.URL+"/for-you"); strings.Contains(body, ">Send again<") || !strings.Contains(body, again) {
				t.Errorf("For you after it was sent:\n%s", body)
			}

			for what, refused := range map[string]struct {
				form   url.Values
				status int
			}{
				"cancelled for another reason": {againForm(byHand), http.StatusConflict},
				"a request that is not there":  {againForm(propose.NewWishKey()), http.StatusConflict},
				"another key":                  {url.Values{"key": {propose.NewWishKey()}, "again": {original}}, http.StatusBadRequest},
			} {
				if status, said := visit(t, "", http.MethodPost, s.server.URL+propose.WishPath, refused.form); status != refused.status {
					t.Errorf("%s gave %d: %s", what, status, said)
				}
			}
			if got := s.proposals(); got != 3 {
				t.Errorf("after what was refused there are %d requests", got)
			}
		})
	}
}

func TestAReaderCannotSendAnExpiredRequestAgain(t *testing.T) {
	stampWished(t)
	ann := &http.Client{Transport: signedInAs("ann")}
	s, original := lapsedRequest(t,
		map[string]string{config.PeopleAddr: "localhost:0", config.PublicName: "den.example", config.People: "ann"},
		func(server *servertest.Server) taskv1connect.TaskServiceClient {
			return taskv1connect.NewTaskServiceClient(ann, server.Entrance)
		})

	if _, body := visit(t, "ann", http.MethodGet, s.server.Entrance+"/for-you", nil); !strings.Contains(body, ">Send again<") {
		t.Errorf("the owner is not offered it:\n%s", body)
	}
	_, body := visit(t, "eve", http.MethodGet, s.server.Entrance+"/for-you", nil)
	for _, private := range []string{">Send again<", "brass bell", "purple kettle"} {
		if strings.Contains(body, private) {
			t.Errorf("a reader sees %q:\n%s", private, body)
		}
	}
	if status, said := visit(t, "eve", http.MethodPost, s.server.Entrance+propose.WishPath, againForm(original)); status != http.StatusForbidden || strings.Contains(said, "brass bell") {
		t.Errorf("a reader sending it got %d: %s", status, said)
	}
	if got := s.proposals(); got != 1 {
		t.Errorf("there are %d requests", got)
	}
}

func TestAnotherRequestUnderItsNameDoesNotHideAnExpiredOne(t *testing.T) {
	stampWished(t)
	s, original := lapsedRequest(t, nil, func(server *servertest.Server) taskv1connect.TaskServiceClient { return server.Tasks })
	if err := propose.Ask(t.Context(), s.server.Tasks, propose.AgainKey(original), wishedAt, "something else"); err != nil {
		t.Fatal(err)
	}
	if _, body := servertest.Get(t, s.server.URL+"/for-you"); !strings.Contains(body, ">Send again<") {
		t.Errorf("it is no longer offered:\n%s", body)
	}
	if status, said := visit(t, "", http.MethodPost, s.server.URL+propose.WishPath, againForm(original)); status != http.StatusConflict {
		t.Errorf("sending it gave %d: %s", status, said)
	}
}

// signedInAs has a client come in with a login, as Tailscale's proxy gives it.
type signedInAs string

func (s signedInAs) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Tailscale-User-Login", string(s))
	return http.DefaultTransport.RoundTrip(r)
}

// storedTasks holds tasks by name. One held as nil is not found, and any other fails to
// be read.
type storedTasks struct {
	taskv1connect.TaskServiceClient
	held map[string]*taskv1.Task
}

func (s storedTasks) Get(_ context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	if found, ok := s.held[r.Msg.Id]; ok {
		if found == nil {
			return nil, connect.NewError(connect.CodeNotFound, errors.New("no such task"))
		}
		return connect.NewResponse(&taskv1.GetResponse{Task: found}), nil
	}
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("read interrupted"))
}

func TestAnExpiredRequestThatCannotBeReadCanBeTriedAgain(t *testing.T) {
	t.Parallel()
	original := propose.NewWishKey()
	root := &taskv1.Task{
		Id:              original,
		Origin:          &taskv1.Origin{Kind: "box"},
		Contract:        propose.Propose.Name,
		ContractVersion: propose.Propose.Version,
		State:           taskv1.State_STATE_CANCELLED,
		Outcome:         &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Cause: "made-up-cause"}}},
	}
	for what, held := range map[string]map[string]*taskv1.Task{
		"the request":                   nil,
		"its cause":                     {original: root},
		"its cause, which is not there": {original: root, "made-up-cause": nil},
	} {
		logs := &servertest.Logs{}
		handler := propose.WishHandler(storedTasks{held: held}, wishedAt, logs.Logger())
		status, _, said := send(t, handler, "same-origin", againForm(original).Encode())
		if status != http.StatusServiceUnavailable || !strings.Contains(said, "Reload this page") {
			t.Errorf("without %s: got %d: %s", what, status, said)
		}
		logs.Wait(t, "an expired request could not be read", nil)
	}

	// What is not a lapsed question of a box request, with text that the box takes.
	question := func(why string) *taskv1.Task {
		return &taskv1.Task{
			State: taskv1.State_STATE_CANCELLED, ExpiresAt: timestamppb.Now(),
			Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Explanation: why}}},
		}
	}
	asking := func(origin, wish string) *taskv1.Task {
		input, err := anypb.New(&proposalv1.ProposeRequest{Wish: wish})
		if err != nil {
			t.Fatal(err)
		}
		made := proto.CloneOf(root)
		made.Origin, made.Input = &taskv1.Origin{Kind: origin}, input
		return made
	}
	for what, held := range map[string][2]*taskv1.Task{
		"cancelled by another task":         {asking("box", "ring"), {State: taskv1.State_STATE_CANCELLED}},
		"a question cancelled before time":  {asking("box", "ring"), question("not wanted")},
		"not from the box":                  {asking("cli", "ring"), question(task.Lapsed)},
		"without text":                      {asking("box", ""), question(task.Lapsed)},
		"with more text than the box takes": {asking("box", strings.Repeat("a", 4001)), question(task.Lapsed)},
	} {
		stored := storedTasks{held: map[string]*taskv1.Task{original: held[0], "made-up-cause": held[1]}}
		handler := propose.WishHandler(stored, wishedAt, (&servertest.Logs{}).Logger())
		if status, _, said := send(t, handler, "same-origin", againForm(original).Encode()); status != http.StatusConflict {
			t.Errorf("%s: got %d: %s", what, status, said)
		}
	}
}
