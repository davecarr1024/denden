package pages

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/show"
	"github.com/davecarr1024/denden/internal/task"
)

// tableRows is how many tasks, items, or views a table reads. A page asks again every
// two seconds, and a history only grows.
const tableRows = 200

// countPatience is how long each of the two counts of what is stored may take. A
// page that is open gives up on its next reading after five seconds. The counts
// are taken one after the other, so both can take two, which leaves three for the
// rest of the overview.
const countPatience = time.Second

// stats are the numbers at the top of the overview. The first five are about the
// open requests.
type stats struct {
	Requests int
	counts
	Committed int64
	// Items and Views are nil if they could not be counted.
	Items, Views *int64
}

// stat is one of them, with the page that shows what it counts.
type stat struct{ Name, Value, Path string }

func (s *stats) add(r request) {
	s.Requests++
	s.Committed += r.Committed
	s.counts.add(r.counts)
}

// Rows returns the numbers in the order in which they are shown.
func (s stats) Rows() []stat {
	return []stat{
		{"Waiting for you", strconv.Itoa(s.Asking), "/for-you"},
		{"Running", strconv.Itoa(s.Running), "/execution"},
		{"Waiting", strconv.Itoa(s.Waiting), "/tasks"},
		{"Open requests", strconv.Itoa(s.Requests), "/overview#unfinished"},
		{"Spent or set aside in them", show.Dollars(s.Committed), "/tasks"},
		{"Knowledge items", number(s.Items), "/knowledge"},
		{"Stored views", number(s.Views), "/views"},
	}
}

// number shows a count, or says that there is none to show.
func number(n *int64) string {
	if n == nil {
		return "not available"
	}
	return strconv.FormatInt(*n, 10)
}

// count adds what is stored besides tasks. What cannot be counted in time stays
// unknown, and hides neither the other count nor the rest of the page.
func (p pages) count(ctx context.Context, s *stats) {
	itemsCtx, cancelItems := context.WithTimeout(ctx, countPatience)
	defer cancelItems()
	if items, err := p.items(itemsCtx, 1); err == nil {
		s.Items = &items.Total
	}
	viewsCtx, cancelViews := context.WithTimeout(ctx, countPatience)
	defer cancelViews()
	if views, err := p.latestViews(viewsCtx, 1); err == nil {
		s.Views = &views.Total
	}
}

// taskTable shows tasks, or their attempts, of the requests that changed last.
type taskTable struct {
	Requests []request
	// More is whether older requests may have been left out.
	More bool
}

// recent reads the requests that changed last, each of them whole, because what
// a task waits for is known only among the others of its request.
func (p pages) recent(ctx context.Context) (taskTable, *timestamppb.Timestamp, error) {
	listed, err := p.list(ctx, &taskv1.ListRequest{LastChangedFirst: true, Limit: tableRows + 1})
	if err != nil {
		return taskTable{}, nil, err
	}
	tasks, more := listed.Tasks, len(listed.Tasks) > tableRows
	if more {
		last := task.Root(tasks[len(tasks)-1].Id)
		if first := task.Root(tasks[0].Id); first == last {
			// One request fills the table, and may go on.
			if listed, err = p.list(ctx, &taskv1.ListRequest{Root: first}); err != nil {
				return taskTable{}, nil, err
			}
			tasks = listed.Tasks
		} else {
			tasks = slices.DeleteFunc(tasks, func(t *taskv1.Task) bool { return task.Root(t.Id) == last })
		}
	}
	table := taskTable{More: more}
	for len(tasks) > 0 { // The tasks of a request stand together.
		root := task.Root(tasks[0].Id)
		end := slices.IndexFunc(tasks, func(t *taskv1.Task) bool { return task.Root(t.Id) != root })
		if end < 0 {
			end = len(tasks)
		}
		table.Requests = append(table.Requests, arrange(root, "", tasks[:end], listed.ReadAt.AsTime()))
		tasks = tasks[end:]
	}
	return table, listed.ReadAt, nil
}

func (p pages) taskTable(ctx context.Context, _ *http.Request) (page, error) {
	content, readAt, err := p.recent(ctx)
	return page{Title: "Tasks", ReadAt: readAt, Name: "tasks", Content: content}, err
}

// run is an attempt with its task.
type run struct {
	*taskv1.Attempt
	Task *node
	// Look is the style, as for the sign of a task, and Words say the same.
	Look, Words string
}

// runOf describes an attempt. Its lease is judged by the database's time when
// it was read.
func runOf(n *node, a *taskv1.Attempt, readAt time.Time) run {
	r := run{Attempt: a, Task: n, Look: "dim", Words: attemptName(a.State)}
	switch a.State {
	case taskv1.AttemptState_ATTEMPT_STATE_ACTIVE:
		r.Look, r.Words = "lit", "running"
		if !a.Deadline.AsTime().After(readAt) {
			r.Look, r.Words = "dim", "worker went silent"
		}
	case taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED:
		r.Look = "succeeded"
	case taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF:
		r.Look = "passed"
	case taskv1.AttemptState_ATTEMPT_STATE_FAILED, taskv1.AttemptState_ATTEMPT_STATE_EXPIRED:
		r.Look = "failed"
	case taskv1.AttemptState_ATTEMPT_STATE_CANCELLED:
		r.Look = "cancelled"
	}
	return r
}

// worker is who made attempts, and what they do now. Both lists have the latest
// attempt first.
type worker struct {
	Name      string
	Made, Now []run
	Latest    *timestamppb.Timestamp
}

type execution struct {
	Summary executionSummary
	Workers []*worker
	Runs    []run
	More    bool
}

