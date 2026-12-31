//go:build integration

package cli_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/cli"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/drift"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/drifttest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/work"
)

const limit = 30 * time.Second

var newest = drifttest.Commit("a")

// terminal is where one test types commands.
type terminal struct {
	t      *testing.T
	cli    cli.CLI
	out    *bytes.Buffer
	server *servertest.Server
}

// open returns a terminal connected to a server that has no workers.
func open(t *testing.T) *terminal {
	t.Helper()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), map[string]string{config.HumanContracts: drift.Choose.Name, config.MonthlyBudget: "100"})
	github := drifttest.New(t, map[string]drifttest.Files{
		"dave/record@" + newest: {"projects.md": "# Future designs\n\n- planes: fold paper\n"},
		"dave/planes@" + newest: {"plane.py": "", "test_plane.py": ""},
	})
	github.Newest = map[string]string{"dave/record": newest, "dave/planes": newest, "dave/broken": "not a commit"}
	out := &bytes.Buffer{}
	return &terminal{t: t, out: out, server: server, cli: cli.CLI{
		Command: "scripts/denden", MaxCap: cli.MaxCap,
		Tasks: server.Tasks, Knowledge: server.Knowledge, Views: server.Views, Plans: server.Plans, GitHub: github.GitHub, Person: "dave", Out: out,
		Now: func() time.Time { return time.Date(2026, 12, 27, 15, 4, 5, 0, time.UTC) },
	}}
}

// work starts a worker.
func (c *terminal) work(implementations ...work.Implementation) {
	worker := work.NewWorker("worker", c.server.Tasks, c.server.Logs.Logger(), implementations...)
	worker.Poll = 5 * time.Millisecond
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()
	c.t.Cleanup(func() { stop(); <-done })
}

func (c *terminal) try(command string, args ...string) (string, error) {
	c.out.Reset()
	err := c.cli.Run(c.t.Context(), command, args)
	return c.out.String(), err
}

// run runs a command that must succeed.
func (c *terminal) run(command string, args ...string) string {
	c.t.Helper()
	out, err := c.try(command, args...)
	if err != nil {
		c.t.Fatalf("%s %q: %v", command, args, err)
	}
	return out
}

var started = regexp.MustCompile(`^started (drift-20261227-150405-[a-z2-7]{4})\n$`)

// drift starts a check and returns its ID.
func (c *terminal) drift(args ...string) string {
	c.t.Helper()
	out := c.run("drift", args...)
	found := started.FindStringSubmatch(out)
	if found == nil {
		c.t.Fatalf("drift said %q", out)
	}
	return found[1]
}

// until repeats a command until its output matches a pattern.
func (c *terminal) until(pattern, command string, args ...string) string {
	c.t.Helper()
	var out string
	eventually.Within(c.t, limit, fmt.Sprintf("%s to match %s", command, pattern), func() error {
		if out = c.run(command, args...); !regexp.MustCompile(pattern).MatchString(out) {
			return errors.New(out)
		}
		return nil
	})
	return out
}

func expect(t *testing.T, got string, lines ...string) {
	t.Helper()
	for _, line := range lines {
		if !regexp.MustCompile(line).MatchString(got) {
			t.Errorf("nothing matches %s in:\n%s", line, got)
		}
	}
}

const clock = `\d{4}-\d\d-\d\d \d\d:\d\d:\d\d`

