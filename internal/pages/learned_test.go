package pages_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/project"
)

// past is one stored version of the project documents.
type past struct {
	files     map[string]any
	day       time.Time
	unchecked bool       // No reconciliation confirmed it.
	strange   *anypb.Any // A value in another form, in place of the files.
	revision  string
	pending   bool // Its check has not ended.
}

// archive is Knowledge that holds versions of the project documents.
type archive struct {
	knowledgev1connect.KnowledgeServiceClient
	versions            []past // The first is version 1.
	latest              atomic.Int32
	listFails, getFails bool
	deadlineAt          int32
	brokenAt            int32 // The version that cannot be read.
	read                []int32
	// helped says that the record of who helped is an item too.
	helped bool
	// A reading of the version heldAt says so on held, and waits for release.
	heldAt        int32
	held, release chan struct{}
	// ends ends the reading of a page while a check that fails is asked for.
	ends func()
}

func archived(versions ...past) *archive {
	a := &archive{versions: versions}
	for i := range a.versions {
		if a.versions[i].revision == "" {
			a.versions[i].revision = fmt.Sprintf("%040d", i+1)
		}
	}
	a.latest.Store(int32(len(versions)))
	return a
}

func (a *archive) ListItems(_ context.Context, r *connect.Request[knowledgev1.ListItemsRequest]) (*connect.Response[knowledgev1.ListItemsResponse], error) {
	latest := a.latest.Load()
	response := &knowledgev1.ListItemsResponse{Total: 1}
	if r.Msg.Prefix == project.Documents {
		if a.listFails {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
		}
		if latest == 0 {
			return connect.NewResponse(&knowledgev1.ListItemsResponse{}), nil
		}
	}
	summary := &knowledgev1.VersionSummary{Ref: &knowledgev1.Ref{Item: project.Documents, Version: latest}, RecordedAt: timestamppb.New(noon)}
	if latest > 0 {
		summary.Source = &knowledgev1.Source{Revision: a.versions[latest-1].revision}
	}
	response.Items = []*knowledgev1.VersionSummary{summary}
	if a.helped && r.Msg.Prefix == "" {
		response.Total = 2
		response.Items = append(response.Items, &knowledgev1.VersionSummary{Ref: &knowledgev1.Ref{Item: project.Help, Version: 1}, RecordedAt: timestamppb.New(noon)})
	}
	return connect.NewResponse(response), nil
}

func (a *archive) GetVersion(_ context.Context, r *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	version := r.Msg.Version
	a.read = append(a.read, version)
	if version == a.heldAt {
		a.held <- struct{}{}
		<-a.release
	}
	if version == a.deadlineAt {
		return nil, connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded)
	}
	if a.getFails || version == a.brokenAt {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	stored := a.versions[version-1]
	value := stored.strange
	if value == nil {
		files, err := structpb.NewStruct(stored.files)
		if err != nil {
			return nil, err
		}
		if value, err = anypb.New(files); err != nil {
			return nil, err
		}
	}
	return connect.NewResponse(&knowledgev1.GetVersionResponse{Version: &knowledgev1.Version{
		Value: value, Source: &knowledgev1.Source{Revision: stored.revision}, RecordedAt: timestamppb.New(stored.day),
	}}), nil
}

// reconciled is a scheduler that knows which versions were checked.
type reconciled struct {
	changing
	of *archive
	// failsAt is the version whose check cannot be read.
	failsAt int
}

func (c reconciled) Get(_ context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	parts := strings.Split(r.Msg.Id, "-") // docs, the revision, and the version seen.
	for i, stored := range c.of.versions {
		if stored.revision != parts[1] {
			continue
		}
		if i+1 == c.failsAt {
			if c.of.ends != nil {
				c.of.ends()
			}
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
		}
		if stored.unchecked || parts[2] != strconv.Itoa(i) {
			break
		}
		if stored.pending {
			return connect.NewResponse(&taskv1.GetResponse{Task: &taskv1.Task{}}), nil
		}
		value, err := anypb.New(&reviewv1.ReconcileDocumentsResponse{Ref: &knowledgev1.Ref{Item: project.Documents, Version: int32(i + 1)}})
		if err != nil {
			return nil, err
		}
		return connect.NewResponse(&taskv1.GetResponse{Task: &taskv1.Task{
			Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: value}},
		}}), nil
	}
	return nil, connect.NewError(connect.CodeNotFound, errors.New("no such task"))
}

