// Package app is the denden command line. It lives outside main so that tests
// can run whole commands in-process.
package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/davecarr1024/denden"
	// The server can check only values and contracts whose types it was built
	// with.
	_ "github.com/davecarr1024/denden/gen/denden/change/v1"
	_ "github.com/davecarr1024/denden/gen/denden/drift/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
	"github.com/davecarr1024/denden/internal/approval"
	"github.com/davecarr1024/denden/internal/ask"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/claude"
	"github.com/davecarr1024/denden/internal/cli"
	"github.com/davecarr1024/denden/internal/codex"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/drift"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/heartbeat"
	"github.com/davecarr1024/denden/internal/httpserver"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/knowledge"
	"github.com/davecarr1024/denden/internal/measure"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/postgres"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/publish/credential"
	"github.com/davecarr1024/denden/internal/push"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/runas"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/stop"
	"github.com/davecarr1024/denden/internal/strictjson"
	"github.com/davecarr1024/denden/internal/trouble"
	"github.com/davecarr1024/denden/internal/upkeep"
	"github.com/davecarr1024/denden/internal/view"
	"github.com/davecarr1024/denden/internal/work"
)

const usage = `usage: denden <command>

commands:
  serve        run the service
  work         fulfil tasks for a server
  publisher    publish changes to GitHub and have them checked, for a server
  publisher-check
               try a publisher's key, without changing anything
  migrate      bring the database schema up to date
  healthcheck  ask the local service whether it is ready
  preflight    check that this version can go on with every stored task
  sizes        say how much the records of tasks hold, for scripts/den.sh
  stop         let no work start, on Den's own machine
  start        let work start again after a stop, on Den's own machine
  version      print the commit this program was built from
  knowledge-copy DIRECTORY
               copy all that Knowledge holds into a directory, or add what is new
  knowledge-restore DIRECTORY
               fill an empty Knowledge from such a copy
  knowledge-check DIRECTORY
               tell whether such a copy is whole
  knowledge-sent OUTCOME
               note how sending a copy away went, for scripts/den.sh

commands for people:
` + cli.Usage

const (
	// maxShortAnswer caps a Claude draft, judgment, search for simplifications or search
	// for defects under the invariant, in
	// millionths of a dollar. Each is one answer without tools; a patch may cost more.
	maxShortAnswer = 1_000_000
	// maxPlanning is the same for choosing what comes next. The documents of the plan
	// alone cost Claude's stronger model 0.60 dollars, and half of this is what an answer
	// is given.
	maxPlanning        = 2_000_000
	healthcheckTimeout = 3 * time.Second
	// requestTimeout is how long a worker waits for a server's answer.
	requestTimeout = 10 * time.Second
	// maxRequestBytes bounds what a caller can make the server hold in memory.
	maxRequestBytes = 4 << 20
	// writeGrace is how long a worker that was told to stop goes on with a patch,
	// which was paid for. An edit may take 30 minutes, and needs a workspace
	// first. compose.yaml waits a little longer.
	writeGrace = 35 * time.Minute
	// reviewGrace is the same for a review, of which one question may take 10
	// minutes. compose.yaml waits a little longer.
	reviewGrace = 11 * time.Minute
	// claudeStop is where Denden stops asking Claude: only when the plan itself
	// refuses, because it is for Denden alone.
	claudeStop = 100
	// keptForOpinions is how many points below Codex's ceiling, in its week, its
	// search for defects that another plan may take stops.
	keptForOpinions = 2
	// readingPause is how often a reviewer reads how full its plan is.
	readingPause = 15 * time.Minute
	// expiryInterval is how often a server looks for workers that went silent.
	expiryInterval = time.Second
	// alertInterval is how often a server looks for alerts to send.
	alertInterval = 10 * time.Second
	// lookInterval is how often a server looks for states that are wrong.
	lookInterval = time.Minute
	// checkWait is how long a publisher leaves a running check.
	checkWait = 30 * time.Second
	// askWait is how often a publisher looks for requests on GitHub.
	askWait = 30 * time.Second
)