func TestAPersonChecksDriftFromStartToEnd(t *testing.T) {
	t.Parallel()
	c := open(t)

	root := c.drift("dave/record", "dave/planes@"+newest)
	stored, err := c.server.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: root}))
	if err != nil {
		t.Fatal(err)
	}
	if got := stored.Msg.Task.Origin; got.GetKind() != "cli" || got.GetLink() != "" {
		t.Errorf("got origin {%v}", got)
	}
	expect(t, c.run("tasks"), `^TASK +STATE +CONTRACT +SUBMITTED\n`+root+` +ready +CheckDrift +`+clock+`\n$`)
	expect(t, c.run("task", root), root+` +ready +- +0 +\$0\.0000\n`, `Counted against the cap: \$0\.0000 of \$0\.0000\.`)
	if got := c.run("questions"); got != "nothing waits for you\n" {
		t.Errorf("questions said %q", got)
	}

	c.work(append(drift.Implementations(c.cli.GitHub, c.server.Knowledge), drift.ByRules().Directly()...)...)
	asked := c.until("choose asks", "questions")
	expect(t, asked, root+`/choose asks for Choose:`, `1\. dave/planes\n +claim: - planes: fold paper \(projects\.md, line 3, under "Future designs"\)\n +fact:  The project exists`, `answer with a Choice: \{"accepted": list of int32\}`)
	// The planner may still be adding the report. The history names it too.
	expect(t, c.until(`(?m)^ *`+root+`/report +blocked`, "task", root), `(?m)^ *`+root+`/choose +waiting for a person`)

	if got := c.run("answer", root+"/choose", `{"accepted": [1]}`); got != "answered "+root+"/choose\n" {
		t.Errorf("answer said %q", got)
	}
	done := c.until("# Status Drift", "task", root)
	expect(t, done,
		root+` +succeeded +plan +1 `, root+`/choose +succeeded +person +1 `, `History:\n +`+clock+` +`+root,
		`Value:\n# Status Drift\n\n## dave/planes`)
	// A task below the root lists only its own attempts. A person has no commit.
	expect(t, c.run("task", root+"/choose"), `Attempts:\nTASK +ATTEMPT +IMPLEMENTATION +COMMIT +MODELS +TOKENS\n`+root+`/choose +1 +person 1 +- +- +-\n\n`)

	expect(t, c.run("items"), `ITEM +VERSION +TYPE\nclaims/dave/record +1 +Claims\nfacts/dave/planes +1 +Facts\n`)
	if got := c.run("items", "facts/"); strings.Contains(got, "claims/") {
		t.Errorf("items with a prefix said %q", got)
	}
	for _, args := range [][]string{{"facts/dave/planes"}, {"facts/dave/planes", "1"}} {
		expect(t, c.run("item", args...), `^facts/dave/planes, version 1\nfrom https://github\.com/dave/planes at `+newest, `"testFiles": +1`)
	}

	expect(t, c.run("views", drift.ExtractFacts.Name), `VIEW +STORED +BY +RETIRED\n\d+ +`+clock+` +archive +\n`)
	id := regexp.MustCompile(`\n(\d+)`).FindStringSubmatch(c.run("views", drift.ExtractFacts.Name))[1]
	if got := c.run("retire", id, "doubted"); got != "retired view "+id+"\n" {
		t.Errorf("retire said %q", got)
	}
	expect(t, c.run("views", drift.ExtractFacts.Name), `archive +doubted`)
}

func TestReusedWorkNamesItsView(t *testing.T) {
	t.Parallel()
	c := open(t)
	c.work(drift.Implementations(c.cli.GitHub, c.server.Knowledge)...)
	facts := &driftv1.ExtractFactsRequest{Repository: drifttest.At("dave/planes", newest)}
	for _, key := range []string{"first", "second"} {
		if _, err := work.Submit(t.Context(), work.Client{Tasks: c.server.Tasks}, key, drift.ExtractFacts, facts); err != nil {
			t.Fatal(err)
		}
		c.until("Value:", "task", key)
	}
	expect(t, c.run("task", "second"), `second +succeeded +view \d+ +0 `)
}

