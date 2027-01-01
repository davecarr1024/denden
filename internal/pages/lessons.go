package pages

// Bootstrap says what was learned from repairs, which requests were given it,
// and whether repairs became rarer. It is all counted from the lessons in
// Knowledge and the recorded tasks, and lessons.html shows it.

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/task"
)

const (
	// lessonWait is how long this part may hold up the rest of the page.
	lessonWait = time.Second
	// lessonReads is how many ended requests one view reads that are not kept,
	// and lessonListed how many it lists.
	lessonReads  = 40
	lessonListed = 1000
	// lessonsBefore is how many requests are counted before the first lesson,
	// and how many it takes after it to say anything.
	lessonsBefore = 30
	// lessonGivenFor is how long publish gives a lesson after it was last learned.
	lessonGivenFor = 90 * 24 * time.Hour

	lessonPrefix = "lessons/"
	lessonType   = "denden.change.v1.Lesson"
)

// lessonCache keeps what does not change. What was read for a reader, who gets
// no texts, is kept apart from the rest.
type lessonCache struct {
	// Held only while a map is used.
	mu sync.Mutex
	// first is when an item was first recorded, and read is the lesson of a
	// version, by its link. Lessons are not read for a reader.
	first map[string]time.Time
	read  map[string]*changev1.Lesson
	ended map[lessonKey]lessonRequest
	// unchanged is kept for the requests without a change.
	unchanged map[lessonKey]unchangedLine
	// missed is when one of those was last tried and could not be read.
	missed map[lessonKey]time.Time
}

type lessonKey struct {
	id     string
	reader bool
}

// lessonRequest is what is kept of a request for a change.
type lessonRequest struct {
	id string
	// latest is its latest transition, and ended the one that ended it.
	submitted, ended, latest time.Time
	// counts says that it ended and was not cancelled.
	counts, repaired, without bool
	// given are the lesson versions that its writers got.
	given []*knowledgev1.Ref
	// removed and added are the files that its landed change took away and
	// brought, each after its repository.
	removed, added []string
}

func lookUp[K comparable, V any](mu *sync.Mutex, all map[K]V, key K) (V, bool) {
	mu.Lock()
	defer mu.Unlock()
	value, ok := all[key]
	return value, ok
}

func remember[K comparable, V any](mu *sync.Mutex, all map[K]V, key K, value V) {
	mu.Lock()
	defer mu.Unlock()
	all[key] = value
}

// lessonPart is what the page says of the lessons.
type lessonPart struct {
	// Unread says that the lessons cannot be read, and Unknown why there are no
	// numbers.
	Unread  bool
	Unknown string
	// Partial says that not every request or lesson is read.
	Partial bool
	// Reader says that whoever asked gets no texts.
	Reader bool
	Lines  []lessonLine
	// Traced says that a request was read for who got a lesson, or that there is
	// none to read.
	Traced bool
	// Before and After are the requests on each side of the first lesson, and
	// Given is how many of those after it got one.
	Before, After lessonShares
	Given         int
}

// Used is how many of the lessons were given to a request that was read.
func (p *lessonPart) Used() int {
	used := 0
	for _, line := range p.Lines {
		if len(line.Uses) > 0 {
			used++
		}
	}
	return used
}

// lessonShares counts requests, those that needed a repair round after a failed
// check, and those that ended without a pull request.
type lessonShares struct{ Of, Repaired, Without int }

func (s *lessonShares) add(r lessonRequest) {
	s.Of++
	if r.repaired {
		s.Repaired++
	}
	if r.without {
		s.Without++
	}
}

// Enough says whether there are enough requests to say something of them.
func (s lessonShares) Enough() bool { return s.Of >= lessonsBefore }

type lessonLine struct {
	// Ref is the latest version, whose number says how often it was learned.
	Ref     *knowledgev1.Ref
	Learned *timestamppb.Timestamp
	// Lesson is nil for a reader, and if it cannot be read.
	Lesson *changev1.Lesson
	// Old says that it was not learned again for too long, and Gone that its
	// file is.
	Old, Gone bool
	Uses      []paceLink
	// Linked says that the sentence about it leads to its item.
	Linked bool
}