// Run executes one command and returns its exit code: 0 for success, 1 for
// failure, and 2 for a command it does not know. Services write their logs to
// out as JSON. Commands for people write what they found to out, and which server
// they asked to notes. The work command can fulfil the given implementations besides
// its own.
func Run(ctx context.Context, args []string, getenv func(string) string, out, notes io.Writer, implementations ...work.Implementation) int {
	commands := map[string]func(context.Context, func(string) string, *slog.Logger) error{
		"serve": serve,
		"work": func(ctx context.Context, getenv func(string) string, log *slog.Logger) error {
			return fulfil(ctx, getenv, log, implementations)
		},
		"publisher":       publisher,
		"publisher-check": publisherCheck,
		"migrate":         migrate,
		"healthcheck":     healthcheck,
		"preflight":       preflight,
		"sizes": func(ctx context.Context, getenv func(string) string, _ *slog.Logger) error {
			return taskSizes(ctx, getenv, out)
		},
		"start": startAgain,
		"stop":  stopHere,
	}
	// It reads no settings, so it works where nothing is set up.
	if len(args) == 1 && args[0] == "version" {
		_, _ = fmt.Fprintln(out, build.Commit())
		return 0
	}
	if len(args) > 0 && cli.Has(args[0]) {
		return runForPerson(ctx, args[0], args[1:], getenv, out, notes)
	}
	if len(args) == 2 && aboutKnowledge[args[0]] != nil {
		do, about := aboutKnowledge[args[0]], args[1]
		commands[args[0]] = func(ctx context.Context, getenv func(string) string, log *slog.Logger) error {
			return withKnowledge(ctx, getenv, log, do, about)
		}
		args = args[:1]
	}
	if len(args) != 1 || commands[args[0]] == nil {
		_, _ = io.WriteString(out, usage)
		return 2
	}
	level := slog.LevelInfo
	if getenv(config.LogAll) != "" {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewJSONHandler(out, &slog.HandlerOptions{Level: level})).With("command", args[0])
	if err := commands[args[0]](ctx, getenv, log); err != nil {
		log.ErrorContext(ctx, "failed", "error", err)
		return 1
	}
	return 0
}

// runForPerson runs a command that talks to a server, and explains its failure
// in plain text.
func runForPerson(ctx context.Context, name string, args []string, getenv func(string) string, out, notes io.Writer) int {
	cfg, err := config.LoadClient(getenv)
	// said is where a failure is explained. The output of watch-cancel is kept in
	// the log of a watch, which holds only JSON lines.
	said := out
	if name == "watch-cancel" {
		said = notes
	}
	if err == nil {
		// The output of a watch is kept as a log, which is to hold no server address,
		// also if both streams go there.
		if name != "watch" && name != "watch-cancel" {
			_, _ = fmt.Fprintf(notes, "using %s\n", cfg.Address())
		}
		client := &http.Client{Timeout: requestTimeout, Transport: authority.As(cfg.Person, http.DefaultTransport)}
		err = cli.CLI{
			Tasks:     taskv1connect.NewTaskServiceClient(client, cfg.ServerURL),
			Knowledge: knowledgev1connect.NewKnowledgeServiceClient(client, cfg.ServerURL),
			Views:     viewv1connect.NewViewServiceClient(client, cfg.ServerURL),
			Plans:     planv1connect.NewPlanServiceClient(client, cfg.ServerURL),
			GitHub:    drift.PublicGitHub(), Person: cfg.Person, Command: cfg.Command, MaxCap: cli.MaxCap, Out: out, Now: time.Now,
		}.Run(ctx, name, args)
	}
	switch {
	case errors.Is(err, cli.ErrUsage):
		_, _ = io.WriteString(said, usage)
		return 2
	case err != nil:
		_, _ = fmt.Fprintf(said, "denden: %v\n", err)
		return 1
	}
	return 0
}

