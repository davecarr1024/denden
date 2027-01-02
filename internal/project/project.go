// Package project keeps Denden's own public project knowledge in step with main.
package project

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/publish/credential"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

// Repository is this project's repository on GitHub.
const Repository = "davecarr1024/denden"

// Documents is the Knowledge item that holds the project's documents.
const Documents = documents

const (
	repository = Repository
	prefix     = "project/" + repository + "/"
	documents  = prefix + "documents"
	origin     = "https://github.com/" + repository
	// most is how large one edition may be. A test in GitHub's check stops documents
	// that come near it, because a refused edition leaves Denden with the last one.
	most = 640 << 10
)

var (
	errInconsistent = errors.New("project documents missing after a successful task, check database consistency")
	errStale        = errors.New("the requested commit is no longer main")
	errConflict     = errors.New("project knowledge differs from its source")
	errUnavailable  = errors.New("cannot read project knowledge or main")
	// errRefused stays until the contract or the worker changes, so nobody waits for it.
	errRefused = errors.New("the server refuses what this task writes to project knowledge")
	errUnsafe  = errors.New("project documents are incomplete, too large or may contain a credential")
	commit     = regexp.MustCompile(`^[0-9a-f]{40}$`)
	document   = regexp.MustCompile(`^(AGENTS\.md|README\.md|\.denden/project\.json|docs/([A-Za-z0-9_-]+/)*[A-Za-z0-9_-][A-Za-z0-9_.-]*\.md)$`)
	secret     = regexp.MustCompile(credential.Pattern + `|(?i)(password|secret|token|api[_-]?key)["']?\s*[:=]\s*["']?[a-z0-9_/-]+`)
)

// ReconcileDocuments records one edition at a verified main commit.
var ReconcileDocuments = contract.Must[*reviewv1.ReconcileDocumentsRequest, *reviewv1.ReconcileDocumentsResponse]("denden.review.v1.ProjectService.ReconcileDocuments")

// Watch asks for one task per observed main and Knowledge version.
// It never fetches files or runs a task itself.
func Watch(ctx context.Context, items knowledgev1connect.KnowledgeServiceClient, tasks taskv1connect.TaskServiceClient, hub github.Client, log *slog.Logger) {
	if Composition(hub.Repository) == nil {
		return
	}
	syncing := pausable{paused: "project sync paused", resumed: "project sync goes on"}
	help := pausable{paused: "the record of help paused", resumed: "the record of help goes on"}
	retry := firstRetry
	for {
		observed := observe(ctx, items, tasks, hub)
		if ctx.Err() == nil {
			syncing.say(ctx, log, observed)
		}
		requested := requestHelp(ctx, items, tasks, hub)
		if ctx.Err() == nil {
			help.say(ctx, log, requested)
		}
		next := every
		// Only what could not be reached is looked for again soon. Looking more often
		// repairs nothing else, such as documents that are missing.
		if errors.Is(observed, errUnavailable) || errors.Is(requested, errUnavailable) {
			next, retry = retry, min(2*retry, longestRetry)
		} else {
			retry = firstRetry
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(next):
		}
	}
}

// How often Watch looks, and how soon again after it could not.
const (
	every        = 15 * time.Minute
	firstRetry   = 30 * time.Second
	longestRetry = 5 * time.Minute
)

// pausable is a part of the watch, of which the log says when it pauses and when
// it goes on. A pause is said again if its reason changes.
type pausable struct {
	paused, resumed string
	waiting         bool
	reason          string
}

func (p *pausable) say(ctx context.Context, log *slog.Logger, err error) {
	// Only this package's own words are logged: another error can hold a secret.
	var reason string
	for _, known := range []error{errInconsistent, errStale, errConflict, errUnavailable, errRefused, errUnsafe} {
		if errors.Is(err, known) {
			reason = known.Error()
		}
	}
	switch {
	case err == nil && p.waiting:
		log.InfoContext(ctx, p.resumed)
	case err != nil && (!p.waiting || reason != p.reason):
		said := []any{"waiting_for", "GitHub, tasks and project knowledge"}
		if reason != "" {
			said = append(said, "reason", reason)
		}
		log.WarnContext(ctx, p.paused, said...)
	}
	p.waiting, p.reason = err != nil, reason
}

func observe(ctx context.Context, items knowledgev1connect.KnowledgeServiceClient, tasks taskv1connect.TaskServiceClient, hub github.Client) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	head, found, err := hub.Branch(ctx, "main")
	if err != nil || !found || !commit.MatchString(head) {
		return errUnavailable
	}
	return requestDocuments(ctx, items, tasks, head)
}