// lessons reads the lessons and counts the requests around the first of them.
// Without any lesson it reads no task.
func (o *onceReader) lessons(ctx context.Context) *lessonPart {
	ctx, cancel := context.WithTimeout(ctx, lessonWait)
	defer cancel()
	part := &lessonPart{Reader: authority.Reader(ctx)}
	listed, err := o.p.Knowledge.ListItems(ctx, connect.NewRequest(&knowledgev1.ListItemsRequest{Prefix: lessonPrefix, Type: lessonType}))
	if err != nil {
		// The error itself may hold an address.
		o.p.log.ErrorContext(ctx, "the lessons could not be read", "code", connect.CodeOf(err))
		part.Unread = true
		return part
	}
	var first time.Time
	firstKnown := true
	for _, summary := range listed.Msg.Items {
		if !isLesson(summary) {
			continue
		}
		at, ok := o.firstLearned(ctx, summary)
		firstKnown = firstKnown && ok
		if ok && (first.IsZero() || at.Before(first)) {
			first = at
		}
		line := lessonLine{
			Ref: summary.Ref, Learned: summary.RecordedAt,
			Old: oldLesson(listed.Msg.ReadAt.AsTime(), summary.RecordedAt.AsTime()),
		}
		if !part.Reader {
			line.Lesson = o.lesson(ctx, summary.Ref)
			part.Partial = part.Partial || line.Lesson == nil
		}
		part.Lines = append(part.Lines, line)
	}
	if len(part.Lines) == 0 {
		return part
	}
	slices.SortStableFunc(part.Lines, func(a, b lessonLine) int { return b.Learned.AsTime().Compare(a.Learned.AsTime()) })
	if !firstKnown {
		part.Partial = true
		part.Unknown = "When the first lesson was kept is not known now, so nothing is counted."
		// Without that time, every request is read, as far as one view reads.
		first = time.Time{}
	}
	o.countLessons(ctx, part, first)
	return part
}

// isLesson says whether a listed item is a lesson.
func isLesson(summary *knowledgev1.VersionSummary) bool {
	return strings.HasPrefix(summary.GetRef().GetItem(), lessonPrefix) && summary.Type == lessonType
}

// oldLesson says whether a lesson was last learned too long ago to be given.
func oldLesson(readAt, learned time.Time) bool { return readAt.Sub(learned) > lessonGivenFor }

// firstLearned is when the first version of a lesson was recorded.
func (o *onceReader) firstLearned(ctx context.Context, summary *knowledgev1.VersionSummary) (time.Time, bool) {
	at := summary.RecordedAt.AsTime()
	if summary.Ref.Version == 1 {
		return at, true
	}
	cache := o.p.taught
	if found, ok := lookUp(&cache.mu, cache.first, summary.Ref.Item); ok {
		return found, true
	}
	history, err := o.p.Knowledge.ListVersions(ctx, connect.NewRequest(&knowledgev1.ListVersionsRequest{Item: summary.Ref.Item}))
	if err != nil {
		o.p.log.ErrorContext(ctx, "the versions of a lesson could not be read", "code", connect.CodeOf(err))
		return time.Time{}, false
	}
	for _, v := range history.Msg.Versions {
		if recorded := v.RecordedAt.AsTime(); recorded.Before(at) {
			at = recorded
		}
	}
	remember(&cache.mu, cache.first, summary.Ref.Item, at)
	return at, true
}

// lesson reads a version, or nil if it cannot be read as the lesson of its item.
func (o *onceReader) lesson(ctx context.Context, ref *knowledgev1.Ref) *changev1.Lesson {
	cache, key := o.p.taught, itemLink(ref)
	if found, ok := lookUp(&cache.mu, cache.read, key); ok {
		return found
	}
	got, err := o.p.Knowledge.GetVersion(ctx, connect.NewRequest(&knowledgev1.GetVersionRequest{Item: ref.Item, Version: ref.Version}))
	if err != nil {
		o.p.log.ErrorContext(ctx, "a lesson could not be read", "code", connect.CodeOf(err))
		return nil
	}
	lesson := &changev1.Lesson{}
	if got.Msg.GetVersion().GetValue().UnmarshalTo(lesson) != nil || publish.LessonItem(lesson) != ref.Item {
		return nil
	}
	remember(&cache.mu, cache.read, key, lesson)
	return lesson
}