func serve(ctx context.Context, getenv func(string) string, log *slog.Logger) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	// Otherwise a setting that was forgotten would make every worker a person.
	if cfg.PublicName != "" && cfg.PeopleAddr == "" {
		return fmt.Errorf("with %s, set %s to an address that no worker reaches", config.PublicName, config.PeopleAddr)
	}
	secret, err := config.LoadWorkerSecret(getenv)
	if err != nil {
		return err
	}
	// Knowledge has connections of its own. If it hangs, it uses up only those, and
	// everything else goes on.
	var pools [2]*pgxpool.Pool
	for i := range pools {
		if pools[i], err = postgres.Open(ctx, cfg.DatabaseURL); err != nil {
			return err
		}
		defer pools[i].Close()
	}
	pool, ofKnowledge := pools[0], pools[1]

	for _, name := range cfg.HumanContracts {
		if _, err := contract.Find(name); err != nil {
			return fmt.Errorf("read %s: %w", config.HumanContracts, err)
		}
	}
	writers := []string{"claude-plan"}
	disabled := []string{codex.PlanName}
	if cfg.RouteWrites {
		writers = append(writers, codex.PlanName)
		disabled = nil
	}
	routes := map[string][]string{
		develop.WriteChange.Name: writers, develop.FixChange.Name: writers, propose.DraftProposal.Name: writers, propose.ChooseParts.Name: writers,
		planning.PickNext.Name: writers, planning.WordChange.Name: writers, upkeep.JudgeAlignment.Name: writers,
		upkeep.JudgePiece.Name: writers,
		// The owner is not kept waiting for one plan. Any model may explain a change.
		judge.ExplainChange.Name: writers,
	}
	var standIns []string
	if cfg.RouteWrites {
		// Claude does this, and Codex only while Claude's plan is used up. Otherwise
		// whoever reviews does it too, so that a review never lacks a reviewer.
		routes[review.FindSimplifications.Name] = writers
		// Codex's first, the other way round. Unrouted, only its offer counts, and it is
		// not turned off with its writing.
		routes[review.AvailableProjectDefects.Name] = []string{codex.PlanName, "claude-plan"}
		standIns = []string{review.FindSimplifications.Name, review.AvailableProjectDefects.Name}
	}
	tasks := scheduler.NewService(pool, log, scheduler.Options{
		Disabled: disabled,
		// A comparison and its judge are left out: rules do them for nothing.
		Paid: []string{
			develop.WriteChange.Name, develop.FixChange.Name, review.SecondOpinion.Name, review.FindDefects.Name,
			review.FindSimplifications.Name, review.FindProjectDefects.Name, propose.DraftProposal.Name, propose.ChooseParts.Name, review.AvailableOpinion.Name,
			judge.JudgeChange.Name, judge.ExplainChange.Name, review.AvailableProjectDefects.Name,
			planning.PickNext.Name, planning.WordChange.Name, upkeep.JudgeAlignment.Name, upkeep.JudgePiece.Name,
		},
		Routes:        routes,
		StandIns:      standIns,
		Spares:        develop.Sparable,
		MonthlyBudget: cfg.MonthlyBudget,
		Lease:         cfg.Lease,
		Human:         func(name string) bool { return slices.Contains(cfg.HumanContracts, name) },
	})

	acts := authority.Acts{Pool: pool, Log: log, Updating: tasks.Updating}
	server := httpserver.New(log, func(ctx context.Context) error { return postgres.Ready(ctx, pool) })
	server.Names = cfg.ServerNames
	ofPlans := plans.NewService(pool, log)
	workers := authority.Workers{Secret: secret, Kinds: kinds, Tasks: tasks}
	stoppingNow := func(ctx context.Context) (bool, time.Time, error) {
		now, err := tasks.Stopping(ctx)
		return now.Stopped, now.At, err
	}
	holding := pages.API{Tasks: tasks, Plans: ofPlans, Holdings: tasks.Holdings, Stopping: stoppingNow}
	measures := measure.New(build.Commit(), workers.KindOf(), measure.Sources{
		Plans:  knownPlans(),
		Counts: tasks.Counts, Seen: tasks.SeenOffers, Readings: ofPlans.Latest,
		Held:  func(ctx context.Context) (plans.Held, error) { return pages.HeldBack(ctx, holding) },
		Size:  func(ctx context.Context) (int64, error) { return postgres.Size(ctx, pool) },
		Pools: map[string]*pgxpool.Pool{"general": pool, "knowledge": ofKnowledge},
	}, log)
	server.Answered = measures.Request
	server.Handle("GET "+measure.Path, measures.Handler())
	// Compressing a small answer, such as that there is no work, costs more than it
	// saves, and workers ask often.
	options := connect.WithHandlerOptions(connect.WithReadMaxBytes(maxRequestBytes), connect.WithCompressMinBytes(1024), strictjson.Handler(), measures.Calls(), authority.Require(workers, acts.Record))
	items, views := knowledge.NewService(ofKnowledge, log), view.NewService(pool, log)
	// Whoever may only read gets these without what somebody wrote, by a call or on a page.
	shown := pages.API{Tasks: authority.ReadTasks{TaskServiceClient: tasks}, Knowledge: authority.ReadKnowledge{KnowledgeServiceClient: items}, Views: authority.ReadViews{ViewServiceClient: views}}
	server.Handle(knowledgev1connect.NewKnowledgeServiceHandler(shown.Knowledge, options))
	server.Handle(viewv1connect.NewViewServiceHandler(shown.Views, options))
	server.Handle(taskv1connect.NewTaskServiceHandler(shown.Tasks, options))
	readings := authority.ReadPlans{PlanServiceClient: ofPlans}
	server.Handle(planv1connect.NewPlanServiceHandler(readings, options))
	// What people send while an update holds Den still comes back to them.
	held := func(h http.Handler, subject string) http.Handler {
		// Whoever may not act is refused before anything they sent is shown back.
		return authority.People(unlessUpdating(tasks.Updating, h), subject, acts.Record)
	}
	server.Handle("POST "+decision.Path, held(decision.Handler(tasks, log), "id"))
	server.Handle("POST "+propose.WishPath, held(propose.WishHandler(tasks, build.Commit(), log), "key"))
	alerts := push.New(pool, tasks, secret, log)
	noticing := trouble.New(pool, tasks, tasks.Stopped, log)
	noticing.Held, noticing.LetGoOn = tasks.Held, tasks.LetGoOn
	shown.Holdings, shown.Holding = tasks.Holdings, tasks.Holding
	// The handler records its own acts, each only if it changed something.
	server.Handle("POST "+stop.RequestPath, authority.People(unlessUpdating(tasks.Updating,
		stop.RequestHandler(tasks, acts.Record, log)), "", func(context.Context, authority.Act) {}))
	shown.Plans, shown.Trouble, shown.Updating = readings, authority.ReadTrouble(noticing.Report), tasks.Updating
	shown.Stopping = stoppingNow
	// The bar of a narrow window says on every page what needs the owner.
	shown.Needs = pages.Needs(shown.Tasks, shown.Trouble, shown.Holdings)
	acts.Needs = shown.Needs
	server.Handle("GET "+authority.ActsPath, acts)
	alerts.Troubles = noticing.ToTell
	noticing.Ask = propose.Asker(tasks, build.Commit())
	noticing.Commit = build.Commit()
	noticing.WentBack, noticing.Unproven = cfg.WentBack, cfg.Unproven
	noticing.NoRequests = build.Commit() == build.Unknown
	if cfg.PublicName != "" {
		noticing.StopPage = "https://" + cfg.PublicName + stop.Path
	}
	server.Handle("POST "+trouble.CardPath, held(noticing.CardHandler(), "key"))
	if cfg.Heartbeat != "" {
		// Den runs without a signal all the same: the watcher then says that it hears none.
		if signal, err := heartbeat.New(cfg.Heartbeat); err != nil {
			log.WarnContext(ctx, "no heartbeat", "error", err)
		} else {
			noticing.Alive = signal.Send
		}
	}
	// The copy on which an upgrade is tried has Den's subscriptions and secret, but
	// no public name. It must not alert anyone.
	if cfg.PublicName != "" {
		server.Handle(push.Path, held(alerts.Handler(), ""))
		// A test alert changes nothing, so it is not recorded.
		server.Handle(push.Path+"test", authority.People(alerts.Handler(), "", func(context.Context, authority.Act) {}))
	}
	// Apart from the pages, which Denden may change by itself.
	stopping := stop.Handler(tasks, owner(), onItsMachine(cfg), shown.Needs, log)
	server.Handle(stop.Path, stopping)
	server.Handle(stop.StatePath, stopping)
	server.Handle(stop.HeldPath, stopping)
	server.Handle("/", pages.Handler(shown, cfg.Command, cfg.Instance, log))

	listener, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	doors := []httpserver.Door{{Listener: listener}}
	// With a public name, Tailscale's proxy is in front and names who comes.
	mayAct := authority.Anyone
	if cfg.PublicName != "" {
		mayAct = authority.Only(cfg.People)
		if len(cfg.People) == 0 {
			log.WarnContext(ctx, "nobody may act on the pages, because "+config.People+" names no one")
		}
	}
	people := authority.Entrance(mayAct)
	if cfg.PeopleAddr == "" {
		doors[0].Through = people
	} else {
		entrance, err := listenAsOneOf(ctx, cfg.PeopleAddr)
		if err != nil {
			_ = listener.Close()
			return err
		}
		doors = append(doors, httpserver.Door{Listener: entrance, Through: people})
	}

	watching, stopWatching := context.WithCancel(ctx)
	var watch sync.WaitGroup
	watch.Go(func() { tasks.Watch(watching, expiryInterval) })
	if cfg.PublicName != "" {
		// Apart, so that a slow push service holds up nothing else.
		watch.Go(func() { alerts.Watch(watching, alertInterval) })
	}
	watch.Go(func() { noticing.Watch(watching, lookInterval) })
	defer watch.Wait()
	defer stopWatching()
	return server.Serve(ctx, doors...)
}