// taskName names the reconciliation of a commit that was asked for when the
// documents had a version, zero if there were none.
func taskName(head string, version int32) string {
	return "docs-" + head + "-" + strconv.Itoa(int(version))
}

// Reconciled reports whether a reconciliation at the revision of a version of
// the documents recorded or confirmed that version. A version that was written
// by hand has no such task.
func Reconciled(ctx context.Context, tasks taskv1connect.TaskServiceClient, revision string, version int32) (bool, error) {
	// The task that wrote a version saw the one before it. A later one saw the
	// version itself.
	for _, seen := range []int32{version - 1, version} {
		got, err := tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: taskName(revision, seen)}))
		if connect.CodeOf(err) == connect.CodeNotFound {
			continue
		}
		if err != nil {
			return false, errUnavailable
		}
		result := &reviewv1.ReconcileDocumentsResponse{}
		value := got.Msg.GetTask().GetOutcome().GetValue()
		if value != nil && value.UnmarshalTo(result) == nil && proto.Equal(result.Ref, &knowledgev1.Ref{Item: documents, Version: version}) {
			return true, nil
		}
	}
	return false, nil
}

// The previous task can prove that it wrote the exact immutable version we
// now see. A manual edit has another version and gets its own check.
func requestDocuments(ctx context.Context, items knowledgev1connect.KnowledgeServiceClient, tasks taskv1connect.TaskServiceClient, head string) error {
	got, err := items.GetVersion(ctx, connect.NewRequest(&knowledgev1.GetVersionRequest{Item: documents}))
	var version int32
	switch {
	case connect.CodeOf(err) == connect.CodeNotFound:
	case err != nil:
		return errUnavailable
	default:
		version = got.Msg.GetVersion().GetRef().GetVersion()
	}
	key := func(n int32) string { return taskName(head, n) }
	last, err := tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: key(max(0, version-1))}))
	if err != nil && connect.CodeOf(err) != connect.CodeNotFound {
		return errUnavailable
	}
	if err == nil && last.Msg.GetTask().GetOutcome().GetValue() != nil {
		if version == 0 {
			// The task may have finished between the two reads.
			got, err = items.GetVersion(ctx, connect.NewRequest(&knowledgev1.GetVersionRequest{Item: documents}))
			if connect.CodeOf(err) == connect.CodeNotFound {
				return errInconsistent
			}
			if err != nil {
				return errUnavailable
			}
			version = got.Msg.GetVersion().GetRef().GetVersion()
		}
		result := &reviewv1.ReconcileDocumentsResponse{}
		if last.Msg.Task.Outcome.GetValue().UnmarshalTo(result) == nil && proto.Equal(result.Ref, got.Msg.Version.Ref) {
			return nil
		}
	}
	client := work.Client{Tasks: tasks, Origin: &taskv1.Origin{Kind: "denden"}}
	_, err = work.Submit(ctx, client, key(version), ReconcileDocuments, &reviewv1.ReconcileDocumentsRequest{Commit: head})
	if err != nil {
		return errUnavailable
	}
	return nil
}

// Reconciler is offered only by Denden's publisher.
func Reconciler(items knowledgev1connect.KnowledgeServiceClient, hub github.Client, log *slog.Logger) work.Implementation {
	return reconciler{items: items, hub: hub, log: log}.offer()
}

type reconciler struct {
	items knowledgev1connect.KnowledgeServiceClient
	hub   github.Client
	log   *slog.Logger
	local string // only for tests, as in workspace.Source
}

func (r reconciler) offer() work.Implementation {
	return work.Implement(ReconcileDocuments, "main", "v1", r.record)
}

func (r reconciler) record(ctx context.Context, _ *work.Task, in *reviewv1.ReconcileDocumentsRequest) (work.Result[*reviewv1.ReconcileDocumentsResponse], error) {
	var none work.Result[*reviewv1.ReconcileDocumentsResponse]
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	ref, err := r.reconcile(ctx, in.GetCommit())
	switch {
	case errors.Is(err, errUnavailable):
		return none, &work.Postponement{Delay: 15 * time.Minute, WaitingFor: "access to project knowledge and main"}
	case err != nil:
		return none, &work.Failure{Reason: taskv1.Reason_REASON_NOT_PERMITTED, Explanation: err.Error()}
	default:
		return work.Return(&reviewv1.ReconcileDocumentsResponse{Ref: ref})
	}
}

func put(ctx context.Context, items knowledgev1connect.KnowledgeServiceClient, request *knowledgev1.PutVersionRequest) error {
	_, err := items.PutVersion(ctx, connect.NewRequest(request))
	if connect.CodeOf(err) == connect.CodeAborted {
		return errConflict
	}
	if connect.CodeOf(err) == connect.CodePermissionDenied {
		return errRefused
	}
	if err != nil {
		return errUnavailable
	}
	return nil
}