func TestTasksExplainWhyTheyStopped(t *testing.T) {
	t.Parallel()
	c := open(t)
	submit := func(key string, input *driftv1.CompareRequest) {
		t.Helper()
		if _, err := work.Submit(t.Context(), work.Client{Tasks: c.server.Tasks, CapMicrodollars: 1_000_000}, key, drift.Compare, input); err != nil {
			t.Fatal(err)
		}
	}
	about := func(text string) *driftv1.CompareRequest {
		return &driftv1.CompareRequest{Claims: &driftv1.Claims{Claims: []*driftv1.Claim{{Text: text}}}}
	}
	submit("unwanted", about("unwanted"))
	if got := c.run("cancel", "unwanted", "changed my mind"); got != "unwanted is cancelled\n" {
		t.Errorf("cancel said %q", got)
	}
	expect(t, c.run("task", "unwanted"), `unwanted +cancelled`, `changed my mind`)

	c.work(work.Implement(drift.Compare, "moody", "v1",
		func(_ context.Context, _ *work.Task, in *driftv1.CompareRequest) (work.Result[*driftv1.Findings], error) {
			if in.Claims.Claims[0].Text == "later" {
				return work.Result[*driftv1.Findings]{}, &work.Postponement{Delay: time.Hour, WaitingFor: "better weather"}
			}
			return work.Result[*driftv1.Findings]{}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no idea"}
		}).Costing(20_000))
	submit("later", about("later"))
	submit("never", about("never"))
	expect(t, c.until("later  waiting for", "task", "later"), `later +waiting for better weather`)
	expect(t, c.until("Failed", "task", "never"), `never +failed +moody +1 +\$0\.0000 and \$0\.0200 set aside, real cost unknown`, `Failed: no idea`, `Counted against the cap: \$0\.0200 of \$1\.0000`)
}

// What a repository says is shown, but it cannot take over the screen.
func TestTextFromStrangersStaysInItsPlace(t *testing.T) {
	t.Parallel()
	c := open(t)
	claim := &driftv1.Claim{Project: "dave/planes", Text: "fold\n2. dave/fake"}
	for key, findings := range map[string]*driftv1.Findings{
		"none": {},
		"some": {Findings: []*driftv1.Finding{{Project: claim.Project, Claim: claim, Contradiction: "\x1b[2Jgone\u202e\n3. dave/fake\r"}}},
	} {
		if _, err := work.Submit(t.Context(), work.Client{Tasks: c.server.Tasks}, key, drift.Choose, &driftv1.ChooseRequest{Findings: findings}); err != nil {
			t.Fatal(err)
		}
	}
	got := c.run("questions")
	expect(t, got, `none asks for Choose:\nNothing was found, so there is nothing to accept\.`,
		`1\. dave/planes\n   claim: fold 2\. dave/fake \(, line 0, under ""\)\n   fact:  \[2Jgone 3\. dave/fake\nAccept`)
	if strings.ContainsAny(got, "\x1b\r\u202e") {
		t.Errorf("control characters reached the terminal: %q", got)
	}
}