func archiveHandler(a *archive, failsAt int) http.Handler {
	api := around(reconciled{changing: changing{tree: []*taskv1.Task{}}, of: a, failsAt: failsAt})
	api.Knowledge = a
	return pages.Handler(api, "denden", "", slog.New(slog.DiscardHandler))
}

func knowledgeRead(ctx context.Context, t *testing.T, handler http.Handler, login string) string {
	t.Helper()
	request, answer := httptest.NewRequestWithContext(ctx, http.MethodGet, "/knowledge", http.NoBody), httptest.NewRecorder()
	if login != "" {
		request.Header.Set("Tailscale-User-Login", login)
	}
	handler.ServeHTTP(answer, request)
	body := answer.Body.String()
	if answer.Code != http.StatusOK || !strings.Contains(body, "The stored record") || strings.Contains(body, "secret") {
		t.Fatalf("status = %d, want the page with its table and no detail:\n%s", answer.Code, body)
	}
	return body
}

func lacks(t *testing.T, body string, unwanted ...string) {
	t.Helper()
	for _, not := range unwanted {
		if strings.Contains(body, not) {
			t.Errorf("the page shows %q:\n%s", not, body)
		}
	}
}

// files are the documents of a version, from pairs of a path and a text.
func files(pairs ...string) map[string]any {
	all := map[string]any{}
	for i := 0; i < len(pairs); i += 2 {
		all[pairs[i]] = pairs[i+1]
	}
	return all
}

