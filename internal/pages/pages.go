// Package pages shows Denden in a browser. The pages are a client of the public
// API: they own no state, and opening one changes nothing.
package pages

import (
	"bytes"
	"cmp"
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/show"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/trouble"
)

// recentRequests is how many ended requests the overview shows.
const recentRequests = 10

//go:embed *.html
var source embed.FS

//go:embed static
var embedded embed.FS

var templates = template.Must(template.Must(template.New("").Funcs(template.FuncMap{
	"text": show.Visible, "link": link, "decisionlink": decisionLink, "gauge": gauge, "target": target, "itemlink": itemLink, "short": show.ShortName, "tabs": func() []show.Tab { return show.Tabs }, "clock": clock, "state": show.StateName, "attempt": attemptName, "took": took,
	"commit": show.Commit, "models": show.Models, "tokens": show.Tokens, "owner": task.Owner, "key": key, "characters": utf8.RuneCountInString,
}).Parse(propose.BoxTemplate+show.TabsTemplate+show.HeaderTemplate)).ParseFS(source, "*.html"))

// API is what the pages read.
type API struct {
	Tasks     taskv1connect.TaskServiceClient
	Knowledge knowledgev1connect.KnowledgeServiceClient
	Views     viewv1connect.ViewServiceClient
	Plans     planv1connect.PlanServiceClient
	// Trouble says what is wrong. Without it, nothing is noticed.
	Trouble func(context.Context) (trouble.Report, error)
	// Updating says whether an update holds Den still, and since when.
	Updating func(context.Context) (bool, time.Time, error)
	// Stopping says whether Denden is stopped, and since when.
	Stopping func(context.Context) (bool, time.Time, error)
	// Needs reads what needs the owner. Without it, the bar of a narrow window
	// says nothing of it.
	Needs show.ReadNeeds
	// Holdings says which requests are and were held. Without it, none is.
	Holdings ReadHoldings
	// Holding reads the latest hold of a request. Without it, the panel of the map
	// offers nothing to do with a request.
	Holding func(ctx context.Context, root string) (scheduler.Holding, error)
}

// Handler serves the world at / and /world, the overview, what waits for a person, a table for each part of Denden, and a page
// for each task, item, and view. The command is how people call this program. The
// instance names the running copy. Without a log, the pages use the default one.
func Handler(api API, command, instance string, log *slog.Logger) http.Handler {
	if log == nil {
		log = slog.Default()
	}
	p := pages{API: api, command: command, instance: instance, log: log, documents: &documentCache{last: map[string]projectDocument{}}, judged: &judgedCache{}, help: &helpCache{busy: make(chan struct{}, 1), versions: map[int32]*helpKept{}, requests: map[string]laterLanding{}}, ends: &lostCache{kept: map[string]lostKept{}}, learning: &learnedCache{busy: make(chan struct{}, 1), lines: map[int32][]learnedLine{}, left: map[int32]bool{}, held: map[int32]*edition{}}, taught: &lessonCache{first: map[string]time.Time{}, read: map[string]*changev1.Lesson{}, ended: map[lessonKey]lessonRequest{}}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", p.show("task", p.world))
	mux.HandleFunc("GET /overview", p.show("page", p.overview))
	mux.HandleFunc("GET /for-you", p.show("page", p.forYou))
	mux.HandleFunc("GET /decision", p.show("decision", p.decision))
	mux.HandleFunc("GET /passkey", p.show("page", p.passkey))
	mux.HandleFunc("GET /project", p.show("page", p.project))
	mux.HandleFunc("GET /bootstrap", p.show("page", p.bootstrap))
	mux.HandleFunc("GET /plan", oldPlan)
	mux.HandleFunc("GET /changes", p.show("page", p.changes))
	mux.HandleFunc("GET /tasks", p.show("page", p.taskTable))
	mux.HandleFunc("GET /execution", p.show("page", p.execution))
	mux.HandleFunc("GET /knowledge", p.show("page", p.knowledge))
	mux.HandleFunc("GET /views", p.show("page", p.views))
	mux.HandleFunc("GET /trouble", p.show("page", p.trouble))
	mux.HandleFunc("GET /world", p.show("task", p.world))
	mux.HandleFunc("GET /task", p.show("task", p.task))
	mux.HandleFunc("GET /item", p.show("item", p.item))
	mux.HandleFunc("GET /view", p.show("view", p.view))
	static, _ := fs.Sub(embedded, "static") // The name is part of the program.
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	return guard(mux)
}

// guard keeps other sites out of the pages, and the pages from loading or
// sending anything elsewhere, whatever text they show.
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for name, value := range map[string]string{
			// Every page has a form, the one of a request, and it is sent only here.
			"Content-Security-Policy": "default-src 'none'; style-src 'self'; script-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'",
			"X-Content-Type-Options":  "nosniff",
			"Referrer-Policy":         "no-referrer",
			"Cache-Control":           "no-store",
		} {
			w.Header().Set(name, value)
		}
		next.ServeHTTP(w, r)
	})
}