func TestMistakesAreExplained(t *testing.T) {
	t.Parallel()
	c := open(t)
	root := c.drift("dave/record", "dave/planes")
	if other := c.drift("dave/record", "dave/planes"); other == root {
		t.Errorf("two checks that started in the same second are both called %s", root)
	}
	for _, test := range []struct {
		command string
		want    string
	}{
		{"drift one two", `"one" is not a repository`},
		{"drift dave/record@main dave/planes", `is not a repository`},
		{"drift dave/record dave/missing", "find the newest commit of dave/missing: GitHub answered 404"},
		{"drift dave/record dave/broken", "find the newest commit of dave/broken"},
		{"task nothing", "not_found"},
		{"task " + root + "/nothing", `there is no task`},
		{"answer nothing {}", "not_found"},
		{"answer " + root + " {", "read the answer"},
		{"answer " + root + " {}", "not waiting for a person"},
		{"cancel nothing why", "not_found"},
		{"item nothing", "not_found"},
		{"item nothing one", cli.ErrUsage.Error()},
		{"views nothing/", ""},
		{"retire 7 why", "not_found"},
		{"retire seven why", cli.ErrUsage.Error()},
		{"drift -cap lots dave/record dave/planes", cli.ErrUsage.Error()},
		{"drift -cap -1 dave/record dave/planes", "the cap must be from 0 to 1000 dollars"},
		{"drift -cap 2000 dave/record dave/planes", "the cap must be from 0 to 1000 dollars"},
		{"drift dave/record dave/.github", "is not a repository"},
		{"drift dave/record", cli.ErrUsage.Error()},
		{"change dave/planes", cli.ErrUsage.Error()},
		{"change -cap 5 -rounds -1 dave/planes fold", cli.ErrUsage.Error()},
		{"change dave/planes fold", "say with -cap how many dollars"},
		{"change -cap -1 dave/planes fold", "the cap must be from 0 to 1000 dollars"},
		{"change -cap 5 dave/missing fold", "find the newest commit of dave/missing: GitHub answered 404"},
		// A wrong flag is refused before anything is looked up.
		{"drift -cap 2000 dave/record dave/missing", "the cap must be from 0 to 1000 dollars"},
		{"change -cap 2000 dave/missing fold", "the cap must be from 0 to 1000 dollars"},
		{"change -cap 5 -rounds 8 dave/missing fold", "a change can have at most 6 rounds"},
		{"tasks please", cli.ErrUsage.Error()},
		{"nonsense", cli.ErrUsage.Error()},
	} {
		words := strings.Fields(test.command)
		out, err := c.try(words[0], words[1:]...)
		if test.want == "" && err == nil {
			continue
		}
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s said %q and gave the error %v, want %q", test.command, out, err, test.want)
		}
	}
}

func TestDriftReportsThatGitHubDoesNotAnswer(t *testing.T) {
	t.Parallel()
	c := open(t)
	c.cli.GitHub.API = "http://127.0.0.1:1"
	if _, err := c.try("drift", "dave/record", "dave/planes"); err == nil || !strings.Contains(err.Error(), "find the newest commit of dave/record") {
		t.Errorf("error = %v, want it to name what was asked", err)
	}
}

func TestAPersonAsksForAChange(t *testing.T) {
	t.Parallel()
	c := open(t)
	c.work(develop.Implementations(develop.Lessons{})...)
	c.cli.Tasks = &forgetful{TaskServiceClient: c.server.Tasks}
	ask := []string{"-cap", "5", "-rounds", "2", "-no-review", "-may-change", "a_test.go", "-may-change", "bob's test.go", "-key", "fold"}

	_, err := c.try("change", append(ask, "dave/planes", "fold it better")...)
	advice := "\nscripts/denden change -key 'fold' -cap '5' -rounds '2' -may-change 'a_test.go' -may-change 'bob'\\''s test.go'" +
		" -no-review 'dave/planes@" + newest + "' <the same text>"
	if err == nil || !strings.HasSuffix(err.Error(), advice) {
		t.Errorf("the error is %v, want it to end with %q", err, advice)
	}
	if out := c.run("change", append(ask, "dave/planes@"+newest, "fold it better")...); out != "started fold\n" {
		t.Errorf("change said %q", out)
	}
	c.until("fold/write", "task", "fold")
	response, err := c.server.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "fold"}))
	if err != nil {
		t.Fatal(err)
	}
	got := &changev1.DevelopChangeRequest{}
	if err := response.Msg.Task.CompleteInput.UnmarshalTo(got); err != nil {
		t.Fatal(err)
	}
	want := &changev1.DevelopChangeRequest{MaxRounds: 2, WithoutReview: true, Request: &changev1.ChangeRequest{
		Repository: &changev1.Repository{Name: "dave/planes", Commit: newest}, Text: "fold it better", MayChange: []string{"a_test.go", "bob's test.go"},
	}}
	if !proto.Equal(got, want) {
		t.Errorf("the request is %v, want %v", got, want)
	}
}