func TestKnowledgeBeginsWithWhatWasLearned(t *testing.T) {
	t.Parallel()
	const (
		guide    = "# Guide\n\n## Delivery\n\nLand by pull request.\n"
		newGuide = "# Guide\n\n## Delivery\n\nLand by a second pull request.\n\n## Safety\n\nBe safe.\n"
		design   = "<a name=\"tasks\"></a>\n## Tasks\n\nA task is done.\n"
		reworded = "<a name=\"tasks\"></a>\n## Work items\n\nA task is finished.\n"
		mapped   = reworded + "\n<a name=\"map\"></a>\n## A **map** of work\n\nSee [the map](x.md) of <work>.\n\n```\n## not a heading\n```\n"
		reviews  = "# Reviews\n\n## First\n\nFine.\n"
		more     = reviews + "\n## Second\n\nFound a hole.\n"
		retro    = "# Retrospective\n\nWhat happened.\n"
		one      = "{\n\"a\": 1\n}\n"
		two      = "{\n\"a\": 2\n}\n"
		agents   = "AGENTS.md"
		config   = ".denden/project.json"
		designAt = "docs/design.md"
		reviewAt = "docs/design-reviews.md"
		retroAt  = "docs/retrospective-x.md"
	)
	a := archived(
		past{day: daysAgo(3), files: files(agents, guide, config, one, designAt, design, reviewAt, reviews, "README.md", "old")},
		past{day: daysAgo(2), files: files(agents, guide, config, one, designAt, reworded, reviewAt, reviews, "README.md", "new")},
		past{day: daysAgo(1), files: files(agents, newGuide, config, one, designAt, mapped, reviewAt, reviews)},
		past{day: noon, files: files(agents, newGuide, config, two, designAt, mapped, reviewAt, more, retroAt, retro)},
		past{day: daysAgo(-1), files: files(agents, newGuide, designAt, mapped, reviewAt, more)},
	)
	handler := archiveHandler(a, 0)
	body := knowledgeRead(t.Context(), t, handler, "")
	lines := []string{
		summary("a: gone, was 2", "Changed rule, in .denden/project.json"),
		summary("a: from 1 to 2", "Changed rule, in .denden/project.json"),
		summary("Found a hole.", "Finding from a review, in Second"),
		summary("What happened.", "Finding from a review, in Retrospective"),
		summary("Land by a second pull request.", "Changed rule, in Delivery and 1 more"),
		summary("See the map of &lt;work&gt;.", "What Denden does, in A map of work"),
	}
	shows(t, body, lines...)
	shows(t, body,
		"What Denden learned lately", "<h3>2026-12-26 UTC</h3>",
		"<li>Safety</li>", "<p>Land by a second pull request.</p>", "<p>Be safe.</p>",
		"<p>See the map of &lt;work&gt;.</p>", "<p>## not a heading</p>", "<p>a: from 1 to 2</p>",
		`href="/item?name=project%2Fdavecarr1024%2Fdenden%2Fdocuments&amp;version=3"`,
		`href="https://github.com/davecarr1024/denden/commit/`+fmt.Sprintf("%040d", 3)+`"`,
		"not proof that it works", "No lesson is kept yet. The first comes with the next repaired check.", "1 item.</p>",
	)
	lacks(t, body, "The largest are")
	for i := 1; i < len(lines); i++ {
		if strings.Index(body, lines[i-1]) > strings.Index(body, lines[i]) {
			t.Errorf("%q is not before %q", lines[i-1], lines[i])
		}
	}
	lacks(t, body, "Work items", "2026-12-25", " · 2026-", "in not a heading", "Finding from a review, in docs/", "not compared yet", "is left out", "unused", "The rest is in")
	if count := strings.Count(body, `<details data-fold="learned `); count != len(lines) {
		t.Errorf("%d lines, want %d", count, len(lines))
	}

	a.read = nil
	shows(t, knowledgeRead(t.Context(), t, handler, ""), lines...)
	if len(a.read) > 0 {
		t.Errorf("a second reading asks for the versions %v", a.read)
	}
}

func TestTheLargestItemsAreNamedWhenBothAreThere(t *testing.T) {
	t.Parallel()
	a := archived(past{day: noon, files: files()})
	a.helped = true
	shows(t, knowledgeRead(t.Context(), t, archiveHandler(a, 0), ""), "2 items. The largest are")
}

func TestAFindingThatIsGoneOrMovedIsNone(t *testing.T) {
	t.Parallel()
	const (
		first  = "## First\n\nFine.\n"
		second = "## Second\n\nFound a hole.\n"
		retro  = "docs/retrospective-x.md"
		review = "docs/design-reviews.md"
	)
	a := archived(
		past{day: noon, files: files(review, first+"\n"+second, retro, first+"\n"+second)},
		past{day: noon, files: files(review, second+"\n"+first, retro, first+"\n"+second)},
		past{day: noon, files: files(review, second, retro, second)},
	)
	body := knowledgeRead(t.Context(), t, archiveHandler(a, 0), "")
	shows(t, body, "No change of this kind in the stored versions.")
	lacks(t, body, `data-fold="learned `)
}

func TestAReadingThatCannotCompareShowsWhatIsKept(t *testing.T) {
	t.Parallel()
	rule := func(text string) map[string]any { return files("AGENTS.md", "## Rule\n\n"+text+"\n") }
	a := archived(past{day: noon, files: rule("One.")}, past{day: noon, files: rule("Two.")}, past{day: noon, files: rule("Three.")})
	a.latest.Store(2)
	a.heldAt, a.held, a.release = 3, make(chan struct{}), make(chan struct{})
	handler := archiveHandler(a, 0)
	shows(t, knowledgeRead(t.Context(), t, handler, ""), "<p>Two.</p>")

	a.latest.Store(3)
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/knowledge", http.NoBody)
	done := make(chan struct{})
	go func() {
		defer close(done)
		handler.ServeHTTP(httptest.NewRecorder(), request)
	}()
	<-a.held
	// Another reading that has no time left does not wait for the first.
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	shows(t, knowledgeRead(gone, t, handler, ""), "<p>Two.</p>", "not compared yet")
	close(a.release)
	<-done
}