// listenAsOneOf listens on the one of a name's addresses that is this machine's own. Every
// copy of a server has the same name in a network of containers. An error does not hold the
// address, because somebody could have put another setting there, such as one with a password.
func listenAsOneOf(ctx context.Context, address string) (net.Listener, error) {
	refused := errors.New(config.PeopleAddr + " must be a name or address of this machine with a port that is free")
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, refused
	}
	found, _ := net.DefaultResolver.LookupHost(ctx, host)
	for _, each := range found {
		if listener, err := net.Listen("tcp", net.JoinHostPort(each, port)); err == nil {
			return listener, nil
		}
	}
	return nil, refused
}

func fulfil(ctx context.Context, getenv func(string) string, log *slog.Logger, implementations []work.Implementation) error {
	cfg, err := config.LoadWorker(getenv)
	if err != nil {
		return err
	}
	secret, err := config.LoadWorkerSecret(getenv)
	if err != nil {
		return err
	}
	// Before anything else is started, such as a model's program.
	if name := getenv(config.RunAs); name != "" {
		if err := runas.Become(name); err != nil {
			return err
		}
	} else if cfg.Write != "none" || cfg.Review != "none" || strings.HasPrefix(cfg.Compare, "claude") {
		log.WarnContext(ctx, "a model's program could read this worker's secret, because "+config.RunAs+" is not set")
	}
	client, asWorker := &http.Client{Timeout: requestTimeout}, authority.Show(secret)
	tasks := taskv1connect.NewTaskServiceClient(client, cfg.ServerURL, asWorker)
	var worker *work.Worker
	// watch keeps a reading fresh while the worker runs.
	watch := func(context.Context) {}
	readings := reporting{planv1connect.NewPlanServiceClient(client, cfg.ServerURL, asWorker), log}
	switch cfg.Write {
	case "claude":
		if cfg.Review != "none" {
			return fmt.Errorf("a worker that writes does nothing else, so %s cannot be set with %s", config.Review, config.Write)
		}
		// Apart from everything else, because its model reads hostile text.
		model := claudeCode(cfg)
		model.Report = readings.of(cfg.ClaudeQuota, claudeStop)
		drafts := model
		drafts.Budget = min(model.Budget, maxShortAnswer)
		// A judgment, also of what comes next, may need a stronger model than the writing, and is asked for seldom.
		judges := drafts
		judges.Model = cfg.JudgeModel
		picks, words := judges, drafts
		picks.Budget = min(model.Budget, maxPlanning)
		words.Budget = picks.Budget
		// A second opinion is a question of its own, which knows nothing of the writing.
		writer := develop.Writer{Editor: model, Login: model.Login(), Quota: cfg.ClaudeQuota, Generator: "buf"}
		worker = work.NewWorker(cfg.Name, tasks, log, append(registered(writer),
			propose.ChooseBy(drafts, cfg.ClaudeQuota), propose.DraftBy(drafts, cfg.ClaudeQuota), review.Second(model, cfg.ClaudeQuota), review.Available(model, cfg.ClaudeQuota),
			// A review asks for this search beside the one for defects, which stays with Codex.
			// With a price like Codex's it also fits a review's small cap.
			review.Simplifications(drafts, cfg.ClaudeQuota).Registered(),
			// One answer too, so that it fits the same cap.
			review.AvailableProject(drafts, cfg.ClaudeQuota).Registered(), judge.By(judges, cfg.ClaudeQuota),
			judge.ExplainedBy(judges, cfg.ClaudeQuota).Registered(),
			planning.Pick(picks, cfg.ClaudeQuota), planning.Word(words, cfg.ClaudeQuota), upkeep.Judge(picks, cfg.ClaudeQuota), upkeep.Weigh(picks, cfg.ClaudeQuota))...)
		worker.Slots, worker.Grace = 1, writeGrace
	case "none":
		if cfg.Review != "none" {
			// Apart too: it holds a login, and one login serves one task at a time.
			reviews, watching, err := reviewing(cfg, readings, log)
			if err != nil {
				return err
			}
			watch = watching
			worker = work.NewWorker(cfg.Name, tasks, log, reviews...)
			worker.Slots, worker.Grace = 1, reviewGrace
			break
		}
		compare, err := comparing(cfg, readings)
		if err != nil {
			return err
		}
		lessons := develop.Lessons{Items: knowledgev1connect.NewKnowledgeServiceClient(client, cfg.ServerURL, asWorker)}
		worker = work.NewWorker(cfg.Name, tasks, log, slices.Concat(implementations, compare, develop.Implementations(lessons), []work.Implementation{planning.Choose(), upkeep.Review(), upkeep.Check()},
			drift.Implementations(drift.PublicGitHub(), knowledgev1connect.NewKnowledgeServiceClient(client, cfg.ServerURL, asWorker)))...)
	default:
		return fmt.Errorf("%s must be claude or none, not %q", config.Write, cfg.Write)
	}
	log.InfoContext(ctx, "working", "worker", cfg.Name, "server", cfg.Address(), "commit", build.Commit())
	var watched sync.WaitGroup
	watched.Go(func() { watch(ctx) })
	defer watched.Wait()
	worker.Run(ctx)
	log.InfoContext(ctx, "stopped")
	return nil
}