// newer is a server that knows a contract which this program does not.
type newer struct {
	taskv1connect.TaskServiceClient
}

var strange = &taskv1.Task{
	Id: "odd", Contract: "denden.future.v9.Service.Foresee", CompleteInput: &anypb.Any{TypeUrl: "type.googleapis.com/denden.future.v9.Orb"},
}

func (newer) List(context.Context, *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	return connect.NewResponse(&taskv1.ListResponse{Tasks: []*taskv1.Task{strange}}), nil
}

func (newer) Get(context.Context, *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	return connect.NewResponse(&taskv1.GetResponse{Task: strange}), nil
}

func (newer) History(context.Context, *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("no history"))
}

// elsewhere is a server that lacks the version of a question's contract.
type elsewhere struct {
	taskv1connect.TaskServiceClient
}

func (elsewhere) List(context.Context, *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	stalled := proto.CloneOf(strange)
	stalled.Stalled, stalled.ContractVersion = true, 9
	return connect.NewResponse(&taskv1.ListResponse{Tasks: []*taskv1.Task{stalled}}), nil
}

func TestAQuestionThatThisServerCannotSettleSaysSo(t *testing.T) {
	t.Parallel()
	c := &terminal{t: t, out: &bytes.Buffer{}}
	c.cli = cli.CLI{Tasks: elsewhere{}, Out: c.out}
	got := c.run("questions")
	if strings.Contains(got, "answer with") || !strings.Contains(got, "only a server with version 9 of its contract accepts an answer") {
		t.Errorf("questions said %q", got)
	}
}

func TestANewerServerIsDescribedAsFarAsPossible(t *testing.T) {
	t.Parallel()
	c := &terminal{t: t, out: &bytes.Buffer{}}
	c.cli = cli.CLI{Tasks: newer{}, Out: c.out}
	expect(t, c.run("questions"), "odd asks for Foresee:\na denden.future.v9.Orb, which this program does not know\nanswer with a value that this program does not know")
	if _, err := c.try("answer", "odd", "{}"); err == nil || !strings.Contains(err.Error(), "denden.future.v9.Service.Foresee") {
		t.Errorf("answer = %v, want it to name the contract", err)
	}
	if _, err := c.try("task", "odd"); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("task without a history = %v, want unavailable", err)
	}
}

func TestEveryCommandReportsAServerThatDoesNotAnswer(t *testing.T) {
	t.Parallel()
	c := open(t)
	c.server.Stop()
	for _, command := range []string{
		"drift dave/record dave/planes", "tasks", "task a", "questions", "answer a {}", "cancel a why", "items", "item a", "views a", "retire 1 why",
	} {
		words := strings.Fields(command)
		if out, err := c.try(words[0], words[1:]...); connect.CodeOf(err) != connect.CodeUnavailable {
			t.Errorf("%s said %q and gave the error %v, want unavailable", command, out, err)
		}
	}
}

// forgetful loses the answer to the first submission.
type forgetful struct {
	taskv1connect.TaskServiceClient
	lost bool
}

func (f *forgetful) Submit(ctx context.Context, request *connect.Request[taskv1.SubmitRequest]) (*connect.Response[taskv1.SubmitResponse], error) {
	response, err := f.TaskServiceClient.Submit(ctx, request)
	if err == nil && !f.lost {
		f.lost = true
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("connection lost"))
	}
	return response, err
}