func TestTheStartOfANewTextIsShown(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 700) // One word, which can only be cut inside.
	a := archived(
		past{day: noon, files: files("AGENTS.md", "Intro.\n")},
		past{day: noon, files: files("AGENTS.md", "Intro.\n\n## Long\n\n"+long+"\n\n## After\n\nunseen words\n")},
	)
	body := knowledgeRead(t.Context(), t, archiveHandler(a, 0), "")
	shows(t, body, summary(long[:160]+"…", "Changed rule, in Long and 1 more"), "<p>"+long[:600]+"…</p>", "<li>After</li>", "The rest is in the stored version")
	lacks(t, body, long[:601], "unseen words")
}

func TestTheFirstVersionAloneGivesNoLine(t *testing.T) {
	t.Parallel()
	a := archived(past{day: noon, files: files("AGENTS.md", "## Rule\n\nOne.\n")})
	handler := archiveHandler(a, 0)
	for range 2 {
		body := knowledgeRead(t.Context(), t, handler, "")
		shows(t, body, "No change of this kind in the stored versions.")
		lacks(t, body, `data-fold="learned `)
	}
	if len(a.read) != 1 {
		t.Errorf("read the versions %v, want the first once", a.read)
	}
}

func TestOlderVersionsAreComparedAFewAtATime(t *testing.T) {
	t.Parallel()
	var versions []past
	for i := range 12 {
		versions = append(versions, past{day: noon, files: files("AGENTS.md", fmt.Sprintf("## Rule\n\nStep %d.\n", i))})
	}
	a := archived(versions...)
	handler := archiveHandler(a, 0)
	for _, page := range []struct {
		latest       int32
		reads, lines int
		partial      bool
	}{
		{8, 5, 4, true},
		{12, 5, 8, true},
		{12, 3, 11, false}, // The last one read before is held.
		{12, 0, 11, false},
	} {
		a.latest.Store(page.latest)
		a.read = nil
		body := knowledgeRead(t.Context(), t, handler, "")
		lines := strings.Count(body, `<details data-fold="learned `) - strings.Count(body, `<details data-fold="learned older"`)
		if len(a.read) != page.reads || lines != page.lines || strings.Contains(body, "not compared yet") != page.partial {
			t.Errorf("read %v and shows %d lines, want %+v:\n%s", a.read, lines, page, body)
		}
		if page.lines > 10 {
			shows(t, body, "<summary>1 older</summary>")
		} else {
			lacks(t, body, `data-fold="learned older"`)
		}
	}
}

func TestAVersionThatCannotBeUsedIsLeftOut(t *testing.T) {
	t.Parallel()
	strange, err := anypb.New(&taskv1.Task{})
	if err != nil {
		t.Fatal(err)
	}
	rule := func(text string) map[string]any { return files("AGENTS.md", "## Rule\n\n"+text+"\n") }
	a := archived(
		past{day: noon, files: rule("One.")},
		past{day: noon, files: rule("Sneaked."), unchecked: true},
		past{day: noon, strange: strange},
		past{day: noon, files: rule("Four."), revision: "abc123"}, // No whole name of a commit.
		past{day: noon, files: rule("Sneaked last."), unchecked: true},
	)
	handler := archiveHandler(a, 0)
	for range 2 {
		body := knowledgeRead(t.Context(), t, handler, "")
		shows(t, body, summary("Four.", "Changed rule, in Rule"), "<p>Four.</p>", "version=4", "is left out")
		lacks(t, body, "Sneaked", "Commit on GitHub")
	}
}