// publisher is a worker of its own, so that only it holds the key that can
// write to GitHub. It also takes requests from there.
func publisher(ctx context.Context, getenv func(string) string, log *slog.Logger) error {
	cfg, hub, app, err := gitHub(getenv)
	if err != nil {
		return err
	}
	secret, err := config.LoadWorkerSecret(getenv)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: requestTimeout}
	tasks := taskv1connect.NewTaskServiceClient(client, cfg.ServerURL, authority.Show(secret))
	items := knowledgev1connect.NewKnowledgeServiceClient(client, cfg.ServerURL, authority.Show(secret))
	offers := publish.Publisher{
		Hub: hub, Tasks: tasks, Wait: checkWait, Now: time.Now, Stopped: stop.Ask(client, cfg.ServerURL),
		Held: stop.AskHeld(client, cfg.ServerURL),
	}.Implementations()
	offers = append(offers, publish.Keeper(items, tasks, log))
	if project.Composition(hub.Repository) != nil {
		offers = append(offers, project.Reconciler(items, hub, log), project.Recorder(items, tasks, hub, log))
	}
	worker := work.NewWorker(cfg.Name, tasks, log, offers...)
	log.InfoContext(ctx, "publishing", "worker", cfg.Name, "repository", cfg.Repository, "commit", build.Commit())
	readings := planv1connect.NewPlanServiceClient(client, cfg.ServerURL)
	asking := ask.HeldTasks{TaskServiceClient: tasks, Held: stop.AskHeldOrFail(client, cfg.ServerURL)}
	desk := ask.Desk{Hub: hub, Login: app.Login, Tasks: asking, Plans: readings, Log: log, Every: askWait, Now: time.Now, Commit: build.Commit()}
	if hub.Repository == project.Repository {
		desk.Daily = approval.Daily(denden.Project)
	}
	desk = watchedDesk(desk)
	lessonTasks, lessonLog := watchedLessons(tasks, log, askWait)
	var asked sync.WaitGroup
	asked.Go(func() { project.Watch(ctx, items, tasks, hub, log) })
	asked.Go(func() { desk.Run(ctx) })
	asked.Go(func() { publish.WatchLessons(ctx, lessonTasks, lessonLog, askWait) })
	worker.Run(ctx)
	asked.Wait()
	log.InfoContext(ctx, "stopped")
	return nil
}