// reconcile compares the old value with its own pinned source before advancing.
func (r reconciler) reconcile(ctx context.Context, pin string) (*knowledgev1.Ref, error) {
	if !commit.MatchString(pin) || r.local == "" && Composition(r.hub.Repository) == nil {
		return nil, errConflict
	}
	items, hub, log := r.items, r.hub, r.log
	head, found, err := hub.Branch(ctx, "main")
	if err != nil || !found || !commit.MatchString(head) {
		return nil, errUnavailable
	}
	if head != pin {
		return nil, errStale
	}
	var old *knowledgev1.Version
	base := head
	got, err := items.GetVersion(ctx, connect.NewRequest(&knowledgev1.GetVersionRequest{Item: documents}))
	switch {
	case connect.CodeOf(err) == connect.CodeNotFound:
		log.InfoContext(ctx, "project documents missing", "main", head)
	case err != nil:
		return nil, errUnavailable
	default:
		old = got.Msg.Version
		base = old.GetSource().GetRevision()
		if old.GetSource().GetUri() != origin || !commit.MatchString(base) || len(old.GetLinks()) != 0 {
			return nil, errConflict
		}
		if base != head {
			ancestor, err := hub.MergeBase(ctx, base, head)
			if err != nil {
				return nil, errUnavailable
			}
			if ancestor != base {
				return nil, errConflict
			}
			log.InfoContext(ctx, "checking project documents against a newer main", "version", old.GetRef().GetVersion(), "main", head)
		}
	}
	files, err := workspace.Open(ctx, workspace.Source{Repository: hub.Repository, Base: base, Head: head, LocalRepositories: r.local})
	if err != nil {
		return nil, errUnavailable
	}
	defer func() { _ = files.Close() }()
	if old != nil {
		previous, err := read(ctx, files, base)
		if err != nil {
			return nil, err
		}
		if !proto.Equal(previous, old.Value) {
			return nil, errConflict
		}
		if base == head {
			return old.Ref, nil
		}
	}
	current, err := read(ctx, files, head)
	if err != nil {
		return nil, err
	}
	// A later poll will take the new head if main moved meanwhile.
	now, ok, err := hub.Branch(ctx, "main")
	if err != nil || !ok {
		return nil, errUnavailable
	}
	if now != head {
		return nil, errStale
	}
	// The task records the verified commit. A document edition keeps the
	// revision at which its contents were first recorded.
	if old != nil && proto.Equal(current, old.Value) {
		return old.Ref, nil
	}
	request := &knowledgev1.PutVersionRequest{
		Item: documents, Replaces: old.GetRef().GetVersion(), Value: current,
		Source: &knowledgev1.Source{Uri: origin, Revision: head},
	}
	if err := put(ctx, items, request); err != nil {
		return nil, err
	}
	log.InfoContext(ctx, "project documents recorded", "main", head, "version", request.Replaces+1)
	return &knowledgev1.Ref{Item: documents, Version: request.Replaces + 1}, nil
}

// read keeps one complete set per revision. Missing required documents, unsafe
// paths, non-text, excessive size and likely credentials stop the whole update.
func read(ctx context.Context, files *workspace.Workspace, revision string) (*anypb.Any, error) {
	paths, err := files.Files(ctx, revision)
	if err != nil {
		return nil, readError(err)
	}
	snapshot := &structpb.Struct{Fields: map[string]*structpb.Value{}}
	left := most
	for _, name := range paths {
		if !document.MatchString(name) {
			if strings.HasPrefix(name, "docs/") && strings.HasSuffix(name, ".md") {
				return nil, errUnsafe
			}
			continue
		}
		text, ok, err := files.File(ctx, revision, name, left)
		if err != nil {
			return nil, readError(err)
		}
		if !ok || len(snapshot.Fields) >= 64 || secret.MatchString(name) || secret.MatchString(text) {
			return nil, errUnsafe
		}
		left -= len(text)
		snapshot.Fields[name] = structpb.NewStringValue(text)
	}
	for _, name := range []string{"AGENTS.md", "README.md", ".denden/project.json", "docs/design.md", "docs/roadmap.md"} {
		if snapshot.Fields[name].GetStringValue() == "" {
			return nil, errUnsafe
		}
	}
	// Knowledge stores a deterministic encoding, including the order of map keys.
	value := &anypb.Any{}
	err = anypb.MarshalFrom(value, snapshot, proto.MarshalOptions{Deterministic: true})
	return value, err
}

// A failed read says nothing about whether an existing version was edited.
func readError(err error) error {
	var refusal *workspace.Refusal
	if errors.As(err, &refusal) {
		return errUnsafe
	}
	return errUnavailable
}