func TestKnowledgeSaysWhatItCannotRead(t *testing.T) {
	t.Parallel()
	const unreadable = "Denden cannot read the project documents now."
	for name, test := range map[string]struct {
		change  func(*archive)
		failsAt int
		says    string
	}{
		"the list":            {func(a *archive) { a.listFails = true }, 0, unreadable},
		"a version":           {func(a *archive) { a.getFails = true }, 0, "is left out"},
		"the latest check":    {func(*archive) {}, 2, unreadable},
		"an older check":      {func(*archive) {}, 1, "is left out"},
		"a version too slow":  {func(a *archive) { a.deadlineAt = 1 }, 0, "Older versions are not compared yet."},
		"nothing synced":      {func(a *archive) { a.latest.Store(0) }, 0, "The project documents have not been synced yet."},
		"the latest too slow": {func(a *archive) { a.deadlineAt = 2 }, 0, "None found so far."},
	} {
		a := archived(past{day: noon, files: files()}, past{day: noon, files: files()})
		test.change(a)
		body := knowledgeRead(t.Context(), t, archiveHandler(a, test.failsAt), "")
		if !strings.Contains(body, test.says) || !strings.Contains(body, "data-item=") && name != "nothing synced" {
			t.Errorf("%s: want %q and the table:\n%s", name, test.says, body)
		}
	}
	// A page whose time ends while it compares is read on by the next.
	gone, cancel := context.WithCancel(t.Context())
	defer cancel()
	a := archived(past{day: noon, files: files()})
	a.ends = cancel
	shows(t, knowledgeRead(gone, t, archiveHandler(a, 1), ""), "None found so far.", "not compared yet")
}

// summary is a closed line: what is new, and below it in small what and where.
func summary(said, where string) string {
	return "<summary>" + said + `<br><small class="why">` + where + "</small></summary>"
}

// compared is the page after one change of one document.
func compared(t *testing.T, path, before, after string) string {
	t.Helper()
	a := archived(past{day: noon, files: files(path, before)}, past{day: noon, files: files(path, after)})
	return knowledgeRead(t.Context(), t, archiveHandler(a, 0), "")
}

func TestALineSaysWhatIsNew(t *testing.T) {
	t.Parallel()
	const agents, config = "AGENTS.md", ".denden/project.json"
	for name, test := range map[string]struct {
		path, before, after, said, where string
	}{
		"a sentence in the middle": {
			agents, "## Rule\n\nKeep it. Ask once, e.g. today. Then go.\n", "## Rule\n\nKeep it. Ask **twice**, e.g. `today`. Then go.\n",
			"Ask twice, e.g. today.", "Changed rule, in Rule",
		},
		"an item of a list": {
			agents, "## Rule\n\n- One.\n- Two.\n", "## Rule\n\n- One.\n- [Three](x.md).\n", "Three.", "Changed rule, in Rule",
		},
		"a table": {
			agents, "## Rule\n\n| Measure | Limit |\n|---|---|\n| Speed | 1 |\n", "## Rule\n\n| Measure | Limit |\n|---|---|\n| Speed | 2 |\n",
			"Speed — Limit: 2", "Changed rule, in Rule",
		},
		"a block of code": {
			agents, "## Rule\n\n```\nmake unit\n```\n", "## Rule\n\n```\nmake all\n```\n", "make all", "Changed rule, in Rule",
		},
		"a heading without text": {
			agents, "## Rule\n\nOne.\n", "## Rule\n\nOne.\n\n## Not `yet`\n", "Not yet", "Changed rule, in Not `yet`",
		},
		"before the first heading": {
			agents, "Intro.\n\n## Rule\n\nOne.\n", "Welcome.\n\n## Rule\n\nTwo.\n", "Welcome.", "Changed rule, in AGENTS.md and 1 more",
		},
		"text taken out": {
			agents, "## Rule\n\nOne. Two. Three.\n", "## Rule\n\nOne. Three.\n", "Taken out: Two.", "Changed rule, in Rule",
		},
		"a section taken out": {
			agents, "## Rule\n\nOne.\n\n## Old\n\nGone now.\n", "## Rule\n\nOne.\n", "Taken out: Gone now.", "Changed rule, in Old",
		},
		"one of two copies taken out": {
			agents, "## A\n\nAsk first.\n\n## B\n\nAsk first.\n", "## A\n\n## B\n\nAsk first.\n", "Taken out: Ask first.", "Changed rule, in A",
		},
		"an item moved to another section": {
			agents, "## Allowed\n\n- Read.\n- Delete.\n\n## Forbidden\n\n- Push.\n", "## Allowed\n\n- Read.\n\n## Forbidden\n\n- Push.\n- Delete.\n",
			"Now here: Delete.", "Changed rule, in Forbidden and 1 more",
		},
		"sections in another order": {
			agents, "## A\n\nOne.\n\n## B\n\nTwo.\n", "## B\n\nTwo.\n\n## A\n\nOne.\n",
			"Only the order or layout changed", "Changed rule, in AGENTS.md",
		},
		"a setting that is changed": {
			config, `{"planning": {"daily": 1}}`, `{"planning": {"daily": 3}}`, "planning, daily: from 1 to 3", "Changed rule, in " + config,
		},
		"a setting that is new": {
			config, `{}`, `{"planning": {"daily": 3}}`, "planning, daily: new, 3", "Changed rule, in " + config,
		},
		"a setting that is gone": {
			config, `{"planning": {"daily": 3}}`, `{}`, "planning, daily: gone, was 3", "Changed rule, in " + config,
		},
		"settings in another order": {
			config, `{"a": ["x", "y"]}`, `{"a": ["y", "x"]}`, "Only the order or layout changed", "Changed rule, in " + config,
		},
		"no valid JSON": {
			config, "{\n\"a\": 1\n}\n", "{\n\"a\": 2,\nbroken\n", "&#34;a&#34;: 2,", "Changed rule, in " + config,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			shows(t, compared(t, test.path, test.before, test.after), summary(test.said, test.where))
		})
	}
}