func TestALostAnswerDoesNotStartASecondCheck(t *testing.T) {
	t.Parallel()
	c := open(t)
	c.cli.Tasks = &forgetful{TaskServiceClient: c.server.Tasks}
	_, err := c.try("drift", "-cap", "0.5", "dave/record", "dave/planes")
	if err == nil || !strings.Contains(err.Error(), "connection lost") {
		t.Fatalf("drift = %v, want the lost connection", err)
	}
	advice := strings.Fields(err.Error()[strings.LastIndex(err.Error(), "\n")+1:])
	if len(advice) < 2 || advice[0] != "scripts/denden" || advice[1] != "drift" {
		t.Fatalf("the advice is %q, want a command to run", advice)
	}
	c.cli.GitHub = drift.GitHub{} // The commits are in the command, so nobody needs to look them up.
	root := c.drift(advice[2:]...)
	if got := c.run("tasks"); strings.Count(got, "CheckDrift") != 1 || !strings.Contains(got, root) {
		t.Errorf("tasks said %q, want only %s", got, root)
	}

	// Trying again cannot help if the server refused the request.
	for key, want := range map[string]string{root: "asks for something else", "": "invalid_argument", "Bad Key": "invalid_argument"} {
		_, err := c.try("drift", "-key", key, "dave/record@"+newest, "dave/planes@"+newest)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "try again") {
			t.Errorf("drift with the key %q = %v, want only %q", key, err, want)
		}
	}
}

func TestKnownAndUnknownCostsAreShownApart(t *testing.T) {
	t.Parallel()
	c := open(t)
	var attempts atomic.Int32
	c.work(work.Implement(drift.Compare, "wasteful", "v1",
		func(ctx context.Context, t *work.Task, _ *driftv1.CompareRequest) (work.Result[*driftv1.Findings], error) {
			if attempts.Add(1) == 1 {
				t.AnsweredBy("claude-test-1", "haiku")
				return work.Result[*driftv1.Findings]{}, errors.Join(t.ReportUsage(ctx, &taskv1.Usage{Microdollars: 10_000}), errors.New("try again"))
			}
			return work.Return(&driftv1.Findings{})
		}).Costing(20_000))
	client := work.Client{Tasks: c.server.Tasks, CapMicrodollars: 1_000_000}
	if _, err := work.Submit(t.Context(), client, "costly", drift.Compare, &driftv1.CompareRequest{}); err != nil {
		t.Fatal(err)
	}
	expect(t, c.until("Value:", "task", "costly"), `costly +succeeded +wasteful +2 +\$0\.0100 and \$0\.0200 set aside, real cost unknown`,
		`Attempts:\nTASK +ATTEMPT +IMPLEMENTATION +COMMIT +MODELS +TOKENS\ncostly +1 +wasteful v1 +not known +claude-test-1, haiku +not reported\ncostly +2 +wasteful v1 +not known +- +-\n`)
}

func TestPlansAreShownAlsoBeforeTheyAreRead(t *testing.T) {
	t.Parallel()
	c := open(t)
	_, err := c.server.Plans.ReportReading(t.Context(), connect.NewRequest(&planv1.ReportReadingRequest{Reading: &planv1.Reading{
		Plan: "codex-plan", ReadAt: timestamppb.Now(), StopPercent: 80, Windows: []*planv1.Window{{Name: "weekly", UsedPercent: 61}},
	}}))
	if err != nil {
		t.Fatal(err)
	}

	got, err := c.try("plans")

	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"claude-plan  -       not known  -", "codex-plan   weekly  61%        80%"} {
		if !strings.Contains(got, want) {
			t.Errorf("plans said\n%s\nwant %q", got, want)
		}
	}
	if _, err := c.try("plans", "all"); !errors.Is(err, cli.ErrUsage) {
		t.Errorf("plans all gave %v", err)
	}
}

// unread is a server that cannot say how full the plans are.
type unread struct {
	planv1connect.PlanServiceClient
}

func (unread) ListReadings(context.Context, *connect.Request[planv1.ListReadingsRequest]) (*connect.Response[planv1.ListReadingsResponse], error) {
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("storage is unavailable"))
}

func TestPlansThatCannotBeReadSaySo(t *testing.T) {
	t.Parallel()
	person := cli.CLI{Plans: unread{}, Out: &bytes.Buffer{}}
	if err := person.Run(t.Context(), "plans", nil); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("error = %v", err)
	}
}