// countLessons reads the requests for a change, says which got each lesson and
// whose file is gone, and counts them unless it is unknown from when.
func (o *onceReader) countLessons(ctx context.Context, part *lessonPart, first time.Time) {
	// The open ones first, so that the ended ones have every one that ended since.
	open, openErr := o.unfinished(ctx)
	ended, err := o.p.list(ctx, &taskv1.ListRequest{Roots: true, Progress: taskv1.Progress_PROGRESS_ENDED, LastChangedFirst: true, Limit: lessonListed})
	if err != nil {
		o.p.log.ErrorContext(ctx, "the requests could not be counted", "code", connect.CodeOf(err))
		part.Unknown = "The requests cannot be read now, so nothing is counted, and which were given a lesson is not known."
		part.Partial = true
		return
	}
	names := map[string]string{}
	requests, complete := o.endedRequests(ctx, ended.Tasks, names, first)
	missed := !complete || openErr != nil
	done := map[string]bool{}
	for _, r := range requests {
		done[r.id] = true
	}
	var running []lessonRequest
	read := len(requests)
	for _, root := range open.GetTasks() {
		if root.Contract != develop.DevelopChange.Name || task.Final(root.State) || done[root.Id] {
			continue
		}
		names[root.Id] = beginning(textOf(root))
		r, ok := o.givenTo(ctx, root)
		if ok {
			read++
		}
		missed = missed || !ok
		running = append(running, r)
	}
	part.Partial = part.Partial || missed
	part.Traced = read > 0 || !missed
	requests = slices.Concat(running, requests)

	removed, added := map[string]time.Time{}, map[string]time.Time{}
	uses := map[string][]paceLink{}
	for _, r := range requests {
		for _, file := range r.removed {
			if r.ended.After(removed[file]) {
				removed[file] = r.ended
			}
		}
		for _, file := range r.added {
			if r.ended.After(added[file]) {
				added[file] = r.ended
			}
		}
		link := paceLink{ID: r.id, Name: r.id}
		if !part.Reader && names[r.id] != "" {
			link.Name = names[r.id]
		}
		for _, ref := range r.given {
			if !slices.Contains(uses[ref.Item], link) {
				uses[ref.Item] = append(uses[ref.Item], link)
			}
		}
	}
	for i := range part.Lines {
		line := &part.Lines[i]
		line.Uses = uses[line.Ref.Item]
		file := line.Lesson.GetRepository() + "\x00" + line.Lesson.GetFile()
		gone := removed[file]
		line.Gone = gone.After(added[file]) && gone.After(line.Learned.AsTime())
	}
	if part.Unknown != "" {
		return
	}
	slices.SortStableFunc(requests, func(a, b lessonRequest) int { return b.ended.Compare(a.ended) })
	for _, r := range requests {
		switch {
		case !r.counts:
		case r.submitted.After(first):
			part.After.add(r)
			if len(r.given) > 0 {
				part.Given++
			}
		case r.ended.Before(first) && part.Before.Of < lessonsBefore:
			part.Before.add(r)
		}
	}
}

// endedRequests returns the ended requests for a change back to the last ones
// that ended before the first lesson, and whether these are all of them. The
// list has those that changed last first.
func (o *onceReader) endedRequests(ctx context.Context, listed []*taskv1.Task, names map[string]string, first time.Time) ([]lessonRequest, bool) {
	cache, reader := o.p.taught, authority.Reader(ctx)
	var requests []lessonRequest
	// The ends before the first lesson, the latest first.
	var before []time.Time
	complete, reached := true, len(listed) < lessonListed
	reads := 0
	for _, root := range listed {
		if root.Contract != develop.DevelopChange.Name || !task.Final(root.State) {
			continue
		}
		names[root.Id] = beginning(textOf(root))
		key := lessonKey{root.Id, reader}
		r, ok := lookUp(&cache.mu, cache.ended, key)
		if !ok {
			if reads == lessonReads {
				complete = false
				continue
			}
			reads++
			if r, ok = o.endedRequest(ctx, root); !ok {
				complete = false
				continue
			}
			remember(&cache.mu, cache.ended, key, r)
		}
		// No request behind this one ended after its latest transition.
		if len(before) >= lessonsBefore && r.latest.Before(before[lessonsBefore-1]) {
			reached = true
			break
		}
		requests = append(requests, r)
		if r.counts && r.ended.Before(first) {
			at, _ := slices.BinarySearchFunc(before, r.ended, func(a, b time.Time) int { return b.Compare(a) })
			before = slices.Insert(before, at, r.ended)
		}
	}
	return requests, complete && reached
}

