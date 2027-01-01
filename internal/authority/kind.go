package authority

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	contractv1 "github.com/davecarr1024/denden/gen/denden/contract/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/contract"
)

// Kind is what workers with one secret may do. Whoever takes over such a worker can do that
// and no more.
type Kind struct {
	Name string
	// Provider is whose models answer in these workers, such as codex, or "" if none does.
	// It stands before the slash in the name of an implementation, by which others tell who
	// reviewed what, so no other kind can use it.
	Provider string
	// Plan is what the provider's answers draw on. Only this kind says how full it is.
	Plan string
	// Models are the contracts that a model fulfils in these workers, and Programs those that
	// a program does.
	Models, Programs []string
	// Calls are the procedures that they call besides those about their own attempts.
	Calls []string
}

// Tasks looks up the attempt that a call is about.
type Tasks interface {
	Get(context.Context, *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error)
}

// Workers is who may do a worker's job. Secret is the server's. Whoever shows that one can
// do all of it, as in development, where every worker has it.
type Workers struct {
	Secret string
	Kinds  []Kind
	Tasks  Tasks
}

// SecretOf returns the secret of a kind of worker, from which nobody learns the server's.
// scripts/den.sh makes it in the same way.
func SecretOf(kind, secret string) string {
	sum := sha256.Sum256([]byte(kind + " " + secret))
	return hex.EncodeToString(sum[:])
}

var (
	errNoWorker  = connect.NewError(connect.CodeUnauthenticated, errors.New("only a worker that knows its secret may do this"))
	errOtherKind = connect.NewError(connect.CodePermissionDenied, errors.New("this is for another kind of worker"))
	errNoAttempt = connect.NewError(connect.CodeFailedPrecondition, errors.New("there is no such attempt"))
	errOver      = connect.NewError(connect.CodeFailedPrecondition, errors.New("this attempt is over"))
)

// byLease are the calls that a worker makes about an attempt of its own.
var byLease = map[string]bool{
	taskv1connect.TaskServiceRenewProcedure: true, taskv1connect.TaskServiceFinishProcedure: true,
	taskv1connect.TaskServiceReportUsageProcedure: true,
}

// effects are what calls change outside of the tasks. Such a call needs, besides the secret of
// a kind that may make it, a running attempt whose contract declares the effect.
var effects = map[string]contractv1.Effect{
	knowledgev1connect.KnowledgeServicePutVersionProcedure: contractv1.Effect_EFFECT_WRITE_KNOWLEDGE,
}

// guard is Workers with the sums of what they show.
type guard struct {
	Workers
	all   [sha256.Size]byte
	kinds [][sha256.Size]byte
}

func (w Workers) guard() guard {
	g := guard{Workers: w, all: sha256.Sum256([]byte(value(w.Secret)))}
	for _, kind := range w.Kinds {
		g.kinds = append(g.kinds, sha256.Sum256([]byte(value(SecretOf(kind.Name, w.Secret)))))
	}
	return g
}

// KindOf returns a function that names the kind of worker whose secret a call shows. It is
// "any" for the server's own secret, and "" for none.
func (w Workers) KindOf() func(http.Header) string {
	guard := w.guard()
	return func(shown http.Header) string {
		all, found := guard.who(shown.Get(header))
		switch {
		case all:
			return "any"
		case found < 0:
			return ""
		}
		return w.Kinds[found].Name
	}
}

// who tells whose secret is shown: the server's own, or that of a kind, by its place in the
// list. It is -1 if neither.
func (w guard) who(shown string) (all bool, found int) {
	// All are compared, and by sums of equal length, so that the time it takes tells nothing.
	got := sha256.Sum256([]byte(shown))
	all, found = subtle.ConstantTimeCompare(got[:], w.all[:]) == 1, -1
	for i := range w.kinds {
		if subtle.ConstantTimeCompare(got[:], w.kinds[i][:]) == 1 {
			found = i
		}
	}
	return all, found
}