// publisherCheck tries a publisher's key, and says whether main is guarded. It
// changes nothing.
func publisherCheck(ctx context.Context, getenv func(string) string, log *slog.Logger) error {
	cfg, hub, _, err := gitHub(getenv)
	if err != nil {
		return err
	}
	rules, err := hub.Rules(ctx, "main")
	if err != nil {
		return err
	}
	log.InfoContext(ctx, "the key works", "repository", cfg.Repository, "main_restricts_updates", slices.Contains(rules, "update"))
	return nil
}

// gitHub returns a publisher's settings, its way to GitHub, and the App that it is there.
func gitHub(getenv func(string) string) (config.Publisher, github.Client, *github.App, error) {
	cfg, err := config.LoadPublisher(getenv)
	if err != nil {
		return cfg, github.Client{}, nil, err
	}
	key, err := github.ParseKey(cfg.Key)
	if err != nil {
		return cfg, github.Client{}, nil, err
	}
	client := &http.Client{Timeout: requestTimeout}
	_, repository, _ := strings.Cut(cfg.Repository, "/")
	app := &github.App{
		HTTP: client, API: cfg.API, ID: cfg.AppID, Installation: cfg.Installation,
		Repository: repository, Key: key, Now: time.Now,
	}
	return cfg, github.Client{HTTP: client, API: cfg.API, Repository: cfg.Repository, Tokens: app}, app, nil
}

// reporting tells the server how full plans are.
type reporting struct {
	plans planv1connect.PlanServiceClient
	log   *slog.Logger
}

// of returns how a model reports about its plan, or nil if it draws on none. A
// reading that cannot be stored stops nothing.
func (r reporting) of(plan string, stop int) func(context.Context, []model.Window) {
	if plan == "" {
		return nil
	}
	report, _ := r.watched(plan, stop)
	return report
}

// watched is of for a plan with a name. It also returns whether the last reading
// could not be stored for a reason that may pass. A refusal is none, so it
// hurries nothing.
func (r reporting) watched(plan string, stop int) (report func(context.Context, []model.Window), unstored func() bool) {
	wait := &waiting{log: r.log, began: "a reading of a plan was not stored", ended: "readings of a plan are stored again"}
	var passing atomic.Bool
	return func(ctx context.Context, windows []model.Window) {
		reading := &planv1.Reading{Plan: plan, ReadAt: timestamppb.Now(), StopPercent: int32(stop)}
		for _, w := range windows {
			window := &planv1.Window{Name: w.Name, UsedPercent: int32(w.UsedPercent)}
			if !w.Resets.IsZero() {
				window.ResetsAt = timestamppb.New(w.Resets)
			}
			reading.Windows = append(reading.Windows, window)
		}
		_, err := r.plans.ReportReading(ctx, connect.NewRequest(&planv1.ReportReadingRequest{Reading: reading}))
		code := connect.CodeOf(err)
		passing.Store(err != nil && (code == connect.CodeUnavailable || code == connect.CodeUnknown || code == connect.CodeDeadlineExceeded))
		if err != nil {
			wait.fail(ctx, "plan", plan, "waiting_for", "Denden's server to store it", "code", code.String())
			return
		}
		wait.ok(ctx)
	}, passing.Load
}