// givenTo reads which lessons the writers of a request got, whether it needed a
// repair, and what its landed change did to files.
func (o *onceReader) givenTo(ctx context.Context, root *taskv1.Task) (lessonRequest, bool) {
	made := lessonRequest{id: root.Id, submitted: root.SubmittedAt.AsTime()}
	whole, ok := o.request(ctx, root, time.Time{})
	if !ok {
		return made, false
	}
	var published *taskv1.Task
	for _, n := range whole.All {
		t := n.Task
		input := t.CompleteInput
		if input == nil {
			input = t.Input
		}
		var given []*changev1.GivenLesson
		switch t.Contract {
		case develop.WriteChange.Name:
			write := &changev1.WriteChangeRequest{}
			ok = input.UnmarshalTo(write) == nil && ok
			given = write.Lessons
		case develop.FixChange.Name:
			fix := &changev1.FixChangeRequest{}
			ok = input.UnmarshalTo(fix) == nil && ok
			given = fix.Lessons
			// A conflict with main is no mistake of the change.
			failed := fix.Checked.GetResult() == changev1.Checked_RESULT_FAILED && !develop.HoldsConflict(fix.Patch, fix.Checked)
			made.repaired = made.repaired || failed
		case publish.PublishChange.Name:
			if published == nil || !t.SubmittedAt.AsTime().Before(published.SubmittedAt.AsTime()) {
				published = t
			}
		}
		for _, one := range given {
			made.given = append(made.given, one.GetRef())
		}
	}
	developed, publishing := &changev1.Developed{}, &changev1.PublishChangeRequest{}
	if root.Outcome.GetValue().UnmarshalTo(developed) == nil && developed.GetLanding().GetCommit() != "" &&
		published.GetCompleteInput().UnmarshalTo(publishing) == nil {
		repository := publishing.GetPatch().GetRequest().GetRepository().GetName()
		made.removed, made.added = movedFiles(repository, publishing.GetPatch().GetDiff())
	}
	return made, ok
}

// endedRequest reads an ended request. One whose end is not recorded, or whose
// result cannot be read, counts as not read.
func (o *onceReader) endedRequest(ctx context.Context, root *taskv1.Task) (lessonRequest, bool) {
	made, ok := o.givenTo(ctx, root)
	ended, latest, err := o.transitionTimes(ctx, root.Id)
	if !ok || err != nil {
		return made, false
	}
	made.ended, made.latest = ended, latest
	switch root.State {
	case taskv1.State_STATE_SUCCEEDED:
		developed := &changev1.Developed{}
		if root.Outcome.GetValue().UnmarshalTo(developed) != nil {
			return made, false
		}
		made.counts, made.without = true, developed.GetPullRequest() == nil
	case taskv1.State_STATE_FAILED:
		made.counts, made.without = true, true
	}
	return made, !made.ended.IsZero()
}

// transitionTimes reads from its history when a request ended, and the latest
// transition of its tree. Either is zero if none is recorded.
func (o *onceReader) transitionTimes(ctx context.Context, root string) (ended, latest time.Time, err error) {
	changes, err := o.history(ctx, root)
	for _, change := range changes {
		at := change.At.AsTime()
		if change.Task == root && task.Final(change.To) {
			ended = at
		}
		if task.Root(change.Task) == root && at.After(latest) {
			latest = at
		}
	}
	return ended, latest, err
}

// movedFiles returns the files that a diff deletes or renames away, and those
// that it creates, each after the repository.
func movedFiles(repository, diff string) (removed, added []string) {
	for _, part := range strings.Split("\n"+diff, "\ndiff --git ")[1:] {
		header, rest, _ := strings.Cut(part, "\n")
		_, name, _ := strings.Cut(header, " b/")
		prefix := repository + "\x00"
		for line := range strings.SplitSeq(rest, "\n") {
			if strings.HasPrefix(line, "@@") {
				break
			}
			if strings.HasPrefix(line, "deleted file mode ") {
				removed = append(removed, prefix+name)
			} else if strings.HasPrefix(line, "new file mode ") {
				added = append(added, prefix+name)
			} else if from, ok := strings.CutPrefix(line, "rename from "); ok {
				removed = append(removed, prefix+from)
			} else if to, ok := strings.CutPrefix(line, "rename to "); ok {
				added = append(added, prefix+to)
			}
		}
	}
	return removed, added
}