// refuse says why the worker who shows this may not make a call, or returns nil.
func (w guard) refuse(ctx context.Context, shown http.Header, call string, request any) error {
	all, found := w.who(shown.Get(header))
	effect, changes := effects[call]
	switch {
	case all && changes && shown.Get(attemptHeader) != "":
		// In development every worker has this secret, and is still to find out there that a
		// contract does not declare what its implementation does.
		return w.refuseEffect(ctx, nil, shown, effect)
	case all:
		return nil
	case found < 0:
		return errNoWorker
	}
	kind := w.Kinds[found]
	if claim, ok := request.(*taskv1.ClaimRequest); ok && call == taskv1connect.TaskServiceClaimProcedure {
		return w.refuseOffers(kind, slices.Concat(claim.Offers, claim.Registrations))
	}
	if submit, ok := request.(*taskv1.SubmitRequest); ok && call == taskv1connect.TaskServiceSubmitProcedure && submit.Owner != nil {
		return w.refuseAttempt(ctx, kind, submit.Owner, submit.Contract)
	}
	if about, ok := request.(interface{ GetLease() *taskv1.Lease }); ok && byLease[call] {
		return w.refuseAttempt(ctx, kind, about.GetLease(), "")
	}
	reading, ok := request.(*planv1.ReportReadingRequest)
	if !slices.Contains(kind.Calls, call) || ok && reading.GetReading().GetPlan() != kind.Plan {
		return errOtherKind
	}
	if changes {
		return w.refuseEffect(ctx, &kind, shown, effect)
	}
	return nil
}

// refuseEffect refuses an effect unless the call names an attempt that runs, that the kind
// made, and whose contract declares the effect. Without a kind, anyone may have made it.
func (w Workers) refuseEffect(ctx context.Context, kind *Kind, shown http.Header, effect contractv1.Effect) error {
	lease := &taskv1.Lease{}
	if named, err := connect.DecodeBinaryHeader(shown.Get(attemptHeader)); err != nil || len(named) == 0 || proto.Unmarshal(named, lease) != nil {
		return errNoAttempt
	}
	task, attempt, err := w.attempt(ctx, lease)
	if err != nil {
		return err
	}
	if kind != nil {
		if does, _ := w.does(*kind, task.Contract, attempt.Implementation); !does {
			return errOtherKind
		}
	}
	if attempt.State != taskv1.AttemptState_ATTEMPT_STATE_ACTIVE {
		return errOver
	}
	if !contract.Takes(task.Contract, task.ContractVersion) {
		// While servers are being replaced, another one may know it.
		return connect.NewError(connect.CodeUnavailable, fmt.Errorf("this server does not know version %d of %s", task.ContractVersion, task.Contract))
	}
	if !contract.Permits(task.Contract, task.ContractVersion, effect) {
		return connect.NewError(connect.CodePermissionDenied, fmt.Errorf("%s does not declare %s", task.Contract, effect))
	}
	return nil
}

// refuseOffers refuses to look for work if the kind may not do all that is offered.
func (w Workers) refuseOffers(kind Kind, offers []*taskv1.Offer) error {
	for _, offer := range offers {
		does, byModel := w.does(kind, offer.GetContract(), offer.GetImplementation())
		plan := ""
		if byModel {
			plan = kind.Plan
		}
		if !does || offer.GetQuota() != plan {
			return errOtherKind
		}
	}
	return nil
}

// refuseAttempt refuses a call about an attempt that another kind made. If it is to have a
// child, that is one for the given contract. A model's attempt can only ask for the same
// again, as a writer does that needs more files.
func (w Workers) refuseAttempt(ctx context.Context, kind Kind, lease *taskv1.Lease, child string) error {
	task, attempt, err := w.attempt(ctx, lease)
	if err != nil {
		return err
	}
	does, byModel := w.does(kind, task.Contract, attempt.Implementation)
	if !does || byModel && child != "" && child != task.Contract {
		return errOtherKind
	}
	return nil
}

// attempt looks up what a lease is about. Who made an attempt, and at what, never changes.
func (w Workers) attempt(ctx context.Context, lease *taskv1.Lease) (*taskv1.Task, *taskv1.Attempt, error) {
	if lease == nil {
		return nil, nil, errNoAttempt
	}
	response, err := w.Tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: lease.Task}))
	if err != nil {
		return nil, nil, err
	}
	for _, attempt := range response.Msg.Task.GetAttempts() {
		if attempt.Number == lease.Attempt {
			return response.Msg.Task, attempt, nil
		}
	}
	return nil, nil, errNoAttempt
}

// does reports whether a kind of worker may fulfil a contract under a name, and whether the
// name is that of a model.
func (w Workers) does(kind Kind, contract, implementation string) (does, byModel bool) {
	provider, _, _ := strings.Cut(implementation, "/")
	may := kind.Programs
	if slices.ContainsFunc(w.Kinds, func(k Kind) bool { return k.Provider != "" && k.Provider == provider }) {
		may, byModel = kind.Models, true
		if provider != kind.Provider {
			return false, true
		}
	}
	return slices.Contains(may, contract), byModel
}