func TestSettingsAreToldByName(t *testing.T) {
	t.Parallel()
	long := "https://" + strings.Repeat("a", 70)
	body := compared(t, ".denden/project.json",
		`{"approval": [{"step": "rule", "files": ["x/"]}], "owner": {"files": ["a/", "b/"], "origin": "short"}, "planning": {"daily": 1, "old": true}}`,
		`{"approval": [{"step": "rule", "files": ["x/", "y/"]}], "landing": {"by": "denden"}, "owner": {"files": ["b/", "c/"], "origin": "`+long+`"}, "planning": {"daily": 1, "old": true}}`)
	shows(t, body,
		summary("approval, 1, files: added y/", "Changed rule, in .denden/project.json and 3 more"),
		"<p>landing, by: new, denden</p>", "<p>owner, files: added c/; taken out a/</p>",
		"<p>owner, origin: from short to a value too long to show</p>", "The rest is in the stored version")
	lacks(t, body, long, "planning, ")
}

func TestTheRestOfASettingIsInTheVersionThatHasIt(t *testing.T) {
	t.Parallel()
	const config = ".denden/project.json"
	long := `"` + strings.Repeat("a", 70) + `"`
	for name, test := range map[string]struct{ before, after, version string }{
		"gone":             {`{"x": ` + long + `}`, `{}`, "version=1"},
		"made short":       {`{"x": ` + long + `}`, `{"x": 1}`, "version=1"},
		"out of a list":    {`{"x": [` + long + `, 1]}`, `{"x": [1]}`, "version=1"},
		"new":              {`{}`, `{"x": ` + long + `}`, "version=2"},
		"into a list":      {`{"x": [1]}`, `{"x": [1, ` + long + `]}`, "version=2"},
		"one new one gone": {`{"x": ` + long + `}`, `{"y": ` + long + `}`, "version=2"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			shows(t, compared(t, config, test.before, test.after), test.version+`">The rest is in the stored version</a>`)
		})
	}
}