func (p pages) execution(ctx context.Context, _ *http.Request) (page, error) {
	table, readAt, err := p.recent(ctx)
	if err != nil {
		return page{}, err
	}
	content := execution{More: table.More}
	for _, r := range table.Requests {
		for _, n := range r.All {
			for _, a := range n.Attempts {
				content.Runs = append(content.Runs, runOf(n, a, readAt.AsTime()))
			}
		}
	}
	slices.SortStableFunc(content.Runs, func(a, b run) int { return b.StartedAt.AsTime().Compare(a.StartedAt.AsTime()) })
	known := map[string]*worker{}
	for _, r := range content.Runs { // The latest comes first.
		w := known[r.Worker]
		if w == nil {
			w = &worker{Name: r.Worker, Latest: r.StartedAt}
			known[r.Worker] = w
			content.Workers = append(content.Workers, w)
		}
		w.Made = append(w.Made, r)
		if r.Look == "lit" {
			w.Now = append(w.Now, r)
		}
	}
	slices.SortFunc(content.Workers, func(a, b *worker) int { return cmp.Compare(a.Name, b.Name) })
	content.Summary = summarize(table, content.Runs, content.Workers, readAt.AsTime(), authority.Reader(ctx))
	return page{Title: "Execution", ReadAt: readAt, Name: "execution", Content: content}, nil
}

func (p pages) items(ctx context.Context, limit int32) (*knowledgev1.ListItemsResponse, error) {
	response, err := p.Knowledge.ListItems(ctx, connect.NewRequest(&knowledgev1.ListItemsRequest{Limit: limit}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

type knowledgePage struct {
	*knowledgev1.ListItemsResponse
	Learned learnedBoard
	// Largest says that the table has both items that are the largest.
	Largest bool
	// Lessons is how many are kept, unless LessonsUnread says that it is not known.
	Lessons       int
	LessonsUnread bool
	Recurring     recurringBoard
	// Breaking is nil for a reader.
	Breaking *breakingBoard
}

func (p pages) knowledge(ctx context.Context, _ *http.Request) (page, error) {
	items, err := p.items(ctx, tableRows)
	if err != nil {
		return page{}, err
	}
	listed := func(name string) bool {
		return slices.ContainsFunc(items.Items, func(item *knowledgev1.VersionSummary) bool { return item.GetRef().GetItem() == name })
	}
	content := knowledgePage{ListItemsResponse: items, Largest: listed(project.Documents) && listed(project.Help)}
	// All that follows the table's items waits learnWait in all. What is quick to
	// read comes first, with half of it at most, so that comparing has the rest.
	wait, cancel := context.WithTimeout(ctx, learnWait)
	defer cancel()
	quick, done := context.WithTimeout(wait, learnWait/2)
	defer done()
	content.Recurring = p.recurring(quick)
	kept, keptAt, counted := p.keptLessons(quick)
	content.Lessons, content.LessonsUnread = len(kept), !counted
	switch {
	case authority.Reader(ctx):
	case !counted:
		content.Breaking = &breakingBoard{Unread: true}
	default:
		content.Breaking = p.breaking(quick, kept, keptAt)
	}
	content.Learned = p.learned(wait)
	return page{Title: "Knowledge", ReadAt: items.GetReadAt(), Name: "knowledge", Content: content}, nil
}

type itemPage struct {
	*knowledgev1.Version
	Text     string
	Versions []*knowledgev1.VersionSummary
}

// item shows one version of an item, or the latest.
func (p pages) item(ctx context.Context, r *http.Request) (page, error) {
	name := r.URL.Query().Get("name")
	version, err := strconv.ParseInt(cmp.Or(r.URL.Query().Get("version"), "0"), 10, 32)
	if err != nil {
		return page{}, connect.NewError(connect.CodeNotFound, err)
	}
	found, err := p.Knowledge.GetVersion(ctx, connect.NewRequest(&knowledgev1.GetVersionRequest{Item: name, Version: int32(version)}))
	if err != nil {
		return page{}, err
	}
	versions, err := p.Knowledge.ListVersions(ctx, connect.NewRequest(&knowledgev1.ListVersionsRequest{Item: name}))
	if err != nil {
		return page{}, err
	}
	shown := found.Msg.Version
	return page{Title: name, ReadAt: versions.Msg.ReadAt, Name: "item", Content: itemPage{
		Version: shown, Text: show.Value(shown.Value), Versions: versions.Msg.Versions,
	}}, nil
}

func itemLink(ref *knowledgev1.Ref) string {
	return "/item?" + url.Values{"name": {ref.GetItem()}, "version": {strconv.Itoa(int(ref.GetVersion()))}}.Encode()
}

func (p pages) latestViews(ctx context.Context, limit int32) (*viewv1.ListViewsResponse, error) {
	response, err := p.Views.ListViews(ctx, connect.NewRequest(&viewv1.ListViewsRequest{Limit: limit}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func (p pages) views(ctx context.Context, _ *http.Request) (page, error) {
	views, err := p.latestViews(ctx, tableRows)
	return page{Title: "Views", ReadAt: views.GetReadAt(), Name: "views", Content: views}, err
}

type viewPage struct {
	*viewv1.View
	InputText, ValueText string
}

func (p pages) view(ctx context.Context, r *http.Request) (page, error) {
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil {
		return page{}, connect.NewError(connect.CodeNotFound, err)
	}
	found, err := p.Views.GetView(ctx, connect.NewRequest(&viewv1.GetViewRequest{Id: id}))
	if err != nil {
		return page{}, err
	}
	v := found.Msg.View
	return page{Title: "View " + strconv.FormatInt(id, 10), ReadAt: found.Msg.ReadAt, Name: "view", Content: viewPage{
		View: v, InputText: show.Value(v.Input), ValueText: show.Value(v.Value),
	}}, nil
}
