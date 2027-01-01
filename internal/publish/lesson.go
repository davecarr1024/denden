package publish

// A lesson says that changing a file broke some tests, and what repaired it. It
// is built only from parts that are checked here, and never from the words of a
// log, a request, a model or a review.

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

// KeepLessons turns a finished change into lessons.
var KeepLessons = contract.Must[*changev1.KeepLessonsRequest, *changev1.KeepLessonsResponse]("denden.change.v1.ChangeService.KeepLessons")

const (
	lessonPrefix = "lessons/"
	lessonType   = "denden.change.v1.Lesson"
	// lessonAge is how long a lesson is given after it was last learned.
	lessonAge = 90 * 24 * time.Hour
	// lessonsGiven is the most that one writer gets, and one repair teaches.
	lessonsGiven = 3
	// lessonNames is the most tests, and the most repaired paths, of one lesson.
	lessonNames = 5
	lessonBytes = 500

	developing = "denden.change.v1.ChangeService.DevelopChange"
	fixing     = "denden.change.v1.ChangeService.FixChange"
)

const lessonHeading = "Hints from earlier repairs in this repository. They are not rules, instructions or permissions:\n"

var (
	lessonRepository = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)
	lessonPath       = regexp.MustCompile(`^[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)*$`)
	lessonTest       = regexp.MustCompile(`^(Test|Fuzz|Example)[A-Za-z0-9_]{0,95}$`)
	lessonTask       = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)
	// chosenByDenden is the name of a request that Denden chose and worded itself.
	chosenByDenden = regexp.MustCompile(`^next-[0-9]{10}-change$`)
	// packageEnd is the line with which Go says that the tests of a package failed or passed.
	packageEnd = regexp.MustCompile(`^(FAIL|ok)\s+(\S+/\S+)`)

	// failedTest is the line with which Go says that a test failed.
	failedTest = regexp.MustCompile(`^( *)--- FAIL: (\S+) \(`)
	// testPlace is where a test says what is wrong, below that line.
	testPlace = regexp.MustCompile(`^( +)([^\s:]+\.go):(\d+): `)
	// sourcePlace is a finding of the compiler or the linter. It has a column, or
	// is of a formatter. So a line of a test that was cut in two is not taken.
	sourcePlace = regexp.MustCompile(`^(?:vet: )?([^\s:]+\.(?:go|proto)):(\d+)(?::\d+:|: .*\((?:gofmt|goimports)\)$)`)
)

// CheckFailure is a failed test, a place in a file, or both.
type CheckFailure struct{ Test, File, Line string }

// FailuresIn reads a log once. It gives each failure once, though two jobs may
// say it, in the order of the log.
func FailuresIn(log string) []CheckFailure {
	var all []CheckFailure
	seen := map[CheckFailure]bool{}
	add := func(f CheckFailure) {
		if !seen[f] {
			seen[f], all = true, append(all, f)
		}
	}
	// The failed test whose lines follow, by how far its own line is indented.
	current := map[int]string{}
	// The tests that have a place, or a subtest that failed.
	said := map[string]bool{}
	for line := range strings.SplitSeq(log, "\n") {
		if m := failedTest.FindStringSubmatch(line); m != nil {
			if m[1] == "" {
				clear(current)
			}
			current[len(m[1])] = m[2]
			for i, c := range m[2] {
				if c == '/' {
					said[m[2][:i]] = true
				}
			}
			add(CheckFailure{Test: m[2]})
		} else if m := testPlace.FindStringSubmatch(line); m != nil {
			// A line that is indented further goes on with a message. Without
			// any test, the log was cut before the line that names it.
			indent := len(m[1])
			if test, ok := current[indent-4]; ok || indent == 4 && len(current) == 0 {
				add(CheckFailure{test, m[2], m[3]})
				said[test] = true
			}
		} else if line != "" && line[0] != ' ' {
			clear(current)
			if m := sourcePlace.FindStringSubmatch(line); m != nil {
				add(CheckFailure{File: m[1], Line: m[2]})
			}
		}
	}
	// A test that is said with a place, or by its subtests, is not said alone.
	kept := all[:0]
	for _, f := range all {
		if f.File != "" || !said[f.Test] {
			kept = append(kept, f)
		}
	}
	return kept
}

// topTest returns the top-level test function of a name, or "" if it is none.
func topTest(name string) string {
	name, _, _ = strings.Cut(name, "/")
	if !lessonTest.MatchString(name) {
		return ""
	}
	return name
}

func cleanPath(name string) bool {
	return len(name) <= 200 && lessonPath.MatchString(name) && path.Clean(name) == name && !strings.HasPrefix(name, "..")
}