func TestLinesThatDifferOnlyInWhatIsHiddenStayTwo(t *testing.T) {
	t.Parallel()
	setting := func(letter string) map[string]any {
		return files(".denden/project.json", `{"x": "`+strings.Repeat(letter, 70)+`"}`)
	}
	a := archived(past{day: noon, files: setting("a")}, past{day: noon, files: setting("b")}, past{day: noon, files: setting("c")})
	shows(t, knowledgeRead(t.Context(), t, archiveHandler(a, 0), ""),
		`data-fold="learned 3 .denden/project.json"`, `data-fold="learned 2 .denden/project.json"`)
}

func TestAnOpenedLineEndsAtTheEndOfASentence(t *testing.T) {
	t.Parallel()
	words := "Word" + strings.Repeat(" word", 199)
	body := compared(t, "AGENTS.md", "## Rule\n", "## Rule\n\nA short one. "+words+".\n")
	shows(t, body, "<p>A short one.</p>", "The rest is in the stored version")
	lacks(t, body, "word word")

	body = compared(t, "AGENTS.md", "## Rule\n", "## Rule\n\n"+words+".\n")
	shows(t, body, summary("Word"+strings.Repeat(" word", 31)+"…", "Changed rule, in Rule"), "word word…</p>")
	lacks(t, body, "wor…")

	// What was taken out is in the version before.
	body = compared(t, "AGENTS.md", "## Rule\n\nStays. "+words+".\n", "## Rule\n\nStays.\n")
	shows(t, body, "<p>Taken out:</p>", "version=1\">The rest is in the stored version</a>")
}

func TestASectionThatMovedIsNotNew(t *testing.T) {
	t.Parallel()
	const moved, design, watching = "<a name=\"moved\"></a>\n## Moved\n\n", "docs/design.md", "docs/watching.md"
	a := archived(
		past{day: noon, files: files(design, moved+"Before.\n\n## Other\n\nStays.\n", watching, "## Watch\n\nW.\n")},
		past{day: noon, files: files(design, "## Other\n\nStays.\n", watching, "## Watch\n\nW.\n\n"+moved+"After.\n")},
		past{day: noon, files: files(design, "## Other\n\nStays.\n\n"+moved+"After.\n", watching, "## Watch\n\nW.\n")},
	)
	shows(t, knowledgeRead(t.Context(), t, archiveHandler(a, 0), ""), "No change of this kind in the stored versions.")
}

func TestLinesThatReadTheSameAreOne(t *testing.T) {
	t.Parallel()
	rule := func(text string) map[string]any { return files("AGENTS.md", "## Rule\n\n"+text+"\n") }
	a := archived(
		past{day: daysAgo(3), files: rule("One.")}, past{day: daysAgo(2), files: rule("Two.")},
		past{day: daysAgo(1), files: rule("One.")}, past{day: noon, files: rule("Two.")},
	)
	body := knowledgeRead(t.Context(), t, archiveHandler(a, 0), "")
	shows(t, body, `data-fold="learned 4 AGENTS.md"`, `data-fold="learned 3 AGENTS.md"`)
	lacks(t, body, `data-fold="learned 2 AGENTS.md"`)
}

func TestAVersionWhoseCheckHasNotEndedIsAskedForAgain(t *testing.T) {
	t.Parallel()
	rule := func(text string) map[string]any { return files("AGENTS.md", "## Rule\n\n"+text+"\n") }
	a := archived(past{day: noon, files: rule("One.")}, past{day: noon, files: rule("Two."), pending: true}, past{day: noon, files: rule("Three.")})
	handler := archiveHandler(a, 0)
	body := knowledgeRead(t.Context(), t, handler, "")
	shows(t, body, "not compared yet")
	lacks(t, body, `data-fold="learned `, "is left out")

	a.versions[1].pending = false
	body = knowledgeRead(t.Context(), t, handler, "")
	shows(t, body, summary("Three.", "Changed rule, in Rule"), summary("Two.", "Changed rule, in Rule"))
	lacks(t, body, "not compared yet", "is left out")
}