func claudeCode(cfg config.Worker) claude.CLI {
	return claude.CLI{Program: "claude", Model: cfg.ClaudeModel, Budget: cfg.ClaudeBudget}
}

// comparing returns how a worker compares claims with facts.
func comparing(cfg config.Worker, readings reporting) ([]work.Implementation, error) {
	method, perProject := strings.CutSuffix(cfg.Compare, "-per-project")
	var by drift.Method
	switch method {
	case "rules":
		by = drift.ByRules()
	case "claude":
		claude := claudeCode(cfg)
		claude.Report = readings.of(cfg.ClaudeQuota, claudeStop)
		by = drift.ByModel(claude).OnQuota(cfg.ClaudeQuota)
	default:
		if cfg.Compare == "none" {
			return nil, nil
		}
		return nil, fmt.Errorf("%s must be rules, claude, either of them with -per-project, or none; not %q", config.Compare, cfg.Compare)
	}
	if perProject {
		return by.PerProject(), nil
	}
	return by.Directly(), nil
}

// reviewing returns how a worker reviews changes, and what keeps the reading of
// its plan fresh meanwhile.
func reviewing(cfg config.Worker, readings reporting, log *slog.Logger) ([]work.Implementation, func(context.Context), error) {
	// searcher does the search for defects that another plan may take.
	var reviewer, drafter, searcher model.Model
	var writes []work.Implementation
	var plan string
	// revision marks the versions of what asks a model, once the way in which
	// that model answers has changed.
	var revision string
	watch := func(context.Context) {}
	switch cfg.Review {
	case "claude":
		claude := claudeCode(cfg)
		claude.Report = readings.of(cfg.ClaudeQuota, claudeStop)
		reviewer, searcher, plan = claude, claude, cfg.ClaudeQuota
		claude.Budget = min(claude.Budget, maxShortAnswer)
		drafter = claude
	case "codex":
		report, unstored := readings.watched(codex.PlanName, cfg.CodexPlanCeiling)
		asked := codex.CLI{Program: "codex", Model: cfg.CodexModel, Charge: cfg.CodexCharge, Ceiling: cfg.CodexPlanCeiling,
			Report: report, Unstored: unstored, Turn: &sync.Mutex{}}
		watch = func(ctx context.Context) {
			unread := &waiting{log: log, began: "the plan's usage was not read", ended: "the plan's usage is read again"}
			asked.Watch(ctx, readingPause, func(err error) { unread.note(ctx, err) })
		}
		// Claude can stand in for the search, which uses far more of the plan than an
		// opinion on landing, and for that opinion nobody can. So the search stops
		// sooner in the week, which takes days to start again.
		spared := asked
		spared.KeptOfWeek = keptForOpinions
		reviewer, drafter, searcher = asked, asked, spared
		plan = codex.PlanName
		// Codex has been asked for high effort since this revision.
		revision = ".1"
		writes = append(registered(develop.Writer{Answerer: asked, Quota: plan, Generator: "buf"}), judge.By(asked, plan), judge.ExplainedBy(asked, plan).Registered(),
			planning.Pick(asked, plan), planning.Word(asked, plan), upkeep.Judge(asked, plan), upkeep.Weigh(asked, plan))
	default:
		return nil, nil, fmt.Errorf("%s must be codex, claude, or none; not %q", config.Review, cfg.Review)
	}
	offers := slices.Concat(review.ImplementationsSparing(reviewer, searcher, plan, review.Repositories{}),
		propose.Implementations(drafter, plan, propose.Repositories{}), writes,
		[]work.Implementation{upkeep.Gather(upkeep.Repositories{}), upkeep.Cut(upkeep.Repositories{})})
	for i := range offers {
		offers[i] = offers[i].Revised(reviewer.Name(), revision)
	}
	return offers, watch, nil
}

// Both writers register the same contracts. The scheduler owns selection.
func registered(w develop.Writer) []work.Implementation {
	offers := w.Implementations()
	for i := range offers {
		offers[i] = offers[i].Registered()
	}
	return offers
}