type pages struct {
	API
	command   string
	instance  string
	log       *slog.Logger
	documents *documentCache
	judged    *judgedCache
	help      *helpCache
	ends      *lostCache
	learning  *learnedCache
	taught    *lessonCache
}

// page is what a template shows.
type page struct {
	Instance string
	Title    string
	ReadAt   *timestamppb.Timestamp
	// Name chooses the template of the content.
	Name    string
	Content any
	Problem string
	// RequestKey is the key of the form of a request, or "" if none can be taken.
	RequestKey string
	// From is this page, as it goes along with a request.
	From *proposalv1.Page
	// Updating says that nothing sent is taken now, and Overdue that this has
	// lasted longer than an update should.
	Updating, Overdue bool
	// Needs is what needs the owner, or nil if nothing reads it.
	Needs *show.Needs
	// Reader says that whoever asked for the page may only read.
	Reader bool
}

// overdue is longer than an update holds Den still, which takes about 7 minutes.
const overdue = 20 * time.Minute

// show writes the page that makePage returns, or says why there is none. The kind
// is what the page is about.
func (p pages) show(kind string, makePage func(context.Context, *http.Request) (page, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		made, err := makePage(r.Context(), r)
		status := http.StatusOK
		if err != nil {
			made, status = page{Title: "Not available", Problem: "Denden cannot read its records now."}, http.StatusServiceUnavailable
			if code := connect.CodeOf(err); code == connect.CodeNotFound || code == connect.CodeInvalidArgument {
				made, status = page{Title: "Not found", Problem: "There is no such " + kind + "."}, http.StatusNotFound
			}
		}
		made.Instance = p.instance
		if p.Updating != nil {
			// A page that cannot be asked about says so itself.
			if held, since, err := p.Updating(r.Context()); err == nil && held {
				made.Updating, made.Overdue = true, !since.IsZero() && time.Since(since) > overdue
			}
		}
		made.Needs = p.Needs.Now(r.Context())
		made.Reader = authority.Reader(r.Context())
		// A proposal is about the commit that the server was built from.
		if build.Commit() != build.Unknown {
			made.RequestKey = propose.NewWishKey()
		}
		made.From = propose.PageAt(r.URL.RequestURI())
		// Named from what the page has read, so that the box costs no other read.
		switch content := made.Content.(type) {
		case taskPage:
			propose.NamePage(made.From, content.Shown.Task)
		case question:
			propose.NamePage(made.From, content.Task)
		}
		var b bytes.Buffer
		if err := templates.ExecuteTemplate(&b, "page", made); err != nil {
			p.log.ErrorContext(r.Context(), "a page could not be written", "error", err)
			http.Error(w, "this page could not be written", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		// A failed write means the reader has gone, and there is nobody to tell.
		_, _ = w.Write(b.Bytes())
	}
}

// node is a task as a page shows it.
type node struct {
	*taskv1.Task
	Key      string
	Contract string
	Sign     sign
	Selected bool
	// Asked is how the text of what its request asked for begins, if it has one.
	Asked    string
	Children []*node
	// Order counts the tasks of a request in the order of submission.
	Order int
	// Cost says what the task cost, if it may cost money.
	Cost string
	// Given and Stored are the knowledge that its input names, and that it
	// returned. Only the map asks for them.
	Given, Stored []*known
	// Undrawn are the versions, of either sort, that the map has no shape for.
	Undrawn []string
	// Things counts the things outside Denden that stand by it on the map.
	Things int
	// Tries counts its tries as "How it went" does, and tried are those
	// attempts, in order. Both are set when that is told.
	Tries int
	tried []*taskv1.Attempt
	// Visible says that the map shows it, and Age how many seconds ago its
	// request ended, if it has. Only the map asks for them.
	Visible bool
	Age     string
	// RecordedAt is when the history says that it ended, if the map has asked.
	RecordedAt time.Time
	// Blocked says that it waits to be given values, and Behind that some of
	// those are of tasks that are not done.
	Blocked, Behind bool
	// Name says what it does. Of is the name of its request, Twin says that the
	// map has the name twice, and Alike that what waits above it reads the same
	// as another. Only the map asks for these three.
	Name, Of    string
	Twin, Alike bool
	// Answered says that the name is the answer to its question.
	Answered bool
	// Went is how the request went, on its first task on the map.
	Went *went
	// Hold says that its request is held. Only the map asks for it.
	Hold *heldMark
	// Mark says why its request stands out. Only the map asks for it.
	Mark *cellMark
	// Steer is what its panel offers to do with its request. Only the map asks for it.
	Steer *steer
	// Told is what came of any other task on the map that ended well.
	Told *stepTold
}

// ForYou is where For you shows what a task asks: the decision by itself, or its
// place in the list if it is answered at a terminal.
func (n *node) ForYou() string {
	if _, ok := questionOf(n.Task); ok {
		return "/for-you?id=" + url.QueryEscape(n.Id)
	}
	return "/for-you#ask-" + n.Id
}

// Unnamed is the sign without the worker's ID, which tells nobody anything, for
// the inspector of the map. The implementation is named in its place.
func (n *node) Unnamed() sign {
	s := n.Sign
	if len(n.Attempts) > 0 {
		last := n.Attempts[len(n.Attempts)-1]
		s.Why = strings.NewReplacer(" on "+last.Worker, "",
			"lease of "+last.Worker, "lease of "+last.Implementation).Replace(s.Why)
	}
	return s
}

// Listed is what the inspector of the map lists: the tries of a task that was
// tried more than once, which its mark counts, and else all of its attempts.
func (n *node) Listed() []*taskv1.Attempt {
	if n.Tries > 1 {
		return n.tried
	}
	return n.Attempts
}

// request is a root task with everything below it.
type request struct {
	ID    string
	Root  *node
	Ended bool
	// Money says what counts against the cap, if any of it may cost money.
	Money string
	// Committed is what counts against the cap, in millionths of a dollar.
	Committed int64
	// All are its tasks, in the order of submission.
	All []*node
	// Known is the knowledge that they name. Only the map asks for it.
	Known []*known
	// LeftOut counts the versions that they name beyond those in Known.
	LeftOut int
	// Things are those outside Denden that they name, and ThingsLeftOut counts
	// those beyond them. Only the map asks for them.
	Things        []*thing
	ThingsLeftOut int
	// Asks are the tasks of this request that wait for a person.
	Asks []*node
	// ReadAt is the database's time when its tasks were read.
	ReadAt time.Time
	// Live says that the map shows it, Age how many seconds ago it ended, if it
	// has, and LeftOutTasks counts the tasks that the map has no room for.
	Live         bool
	Age          string
	LeftOutTasks int
	// Name says on the map what it is about, and Twin that another has the name.
	Name string
	Twin bool
	// Hold says that it is held. Only the map asks for it.
	Hold *heldMark
	// Mark says why it stands out. Only the map asks for it.
	Mark *cellMark
	// Awaited is what it waits for if nothing of it runs, and AlsoAwaited counts
	// the other tasks that it waits for.
	Awaited     *node
	AlsoAwaited int
	// Branch is the branch of the plan, counted from 1, that it was chosen from,
	// or 0. Only the map asks for it.
	Branch int
	// Unplaced says that it is known to have no recorded place in the plan.
	Unplaced bool
	counts
}

// counts says how many tasks are at work, wait, or wait for a person.
type counts struct {
	Running, Waiting, Asking int
}

func (c *counts) add(more counts) {
	c.Running += more.Running
	c.Waiting += more.Waiting
	c.Asking += more.Asking
}

type overview struct {
	Stats            stats
	Asks             []*node
	Unfinished, Done []request
	Plans            []show.PlanRow
	Pace             *paceSection
}

func (p pages) overview(ctx context.Context, _ *http.Request) (page, error) {
	made, content, err := p.requests(ctx)
	if err == nil {
		p.count(ctx, &content.Stats)
		content.Plans, err = p.plans(ctx)
		content.Pace = p.once().pace(ctx, content.Unfinished)
	}
	made.Name, made.Content = "overview", content
	return made, err
}

func (p pages) plans(ctx context.Context) ([]show.PlanRow, error) {
	response, err := p.Plans.ListReadings(ctx, connect.NewRequest(&planv1.ListReadingsRequest{}))
	if err != nil {
		return nil, err
	}
	return show.Plans(response.Msg), nil
}

// requests reads the open requests and those that ended last, and starts the
// page that shows them.
func (p pages) requests(ctx context.Context) (page, overview, error) {
	var content overview
	unfinished, err := p.list(ctx, &taskv1.ListRequest{Roots: true, Progress: taskv1.Progress_PROGRESS_UNFINISHED})
	if err != nil {
		return page{}, overview{}, err
	}
	var open []request
	for _, root := range unfinished.Tasks {
		r, _, err := p.request(ctx, root.Id, "")
		if err != nil {
			return page{}, overview{}, err
		}
		open = append(open, r)
	}
	// Asked last, so that it has every request that ended meanwhile, in order.
	done, err := p.list(ctx, &taskv1.ListRequest{Roots: true, Progress: taskv1.Progress_PROGRESS_ENDED, LastChangedFirst: true, Limit: recentRequests})
	if err != nil {
		return page{}, overview{}, err
	}
	ended := map[string]bool{}
	for _, root := range done.Tasks {
		ended[root.Id] = true
		r, _, err := p.request(ctx, root.Id, "")
		if err != nil {
			return page{}, overview{}, err
		}
		content.Done = append(content.Done, r)
	}
	for _, r := range open {
		if !r.Ended && !ended[r.ID] {
			content.Unfinished = append(content.Unfinished, r)
			content.Asks = append(content.Asks, r.Asks...)
			content.Stats.add(r)
		}
	}
	title := "Denden"
	if n := len(content.Asks); n > 0 {
		title = fmt.Sprintf("(%d) Denden", n)
	}
	return page{Title: title, ReadAt: unfinished.ReadAt}, content, nil
}

// world is every request of the overview on one map, the unfinished ones first.
type world struct {
	Regions []request
	Asks    []*node
	// Live says that the map shows a task.
	Live bool
	// Incomplete says that a request which ended lately may not have been read.
	Incomplete bool
	// Unread says that it is incomplete because a history could not be read.
	Unread bool
	// Working counts the requests that have not ended and have a task at work,
	// Idle those that have none and ask nothing, and Failed those on the map in
	// which a task failed. OnHold counts the held ones with no task at work, which
	// are not among the idle.
	Working, Idle, Failed, OnHold int
	// Why says why nothing runs, if the map shows no request and is complete.
	Why *whyNothing
	// Unwell says that nothing may call all well: a request on the map is in
	// trouble, or what is wrong is not known.
	Unwell bool
	// Unsure says that it is not known whether anything is in trouble.
	Unsure bool
	// Plan is the center of the project in the middle of the map, or nil if there
	// is none. Body are its branches, if the order can be read.
	Plan *planCenter
	Body []planRow
	// Unstated says that what is under way on those branches is not known.
	Unstated bool
	// Goal is the goal of the project, as its document words it. Open counts the
	// requests that are not over, Unplaced those of them with no recorded place
	// in the plan, and Unknown those whose place is not known.
	Goal                    []goalEntry
	Open, Unplaced, Unknown int
	counts
}

// waitingShown is how many questions stand above the map.
const waitingShown = 3

// First are the questions that stand above the map, and More counts the others.
func (w world) First() []*node { return w.Asks[:min(len(w.Asks), waitingShown)] }

func (w world) More() int { return len(w.Asks) - len(w.First()) }

// world also shows the request of the task that the address names, so that it
// stays when it leaves the overview.
func (p pages) world(ctx context.Context, r *http.Request) (page, error) {
	made, shown, err := p.requests(ctx)
	if err != nil {
		return page{}, err
	}
	content := world{Regions: slices.Concat(shown.Unfinished, shown.Done)}
	if id := r.URL.Query().Get("id"); id != "" {
		root := task.Root(id)
		if root == "" { // The API would list every root.
			return page{}, connect.NewError(connect.CodeNotFound, errors.New("no request was named"))
		}
		i := slices.IndexFunc(content.Regions, func(region request) bool { return region.ID == root })
		if i < 0 {
			older, _, err := p.request(ctx, root, id)
			if err != nil {
				return page{}, err
			}
			i, content.Regions = len(content.Regions), append(content.Regions, older)
		}
		selected := find(content.Regions[i].Root, id)
		if selected == nil {
			return page{}, connect.NewError(connect.CodeNotFound, errors.New("no such task"))
		}
		selected.Selected = true
	}
	holds, err := p.Holdings.read(ctx)
	if err != nil {
		return page{}, err
	}
	// Read once. The map is still shown if it cannot be.
	wrong, sure := p.openCases(ctx)
	content.Unsure = !sure && p.Trouble != nil
	content.Unwell = content.Unsure
	for i := range content.Regions {
		region := &content.Regions[i]
		if !p.timeEnds(ctx, region) {
			content.Incomplete, content.Unread = true, true
		}
		region.keepLive()
		region.findKnown()
		region.markHeld(ctx, holds[region.ID])
		region.standOut(wrong[region.ID])
		content.Unwell = content.Unwell || region.Live && len(wrong[region.ID]) > 0
		if err := p.offerSteering(ctx, region); err != nil {
			return page{}, err
		}
		content.add(region.counts)
		content.Live = content.Live || region.Live
		if region.Live && slices.ContainsFunc(region.All, func(n *node) bool { return n.Sign.Look == "failed" }) {
			content.Failed++
		}
		// Counted here, so that a request which only the address brought to the
		// map is counted too.
		if !region.Ended {
			content.Asks = append(content.Asks, region.Asks...)
			switch {
			case region.Running > 0:
				content.Working++
			case region.Hold != nil:
				content.OnHold++
			case region.Asking == 0:
				content.Idle++
			}
		}
	}
	// The oldest first, as For you lists them, so that one which was put off, and
	// so asked again, does not keep its request's place before the others.
	slices.SortStableFunc(content.Asks, func(a, b *node) int {
		return a.SubmittedAt.AsTime().Compare(b.SubmittedAt.AsTime())
	})
	content.named()
	for _, region := range content.Regions {
		// Also of a root that is not drawn, since this counts the tries of the others.
		if region.Live {
			region.Root.Went = howItWent(region, nil, holdSpans(holds[region.ID]))
			region.Root.Went.Result += p.later(ctx, region)
			for _, n := range region.All {
				if n.Visible && n != region.Root {
					n.Told = tellStep(n)
				}
			}
		}
	}
	// Only so many ended requests are read. If the list is full, there may be
	// more that ended within the window.
	if len(shown.Done) == recentRequests {
		content.Incomplete = content.Incomplete || fallsShort(shown.Done)
	}
	if !content.Live && !content.Incomplete {
		content.Why = p.whyIdle(ctx, shown.Done)
	}
	// Read last, so that nothing else waits for it.
	p.projectBody(ctx, &content)
	made.Name, made.Content = "world", content
	made.Title += " · World"
	return made, nil
}

func (p pages) list(ctx context.Context, request *taskv1.ListRequest) (*taskv1.ListResponse, error) {
	response, err := p.Tasks.List(ctx, connect.NewRequest(request))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

// request reads a whole tree. The selected task may be any of them, or none.
func (p pages) request(ctx context.Context, root, selected string) (request, *taskv1.ListResponse, error) {
	listed, err := p.list(ctx, &taskv1.ListRequest{Root: root})
	if err != nil {
		return request{}, nil, err
	}
	return arrange(root, selected, listed.Tasks, listed.ReadAt.AsTime()), listed, nil
}

// arrange makes a request from all of its tasks.
func arrange(root, selected string, tasks []*taskv1.Task, readAt time.Time) request {
	tree := task.NewTree(tasks...)
	asked := startOf(tree.Task(root))
	nodes := map[string]*node{}
	r := request{ID: root, Committed: tree.Committed(), ReadAt: readAt}
	for i, t := range tasks { // An owner comes before its children.
		n := &node{
			Task: t, Key: key(t.Id), Contract: show.ShortName(t.Contract),
			Sign: signOf(tree, t, readAt), Selected: t.Id == selected,
			Order: i, Cost: cost(t), Asked: asked, Name: taskWords(t.Contract),
			Blocked: t.State == taskv1.State_STATE_BLOCKED,
		}
		n.Behind = n.Blocked && !t.Stalled && len(unfinishedInputs(tree, t)) > 0
		switch said := answerName(t); {
		case said == "":
		case t.Id == root:
			// A request that is itself a question is named by what it asks. Its
			// answer is in the sentence on how it went.
			n.Name = cmp.Or(beginning(n.Waits()), n.Name)
		default:
			n.Name, n.Answered = said, true
		}
		nodes[t.Id] = n
		r.All = append(r.All, n)
		if owner := nodes[task.Owner(t.Id)]; owner != nil {
			owner.Children = append(owner.Children, n)
		} else {
			r.Root, r.Ended = n, task.Final(t.State)
		}
		switch n.Sign.Look {
		case "lit":
			r.Running++
		case "dim":
			r.Waiting++
		case "asks":
			r.Asking++
			r.Asks = append(r.Asks, n)
		}
	}
	switch {
	case r.Committed > 0 || tree.Task(root).GetCapMicrodollars() > 0:
		r.Money = fmt.Sprintf("%s of %s counted against the cap", show.Dollars(r.Committed), show.Dollars(tree.Task(root).GetCapMicrodollars()))
	case slices.ContainsFunc(tasks, show.MaySpend):
		r.Money = "May not spend money."
	}
	return r
}

type taskPage struct {
	request
	Shown *node
	Cost  string
	Input string
	Value string
	// Pull is the pull request that the result names, if it may be a link.
	Pull   *changev1.PullRequest
	Answer string
	// Paged says that the question has a page on which it can be answered too.
	Paged  bool
	Events []*taskv1.Transition
	// Went is how a request went, or nil on the page of any other task.
	Went *went
}

func (p pages) task(ctx context.Context, r *http.Request) (page, error) {
	id := r.URL.Query().Get("id")
	root := task.Root(id)
	if root == "" { // The API would list every root.
		return page{}, connect.NewError(connect.CodeNotFound, errors.New("no task was named"))
	}
	whole, listed, err := p.request(ctx, root, id)
	if err != nil {
		return page{}, err
	}
	shown := find(whole.Root, id)
	if shown == nil {
		return page{}, connect.NewError(connect.CodeNotFound, fmt.Errorf("no task %q", id))
	}
	history, err := p.Tasks.History(ctx, connect.NewRequest(&taskv1.HistoryRequest{Root: root}))
	if err != nil {
		return page{}, err
	}
	content := taskPage{request: whole, Shown: shown, Input: input(shown.Task)}
	content.Cost = shown.Cost
	if v := shown.Outcome.GetValue(); v != nil {
		content.Value, content.Pull = show.Value(v), pullRequestOf(v)
	}
	if shown.Sign.Look == "asks" {
		content.Answer = fmt.Sprintf("%s answer %s '{...}'   # %s", p.command, id, show.AnswerForm(shown.Task))
		_, content.Paged = questionOf(shown.Task)
	}
	for _, change := range history.Msg.Transitions {
		if change.At.AsTime().After(listed.ReadAt.AsTime()) {
			continue // It happened after the tasks were read. The next refresh shows it.
		}
		if change.Task == id || strings.HasPrefix(change.Task, id+"/") {
			content.Events = append(content.Events, change)
		}
		if change.Task == id && change.To == taskv1.State_STATE_READY && shown.Sign.Words == untaken && !task.PlanWindow(shown.Task) {
			shown.Sign.When, shown.Sign.At = "since", change.At
			if shown.NotBefore != nil { // It could not be taken before this.
				shown.Sign.At = shown.NotBefore
			}
		}
	}
	if id == root {
		holds, err := p.Holdings.read(ctx)
		content.Went = howItWent(whole, content.Events, holdSpans(holds[whole.ID]))
		if err != nil { // The story is still told, with held time as waiting.
			p.log.ErrorContext(ctx, "which requests are held could not be read", "code", connect.CodeOf(err))
			content.Went.Result += " Whether a wait was a hold is not known now."
		}
		content.Went.Result += p.later(ctx, whole)
	}
	return page{Title: shown.Key + ": " + shown.Sign.Words, ReadAt: listed.ReadAt, Name: "task", Content: content}, nil
}

// pullRequestOf is the pull request that a result names, or nil if it names none
// with an address that may be a link. A reader, who sees no texts, is shown the
// address of a pull request on github.com too.
func pullRequestOf(value *anypb.Any) *changev1.PullRequest {
	var pull *changev1.PullRequest
	message, _ := value.UnmarshalNew() // A result of an unknown type names none.
	switch m := message.(type) {
	case *changev1.PullRequest:
		pull = m
	case *changev1.Developed:
		pull = m.GetPullRequest()
	}
	if !strings.HasPrefix(pull.GetUrl(), "https://github.com/") {
		return nil
	}
	return pull
}

// cost says what a task cost, or nothing if it never could cost money.
func cost(t *taskv1.Task) string {
	paid := slices.ContainsFunc(t.Attempts, func(a *taskv1.Attempt) bool {
		return a.ReservedMicrodollars > 0 || a.Usage != nil
	})
	if paid || show.MaySpend(t) { // Its contract may be unknown here.
		return show.Cost(t)
	}
	return ""
}

func find(n *node, id string) *node {
	if n == nil || n.Id == id {
		return n
	}
	for _, child := range n.Children {
		if found := find(child, id); found != nil {
			return found
		}
	}
	return nil
}

func input(t *taskv1.Task) string {
	var known *anypb.Any
	if known = t.CompleteInput; known == nil {
		known = t.Input
	}
	return show.Value(known)
}

func link(id string) string { return "/task?id=" + url.QueryEscape(id) }

func clock(t *timestamppb.Timestamp) string { return t.AsTime().Format(time.RFC3339) }

// took says how long an attempt ran.
func took(a *taskv1.Attempt) string { return span(a.StartedAt, a.EndedAt) }

// span says how long it was from a start to an end, to the second. It says
// nothing without both, or if the clocks that gave them put the end first.
func span(start, end *timestamppb.Timestamp) string {
	if start == nil || end == nil {
		return ""
	}
	d := end.AsTime().Sub(start.AsTime())
	if d < 0 {
		return ""
	}
	if d = d.Round(time.Second); d == 0 {
		return "under 1s"
	}
	return d.String()
}

func attemptName(s taskv1.AttemptState) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(s.String(), "ATTEMPT_STATE_"), "_", " "))
}