func TestAVersionIsNotReadAgainWhileAnOlderOneWaits(t *testing.T) {
	t.Parallel()
	rule := func(text string) map[string]any { return files("AGENTS.md", "## Rule\n\n"+text+"\n") }
	versions := func() []past {
		return []past{{day: noon, files: rule("One.")}, {day: noon, files: rule("Two.")}, {day: noon, files: rule("Three.")}}
	}
	pending, broken := archived(versions()...), archived(versions()...)
	pending.versions[1].pending = true
	broken.brokenAt = 2
	for name, test := range map[string]struct {
		a     *archive
		again []int32 // What each later view reads.
		ends  func()
		after []int32 // What the view after the wait reads.
	}{
		// Version 1 was compared with nothing, so its text is not held.
		"a check that has not ended":    {pending, nil, func() { pending.versions[1].pending = false }, []int32{1}},
		"a version that cannot be read": {broken, []int32{2}, func() { broken.brokenAt = 0 }, []int32{2, 1}},
	} {
		handler := archiveHandler(test.a, 0)
		views := func(want []int32) string {
			t.Helper()
			test.a.read = nil
			body := knowledgeRead(t.Context(), t, handler, "")
			if !slices.Equal(test.a.read, want) {
				t.Errorf("%s: read the versions %v, want %v", name, test.a.read, want)
			}
			return body
		}
		views([]int32{3, 2, 1})
		for range 3 {
			lacks(t, views(test.again), `data-fold="learned `)
		}
		test.ends()
		shows(t, views(test.after), summary("Three.", "Changed rule, in Rule"), summary("Two.", "Changed rule, in Rule"))
		views(nil)
	}
}

func TestAVersionThatCannotBeReadHidesNoOtherLine(t *testing.T) {
	t.Parallel()
	var versions []past
	for i := range 6 {
		versions = append(versions, past{day: noon, files: files("AGENTS.md", fmt.Sprintf("## Rule\n\nStep %d.\n", i))})
	}
	a := archived(versions...)
	a.brokenAt = 3
	handler := archiveHandler(a, 0)
	body := knowledgeRead(t.Context(), t, handler, "")
	shows(t, body, "<p>Step 5.</p>", "<p>Step 4.</p>", "<p>Step 1.</p>", "is left out", "not compared yet")
	lacks(t, body, "<p>Step 3.</p>", "cannot read the project documents now")

	a.brokenAt = 0
	body = knowledgeRead(t.Context(), t, handler, "")
	shows(t, body, "<p>Step 3.</p>", "<p>Step 2.</p>")
	lacks(t, body, "is left out", "not compared yet")

	// Where nothing can be read, a page gives up after a few.
	down := archived(versions...)
	down.getFails = true
	shows(t, knowledgeRead(t.Context(), t, archiveHandler(down, 0), ""), "None found so far.", "is left out")
	if len(down.read) != 4 {
		t.Errorf("read the versions %v, want four", down.read)
	}
}

func TestAReaderIsToldNothingOfWhatWasLearned(t *testing.T) {
	t.Parallel()
	a := archived(
		past{day: noon, files: files("AGENTS.md", "## Rule\n\nOne.\n")},
		past{day: noon, files: files("AGENTS.md", "## Rule\n\nKept back.\n")},
	)
	handler := authority.Entrance(authority.Only([]string{"ann"}))(archiveHandler(a, 0))
	const refusal = "Only who may act here sees what the project documents say."
	shows(t, knowledgeRead(t.Context(), t, handler, "eve"), refusal)
	if len(a.read) > 0 {
		t.Errorf("a reader has the versions %v read", a.read)
	}
	shows(t, knowledgeRead(t.Context(), t, handler, "ann"), "Kept back.")
	body := knowledgeRead(t.Context(), t, handler, "eve")
	shows(t, body, refusal)
	lacks(t, body, "Kept back.")
}