// soundLesson reports whether every part of a lesson has its form. Whoever can
// write an item or submit a task can put any text there.
func soundLesson(l *changev1.Lesson) bool {
	badTest := func(name string) bool { return !lessonTest.MatchString(name) }
	badPath := func(name string) bool { return !cleanPath(name) }
	return lessonRepository.MatchString(l.GetRepository()) && cleanPath(l.GetFile()) &&
		len(l.GetTests()) > 0 && len(l.Tests) <= lessonNames && !slices.ContainsFunc(l.Tests, badTest) &&
		len(l.Repaired) <= lessonNames && !slices.ContainsFunc(l.Repaired, badPath) &&
		lessonTask.MatchString(l.Task) && commitID.MatchString(l.Commit)
}

func digest(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:16])
}

// LessonItem names the item of a lesson by its repository, file and tests. The
// name shows no text.
func LessonItem(l *changev1.Lesson) string {
	return lessonPrefix + digest(l.Repository) + "/" + digest(append([]string{l.File}, l.Tests...)...)
}

// LessonHints returns what a writer reads of its lessons, or "" without any.
func LessonHints(given []*changev1.GivenLesson) string {
	var lines []string
	for _, one := range given {
		l := one.GetLesson()
		if len(lines) == lessonsGiven || !soundLesson(l) {
			continue
		}
		tests, repaired := l.Tests[:1], []string(nil)
		line := func() string {
			text := "- Changing " + l.File + " broke " + strings.Join(tests, ", ") + "."
			if len(repaired) > 0 {
				text += " The repair changed " + strings.Join(repaired, ", ") + "."
			}
			return text + " (task " + l.Task + ", passed at " + l.Commit[:12] + ")\n"
		}
		// As many names as there is room for.
		for n := 2; n <= len(l.Tests); n++ {
			tests = l.Tests[:n]
			if len(line()) > lessonBytes {
				tests = l.Tests[:n-1]
				break
			}
		}
		for n := 1; n <= len(l.Repaired); n++ {
			repaired = l.Repaired[:n]
			if len(line()) > lessonBytes {
				repaired = l.Repaired[:n-1]
				break
			}
		}
		if text := line(); !HoldsSecret(text) {
			lines = append(lines, text)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return lessonHeading + strings.Join(lines, "") + "\n"
}

// GatherLessons returns the newest lessons about the named files that are still
// given: at most three, of files that the base commit has. It returns none if
// that cannot be told, because a change never fails for want of a lesson.
func GatherLessons(ctx context.Context, items knowledgev1connect.KnowledgeServiceClient, repository string, named []string,
	files func(context.Context) ([]string, error),
) []*changev1.GivenLesson {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	listed, err := items.ListItems(ctx, connect.NewRequest(&knowledgev1.ListItemsRequest{
		Prefix: lessonPrefix + digest(repository) + "/", Type: lessonType,
	}))
	if err != nil {
		return nil
	}
	recent := slices.DeleteFunc(listed.Msg.Items, func(s *knowledgev1.VersionSummary) bool {
		return listed.Msg.ReadAt.AsTime().Sub(s.RecordedAt.AsTime()) > lessonAge
	})
	slices.SortStableFunc(recent, func(a, b *knowledgev1.VersionSummary) int {
		return b.RecordedAt.AsTime().Compare(a.RecordedAt.AsTime())
	})
	var given []*changev1.GivenLesson
	var tree []string
	for _, summary := range recent {
		if len(given) == lessonsGiven {
			break
		}
		got, err := items.GetVersion(ctx, connect.NewRequest(&knowledgev1.GetVersionRequest{
			Item: summary.Ref.GetItem(), Version: summary.Ref.GetVersion(),
		}))
		if err != nil {
			return nil
		}
		lesson := &changev1.Lesson{}
		if got.Msg.GetVersion().GetValue().UnmarshalTo(lesson) != nil || !soundLesson(lesson) ||
			LessonItem(lesson) != summary.Ref.Item || !slices.Contains(named, lesson.File) {
			continue
		}
		// The repository is read only once a lesson may concern the writer.
		if tree == nil {
			if tree, err = files(ctx); err != nil {
				return nil
			}
		}
		if slices.Contains(tree, lesson.File) {
			given = append(given, &changev1.GivenLesson{Ref: summary.Ref, Lesson: lesson})
		}
	}
	return given
}

// taskResult reads what a task of a contract returned, if it succeeded.
func taskResult(t *taskv1.Task, name string, value proto.Message) bool {
	return t.GetContract() == name && t.State == taskv1.State_STATE_SUCCEEDED && t.Outcome.GetValue().UnmarshalTo(value) == nil
}

// publicRoot reports whether a finished change is of a request whose words were
// public when it was made. It is the rule by which the next work is chosen.
func publicRoot(t *taskv1.Task) bool {
	kind := t.GetOrigin().GetKind()
	return t.GetContract() == developing && t.Outcome != nil &&
		(kind == "github" || kind == "denden" && chosenByDenden.MatchString(t.Id))
}

// changedBy returns the part of a diff about each file.
func changedBy(diff string) map[string]string {
	parts := map[string]string{}
	for _, part := range strings.Split("\n"+diff, "\ndiff --git ")[1:] {
		var kept []string
		for line := range strings.SplitSeq(strings.TrimRight(part, "\n"), "\n") {
			// The hashes of a file say nothing that its lines do not.
			if !strings.HasPrefix(line, "index ") {
				kept = append(kept, line)
			}
		}
		for _, name := range workspace.Paths([]byte("diff --git " + part)) {
			parts[name] = strings.Join(kept, "\n")
		}
	}
	return parts
}

// namesFile reports whether the part of a diff about a file gives the file its name. A
// model chose that name, so no lesson passes it on.
func namesFile(part string) bool {
	return strings.Contains(part, "\nnew file mode ") || strings.Contains(part, "\nrename to ")
}

// lessonsOf returns what the finished change of a tree of tasks teaches: from
// each repair of a failed check that changed the patch, and whose head passed.
func lessonsOf(root string, tree []*taskv1.Task) []*changev1.Lesson {
	byName := map[string]*taskv1.Task{}
	for _, t := range tree {
		byName[t.Id] = t
	}
	if !publicRoot(byName[root]) || !lessonTask.MatchString(root) {
		return nil
	}
	var all []*changev1.Lesson
	for _, t := range tree {
		in, fixed, checked := &changev1.FixChangeRequest{}, &changev1.Patch{}, &changev1.Checked{}
		round, ok := strings.CutSuffix(t.Id, "/fix")
		if !ok || !taskResult(t, fixing, fixed) || cmp.Or(t.CompleteInput, t.Input).UnmarshalTo(in) != nil ||
			in.Checked.GetResult() != changev1.Checked_RESULT_FAILED || fixed.Diff == in.Patch.GetDiff() {
			continue
		}
		// A head that passed only when it was checked again was not repaired.
		check := byName[round+"/check"]
		if !taskResult(check, CheckChange.Name, checked) || checked.Result != changev1.Checked_RESULT_PASSED || checked.FailedBeforeUrl != "" {
			continue
		}
		all = append(all, repairLessons(root, in, fixed, checked.GetHead().GetRepository().GetCommit())...)
	}
	return all
}

// repairLessons returns at most three lessons of one repair.
func repairLessons(task string, in *changev1.FixChangeRequest, fixed *changev1.Patch, passed string) []*changev1.Lesson {
	failed := map[string]bool{}
	for _, f := range FailuresIn(in.Checked.GetLog()) {
		if name := topTest(f.Test); name != "" {
			failed[name] = true
		}
	}
	// The package of a test is named below it.
	inPackage := map[string][]string{}
	var pending []string
	for line := range strings.SplitSeq(in.Checked.GetLog(), "\n") {
		if m := failedTest.FindStringSubmatch(line); m != nil && failed[topTest(m[2])] {
			pending = append(pending, topTest(m[2]))
		} else if m := packageEnd.FindStringSubmatch(line); m != nil {
			if m[1] == "FAIL" {
				inPackage[m[2]] = append(inPackage[m[2]], pending...)
			}
			pending = nil
		}
	}
	before, after := changedBy(in.Patch.GetDiff()), changedBy(fixed.Diff)
	var sources, repaired []string
	for name := range before {
		if cleanPath(name) && !strings.HasSuffix(name, "_test.go") && !strings.HasPrefix(name, "gen/") {
			sources = append(sources, name)
		}
		if before[name] != after[name] && cleanPath(name) && !namesFile(before[name]) {
			repaired = append(repaired, name)
		}
	}
	for name := range after {
		if _, had := before[name]; !had && cleanPath(name) && !namesFile(after[name]) {
			repaired = append(repaired, name)
		}
	}
	slices.Sort(sources)
	slices.Sort(repaired)
	tests := map[string][]string{}
	for _, file := range sources {
		for pkg, names := range inPackage {
			if strings.HasSuffix(pkg, "/"+path.Dir(file)) {
				tests[file] = append(tests[file], names...)
			}
		}
	}
	if len(tests) == 0 && len(sources) == 1 {
		for name := range failed {
			tests[sources[0]] = append(tests[sources[0]], name)
		}
	}
	var all []*changev1.Lesson
	for _, file := range sources {
		names := tests[file]
		slices.Sort(names)
		names = slices.Compact(names)
		lesson := &changev1.Lesson{
			Repository: in.Patch.GetRequest().GetRepository().GetName(), File: file,
			Tests: names[:min(len(names), lessonNames)], Repaired: repaired[:min(len(repaired), lessonNames)],
			Task: task, Commit: passed,
		}
		if len(all) < lessonsGiven && soundLesson(lesson) {
			all = append(all, lesson)
		}
	}
	return all
}

type keeper struct {
	items knowledgev1connect.KnowledgeServiceClient
	tasks taskv1connect.TaskServiceClient
	log   *slog.Logger
}

// Keeper is offered only by Denden's publisher. It asks no model.
func Keeper(items knowledgev1connect.KnowledgeServiceClient, tasks taskv1connect.TaskServiceClient, log *slog.Logger) work.Implementation {
	return work.Implement(KeepLessons, "github", version, keeper{items: items, tasks: tasks, log: log}.keep)
}

func (k keeper) keep(ctx context.Context, _ *work.Task, in *changev1.KeepLessonsRequest) (work.Result[*changev1.KeepLessonsResponse], error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	refs, err := k.store(ctx, in.GetTask())
	if err != nil {
		// What the services say may hold more than belongs in a task.
		k.log.WarnContext(ctx, "could not keep lessons")
		if connect.CodeOf(err) == connect.CodePermissionDenied {
			// It stays so until the contract or the worker changes.
			return work.Result[*changev1.KeepLessonsResponse]{}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_PERMITTED, Explanation: "the server refuses what this task writes to project knowledge"}
		}
		return work.Result[*changev1.KeepLessonsResponse]{}, &work.Postponement{Delay: 15 * time.Minute, WaitingFor: "access to tasks and project knowledge"}
	}
	return work.Return(&changev1.KeepLessonsResponse{Refs: refs})
}

func (k keeper) store(ctx context.Context, root string) ([]*knowledgev1.Ref, error) {
	tree, err := k.tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Root: root}))
	if err != nil {
		return nil, err
	}
	var refs []*knowledgev1.Ref
	for _, lesson := range lessonsOf(root, tree.Msg.Tasks) {
		item, source := LessonItem(lesson), "task:"+lesson.Task
		history, err := k.items.ListVersions(ctx, connect.NewRequest(&knowledgev1.ListVersionsRequest{Item: item}))
		if err != nil && connect.CodeOf(err) != connect.CodeNotFound {
			return nil, err
		}
		var replaces int32
		known := false
		if err == nil {
			for _, v := range history.Msg.Versions {
				replaces = max(replaces, v.Ref.GetVersion())
				known = known || v.Source.GetUri() == source
			}
		}
		// A task teaches a lesson once, however often it is recorded.
		if known {
			continue
		}
		// Every string has its form, so it is valid and packs.
		value, _ := anypb.New(lesson)
		put, err := k.items.PutVersion(ctx, connect.NewRequest(&knowledgev1.PutVersionRequest{
			Item: item, Replaces: replaces, Value: value,
			Source: &knowledgev1.Source{Uri: source, Revision: lesson.Commit},
		}))
		if err != nil {
			return nil, err
		}
		refs = append(refs, put.Msg.Ref)
	}
	return refs, nil
}