func migrate(ctx context.Context, getenv func(string) string, log *slog.Logger) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	pool, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	applied, err := postgres.Migrate(ctx, pool, postgres.Migrations())
	if err != nil {
		return err
	}
	for _, m := range applied {
		log.InfoContext(ctx, "applied migration", "name", m.Name)
	}
	log.InfoContext(ctx, "schema is up to date")
	return nil
}

// keyOrToken recognizes what must not leave Den's machine.
var keyOrToken = regexp.MustCompile(credential.Pattern)

// aboutKnowledge are the commands beside the database about its Knowledge. Each takes a directory
// or, to note how sending one went, a word, and returns how many versions it was about.
var aboutKnowledge = map[string]func(ctx context.Context, pool *pgxpool.Pool, about string) (int, error){
	"knowledge-copy": func(ctx context.Context, pool *pgxpool.Pool, dir string) (int, error) {
		return knowledge.Copy(ctx, pool, dir, keyOrToken.Match)
	},
	"knowledge-check":   func(_ context.Context, _ *pgxpool.Pool, dir string) (int, error) { return knowledge.Check(dir) },
	"knowledge-restore": knowledge.Restore,
	"knowledge-sent": func(ctx context.Context, pool *pgxpool.Pool, outcome string) (int, error) {
		return 0, knowledge.RecordSent(ctx, pool, outcome)
	},
}

func withKnowledge(ctx context.Context, getenv func(string) string, log *slog.Logger, do func(context.Context, *pgxpool.Pool, string) (int, error), about string) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	pool, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	versions, err := do(ctx, pool, about)
	if err != nil {
		// scripts/den.sh reads the outcome, and people the error.
		log.WarnContext(ctx, "refused", "outcome", knowledge.ProblemOf(err))
		return err
	}
	log.InfoContext(ctx, "done", "versions", versions)
	return nil
}

// owner is who may start Denden from a page. The key is from the commit that this program
// was built from, so nobody changes it while it runs.
func owner() stop.Owner {
	origin, keys := approval.Passkeys(denden.Project)
	return stop.Owner{Origin: origin, Keys: keys}
}

// onItsMachine is how the person who runs the server starts it without a passkey.
func onItsMachine(cfg config.Config) string {
	if cfg.Instance == "" {
		return cfg.Command + " start"
	}
	return "scripts/den.sh start-again"
}

// stopHere stops Denden without its pages, such as if nothing names who comes there.
func stopHere(ctx context.Context, getenv func(string) string, log *slog.Logger) error {
	return onTheRecord(ctx, getenv, log, func(tasks *scheduler.Service, by string) error { return tasks.Stop(ctx, by) })
}

// startAgain is for the person who runs the server and has lost the passkey. It needs the
// database's address, which no worker is given.
func startAgain(ctx context.Context, getenv func(string) string, log *slog.Logger) error {
	return onTheRecord(ctx, getenv, log, func(tasks *scheduler.Service, by string) error {
		now, err := tasks.Stopping(ctx)
		if err != nil {
			return err
		}
		if !now.Stopped {
			log.InfoContext(ctx, "Denden is not stopped")
			return nil
		}
		// If someone stops it at this moment, that holds, and this fails and says so.
		return tasks.Start(ctx, now.Number, by)
	})
}

// onTheRecord does what a person on Den's machine asks for in the database itself, and says
// who that is.
func onTheRecord(ctx context.Context, getenv func(string) string, log *slog.Logger, do func(tasks *scheduler.Service, by string) error) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	pool, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	return do(scheduler.NewService(pool, log, scheduler.Options{}), cmp.Or(getenv(config.Person), "someone")+authority.OnItsMachine)
}

// preflight fails if some unfinished task needs a version of a contract that this
// program lacks. Nothing here could go on with it.
func preflight(ctx context.Context, getenv func(string) string, _ *slog.Logger) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	pool, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	return scheduler.Preflight(ctx, pool)
}

// taskSizes writes one line on how much the records of tasks hold.
func taskSizes(ctx context.Context, getenv func(string) string, out io.Writer) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	pool, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	line, err := scheduler.TaskSizes(ctx, pool)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, line)
	return err
}

// healthcheck lets a container without a shell or curl check itself.
func healthcheck(_ context.Context, getenv func(string) string, _ *slog.Logger) error {
	host, port, err := net.SplitHostPort(config.LoadListenAddr(getenv))
	if err != nil {
		return fmt.Errorf("read listen address: %w", err)
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "localhost" // The service listens on every address.
	}
	client := http.Client{Timeout: healthcheckTimeout}
	response, err := client.Get("http://" + net.JoinHostPort(host, port) + httpserver.ReadyPath)
	if err != nil {
		return fmt.Errorf("ask for readiness: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("service is not ready: %s", response.Status)
	}
	return nil
}