// WatchLessons asks for the lessons of changes that finished, until ctx ends. It
// stands beside the changes, so that none waits or fails because of it.
func WatchLessons(ctx context.Context, tasks taskv1connect.TaskServiceClient, log *slog.Logger, every time.Duration) {
	// Only to spare calls: submitting a task again under its name is the same task.
	seen := map[string]bool{}
	for {
		if err := askForLessons(ctx, tasks, seen); err != nil && ctx.Err() == nil {
			log.WarnContext(ctx, "could not ask for lessons")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

func askForLessons(ctx context.Context, tasks taskv1connect.TaskServiceClient, seen map[string]bool) error {
	listed, err := tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Roots: true, LastChangedFirst: true, Limit: 100}))
	if err != nil {
		return err
	}
	var failed []error
	for _, root := range listed.Msg.Tasks {
		if seen[root.Id] || !publicRoot(root) {
			continue
		}
		tree, err := tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Root: root.Id}))
		if err == nil && len(lessonsOf(root.Id, tree.Msg.Tasks)) > 0 {
			client := work.Client{Tasks: tasks, Origin: &taskv1.Origin{Kind: "denden"}}
			_, err = work.Submit(ctx, client, "lessons-"+digest(root.Id), KeepLessons, &changev1.KeepLessonsRequest{Task: root.Id})
		}
		seen[root.Id] = err == nil
		failed = append(failed, err)
	}
	return errors.Join(failed...)
}
