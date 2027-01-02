package task

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	contractv1 "github.com/davecarr1024/denden/gen/denden/contract/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/contract"
)

// Command is something a person or worker asks of a tree.
type Command interface{ apply(*step) error }

// Apply changes the tree as a command asks and returns the transitions that
// followed. Whatever a program without some version of a contract had to leave,
// and expired leases, are dealt with first, so a command sees a tree that is up
// to date, as far as this program knows the contracts. The transitions, a price
// that a task now waits for, and a pause that was lifted for it must be recorded
// even if the command is refused, because those changes still happened.
func Apply(tree *Tree, command Command, env Env) ([]*taskv1.Transition, error) {
	s := &step{tree: tree, env: env}
	s.settle()
	s.expire()
	s.forgetPrices() // Before a claim compares its own price with them.
	// Only before the command, so that a refused claim records its price alone.
	s.liftHandBacks()
	err := command.apply(s)
	s.settle()
	s.forgetPrices()
	return s.transitions, err
}

// forgetPrices removes prices that tasks no longer wait for. A program without
// this field may have moved a task on and left its price.
func (s *step) forgetPrices() {
	for _, task := range s.tree.tasks {
		price := task.UnaffordableMicrodollars
		if price > 0 && (task.State != taskv1.State_STATE_READY || price <= s.tree.Left()) {
			task.UnaffordableMicrodollars = 0
		}
		// Such a program may also have recorded a new price and kept the old
		// time. An attempt that started after that time shows it.
		last := len(task.Attempts) - 1
		if task.UnaffordableMicrodollars == 0 || last >= 0 && task.Attempts[last].StartedAt.AsTime().After(task.UnaffordableSince.AsTime()) {
			task.UnaffordableSince = nil
		}
		// Whether the month has enough again takes every tree to say, so that
		// is left to whoever reads the task.
		if task.State != taskv1.State_STATE_READY {
			task.MonthlyHeldMicrodollars = 0
		}
	}
}

// priceWait is how long a task whose refused price is more than what is left of
// the cap stays ready for a cheaper worker that was busy.
const priceWait = 15 * time.Minute

// GiveUp ends a task that waits for a price that the cap can no longer pay,
// once nothing reserved in the tree can come back. If nothing at all is left, it
// does so at once, because no paid attempt can ever fit. If something is left,
// it first waits priceWait from the first refusal, or from the end of a pause or
// the last start of work if that is later, and leaves a task alone that what is
// left of the month's budget still holds, if the cap could pay that price. If
// such a hold is over by then, it does not end the task but begins priceWait
// again. It refuses
// otherwise. A tree without a cap is left alone: free work may still take its
// tasks.
type GiveUp struct{ Task string }

func (c GiveUp) apply(s *step) error {
	task := s.tree.Task(c.Task)
	if task == nil {
		return refuse(NotFound, "no task %q", c.Task)
	}
	price := task.UnaffordableMicrodollars // Apply keeps it only while it is more than what is left.
	if task.State != taskv1.State_STATE_READY || price == 0 || !s.tree.settled() {
		return refuse(Conflict, "%s may still be done", task.Id)
	}
	why := "the cap is used up, so no paid attempt can fit"
	if left := s.tree.Left(); left > 0 {
		if !s.waitedForPrice(task) {
			return refuse(Conflict, "%s may still be done", task.Id)
		}
		// The month is asked last, because that makes other paid claims wait. A
		// price that the cap cannot pay either is of no use to wait for.
		held := task.MonthlyHeldMicrodollars
		if held > 0 && held <= left {
			if held > s.monthLeft() {
				return refuse(Conflict, "%s may still be done", task.Id)
			}
			// The hold is over, and that price can be paid again. Its worker gets
			// priceWait anew. This is no refusal, because a refused command
			// changes nothing.
			task.MonthlyHeldMicrodollars, task.UnaffordableSince = 0, s.now()
			return nil
		}
		if held > 0 {
			price = min(price, held)
		}
		why = fmt.Sprintf("only %s was left of the cap, and the lowest price of an attempt was %s", dollars(left), dollars(price))
	}
	s.fail(task, &taskv1.Failure{Reason: taskv1.Reason_REASON_BUDGET_EXHAUSTED, Explanation: why})
	return nil
}

// waitedForPrice reports whether a task has had priceWait in which a cheaper
// worker could take it. One without the time of a refusal has not.
func (s *step) waitedForPrice(task *taskv1.Task) bool {
	if task.UnaffordableSince == nil {
		return false
	}
	from := task.UnaffordableSince.AsTime()
	// No worker could take it during a pause, or while work was stopped.
	var started time.Time
	if s.env.Started != nil {
		started = s.env.Started()
	}
	for _, later := range []time.Time{task.NotBefore.AsTime(), started} {
		if later.After(from) {
			from = later
		}
	}
	return !s.env.Now.Before(from.Add(priceWait))
}

// dollars writes an amount of millionths of a dollar, which is not negative.
func dollars(microdollars int64) string {
	return fmt.Sprintf("$%d.%06d", microdollars/1_000_000, microdollars%1_000_000)
}

// Expire only does what Apply does before any command.
type Expire struct{}

func (Expire) apply(*step) error { return nil }

// expire settles after each lease, so that when an owner gives up, the attempts
// below it are cancelled instead of being given another try.
func (s *step) expire() {
	for _, task := range s.tree.Tasks() {
		if s.unanswered(task) {
			s.lapse(task)
			continue
		}
		attempt := active(task)
		if attempt == nil || s.env.Now.Before(attempt.Deadline.AsTime()) {
			continue
		}
		why := fmt.Sprintf("attempt %d by %s ran out of time", attempt.Number, attempt.Worker)
		s.end(attempt, taskv1.AttemptState_ATTEMPT_STATE_EXPIRED, why)
		s.retry(task, why)
		s.settle()
	}
}

// Lapsed is why a request ends whose question nobody answered in time.
const Lapsed = "the question was not answered within a week"

// unanswered reports whether a person's task has waited as long as it may. A
// program that does not know its version leaves it alone.
func (s *step) unanswered(task *taskv1.Task) bool {
	_, err := contractOf(task)
	return err == nil && task.State == taskv1.State_STATE_READY && task.Human &&
		task.ExpiresAt != nil && !s.env.Now.Before(task.ExpiresAt.AsTime())
}

// lapse cancels a question and the whole request that asked it. Cancelling, unlike
// a failed question, lets nothing that follows run, and is no trouble to look into.
func (s *step) lapse(question *taskv1.Task) {
	s.cancel(question, Lapsed, "")
	if root := s.tree.Task(Root(question.Id)); !Final(root.State) {
		s.cancel(root, Lapsed, question.Id)
	}
	s.settle()
}

// retry makes a task ready again after a broken attempt, or fails it if it has
// had enough of them.
func (s *step) retry(task *taskv1.Task, why string) {
	broken := 0
	for _, attempt := range task.Attempts {
		if attempt.State != taskv1.AttemptState_ATTEMPT_STATE_POSTPONED {
			broken++
		}
	}
	if broken >= maxAttempts {
		s.fail(task, &taskv1.Failure{
			Reason:      taskv1.Reason_REASON_ATTEMPTS_EXHAUSTED,
			Explanation: fmt.Sprintf("gave up after %d attempts: %s", broken, why),
		})
		return
	}
	s.postpone(task, time.Second<<(broken-1), "a pause before trying again", why)
}

func (s *step) postpone(task *taskv1.Task, delay time.Duration, waitingFor, why string) {
	s.move(task, taskv1.State_STATE_READY, "%s", why)
	task.NotBefore, task.WaitingFor = timestamppb.New(s.env.Now.Add(delay)), waitingFor
	last := task.Attempts[len(task.Attempts)-1]
	if latest := latestRetry(task); latest != nil && (last.PlanRetryAt != nil || latest.PlanRetryAt.AsTime().After(task.NotBefore.AsTime())) {
		if last.PlanRetryAt == nil {
			last.PauseUntil = task.NotBefore
		}
		task.NotBefore, task.WaitingFor = timestamppb.New(latest.PlanRetryAt.AsTime()), latest.Explanation
	}
}

// settle follows every consequence of a change until nothing more happens.
// Each step moves one task closer to a final state, so it ends. Endings are
// followed as far as they go before anything is unblocked, so a task that is no
// longer needed is always cancelled, whatever the tasks are called.
func (s *step) settle() {
	tasks := s.tree.Tasks()
	for changed := true; changed; {
		changed = slices.ContainsFunc(tasks, s.close) || slices.ContainsFunc(tasks, s.unblock)
	}
}

// close ends a task whose owner has ended, or whose child has ended after
// taking over. It reports whether it did.
func (s *step) close(task *taskv1.Task) bool {
	if owner := s.tree.Task(Owner(task.Id)); owner != nil && Final(owner.State) && !Final(task.State) {
		s.cancel(task, "its owner no longer needs it", owner.Id)
		return true
	}
	return task.State == taskv1.State_STATE_HANDED_OFF && s.forward(task)
}

// unblock fails a blocked task as soon as any dependency has, and otherwise
// moves it on once all of them have succeeded. It reports whether it did either.
func (s *step) unblock(task *taskv1.Task) bool {
	if task.State != taskv1.State_STATE_BLOCKED {
		return false
	}
	waiting := false
	for _, binding := range task.Bindings {
		dependency := s.tree.Task(sibling(task.Id, binding.From))
		if failure := dependency.Outcome.GetFailure(); failure != nil {
			s.fail(task, &taskv1.Failure{
				Reason:      taskv1.Reason_REASON_DEPENDENCY_FAILED,
				Explanation: fmt.Sprintf("%s: %s", dependency.Id, failure.Explanation),
				Cause:       dependency.Id,
			})
			return true
		}
		waiting = waiting || !Final(dependency.State)
	}
	if waiting || s.tree.Stalled(task) {
		return false
	}
	input, err := s.completeInput(task)
	if err != nil {
		s.fail(task, &taskv1.Failure{Reason: taskv1.Reason_REASON_INVALID_INPUT, Explanation: err.Error()})
		return true
	}
	task.CompleteInput = input
	view := s.env.FindView(task.Contract, input)
	switch {
	case view == nil:
		s.move(task, taskv1.State_STATE_READY, "its input is complete")
	case view.Retired:
		s.move(task, taskv1.State_STATE_READY, "its input is complete, and view %d was retired", view.ID)
	default:
		task.ReusedView = view.ID
		s.succeed(task, proto.CloneOf(view.Value), "reused view %d", view.ID)
	}
	if task.Human && task.State == taskv1.State_STATE_READY {
		// A task whose contract is unknown is stalled, and did not get here.
		asked, _ := contractOf(task)
		if wait := asked.Wait(input); wait > 0 {
			task.ExpiresAt = timestamppb.New(s.env.Now.Add(wait))
		}
	}
	return true
}

// forward gives a handed-off task the outcome of the child that took over, and
// reports whether there is one yet.
func (s *step) forward(task *taskv1.Task) bool {
	child := s.tree.Task(task.HandedOffTo)
	if !Final(child.State) || s.tree.Stalled(task) {
		return false
	}
	if value := child.Outcome.GetValue(); value != nil {
		// Both contracts have the same type of value, but this one may promise
		// more. Its version is known, or the task would be stalled.
		promised, _ := contractOf(task)
		if _, err := promised.CheckTaskOutput(task.Id, task.CompleteInput, value); err != nil {
			s.fail(task, &taskv1.Failure{
				Reason:      taskv1.Reason_REASON_DEPENDENCY_FAILED,
				Explanation: fmt.Sprintf("%s took over, but its value will not do: %v", child.Id, err),
				Cause:       child.Id,
			})
			return true
		}
	}
	task.Outcome = proto.CloneOf(child.Outcome)
	if failure := task.Outcome.GetFailure(); failure != nil && failure.Cause == "" {
		failure.Cause = child.Id
	}
	s.move(task, child.State, "%s took over and is done", child.Id)
	return true
}

// Submit adds a task.
type Submit struct{ Request *taskv1.SubmitRequest }

// ID returns the ID of the task that a request is about.
func (c Submit) ID() string {
	if owner := c.Request.GetOwner().GetTask(); owner != "" {
		return owner + "/" + c.Request.Key
	}
	return c.Request.Key
}

func (c Submit) apply(s *step) error {
	r := c.Request
	if len(r.Key) > maxKeyLength || !keyPattern.MatchString(r.Key) {
		return refuse(Invalid, "%q is not a key: use lower-case letters, digits, and . _ -", r.Key)
	}
	wanted, err := contract.Find(r.Contract)
	if err != nil {
		return refuse(Invalid, "%v", err)
	}
	if r.ContractVersion != wanted.Version {
		return refuse(Conflict, "this server has version %d of %s, not %d", wanted.Version, wanted.Name, r.ContractVersion)
	}
	input, err := wanted.CheckInput(r.Input)
	if err != nil {
		return refuse(Invalid, "%v", err)
	}
	if r.CapMicrodollars < 0 || (r.Owner != nil && r.CapMicrodollars != 0) {
		return refuse(Invalid, "only a root task has a spending cap, which cannot be negative")
	}
	if r.Origin != nil {
		if r.Owner != nil {
			return refuse(Invalid, "only a root task has an origin")
		}
		if err := checkOrigin(r.Origin); err != nil {
			return err
		}
	}
	if r.Owner != nil {
		if err := s.checkOwner(r.Owner, wanted); err != nil {
			return err
		}
	} else if len(s.tree.tasks) > 0 && s.tree.Task(r.Key) == nil {
		return refuse(Invalid, "%s is a root task, and this tree has another", r.Key)
	}
	task := &taskv1.Task{
		Id: c.ID(), Contract: wanted.Name, ContractVersion: wanted.Version,
		Input: input, Bindings: proto.CloneOf(r).Bindings, CapMicrodollars: r.CapMicrodollars, Unlike: slices.Clone(r.Unlike),
		Origin: proto.CloneOf(r.Origin),
	}
	openKey, err := wanted.OpenKey(input)
	if err != nil {
		return refuse(Invalid, "%v", err)
	}
	if existing := s.tree.Task(task.Id); existing != nil {
		if !sameRequest(existing, task) {
			if openKey != "" {
				return QuestionTaken
			}
			return refuse(Conflict, "%s already exists and asks for something else", task.Id)
		}
		return nil
	}
	// A question must reserve its key at submission. Bindings would defer
	// that decision until another task finished, when refusing is too late.
	task.Human = s.env.Human(task.Contract)
	if openKey != "" && (r.Owner == nil || !task.Human || len(task.Bindings) != 0) {
		return refuse(Invalid, "an exclusive question must be a human child with no bindings")
	}
	if err := s.checkBindings(task, wanted); err != nil {
		return err
	}
	for _, id := range task.Unlike {
		if madeBy(s.tree.Task(id)) == "" {
			return refuse(Invalid, "%s cannot be left to another provider than %q, of which no attempt here made a value", task.Id, id)
		}
	}
	if len(s.tree.tasks) >= maxTasks || strings.Count(task.Id, "/") >= MaxDepth {
		return refuse(Invalid, "%s has too many descendants: a tree holds %d tasks, %d deep", Root(task.Id), maxTasks, MaxDepth)
	}
	if openKey != "" {
		if s.tree.openKeys == nil {
			s.tree.openKeys = make(map[string]string)
		}
		s.tree.openKeys[task.Id] = openKey
	}
	task.SubmittedAt = s.now()
	s.tree.tasks[task.Id] = task
	s.move(task, taskv1.State_STATE_BLOCKED, "submitted")
	return nil
}

var originKind = regexp.MustCompile(`^[a-z]{1,20}$`)

const maxLinkLength = 500 // characters

// checkOrigin checks the form of where a request came from. A link is not quoted
// in a refusal, because an address can hold a password.
func checkOrigin(origin *taskv1.Origin) error {
	if !originKind.MatchString(origin.Kind) {
		return refuse(Invalid, "the kind of an origin is 1 to 20 lower-case letters")
	}
	if origin.Link == "" {
		return nil
	}
	address, err := url.Parse(origin.Link)
	if err != nil || address.Scheme != "https" || address.Host == "" || utf8.RuneCountInString(origin.Link) > maxLinkLength {
		return refuse(Invalid, "the link of an origin is empty or an https address of at most %d characters", maxLinkLength)
	}
	return nil
}

// provider is who stands behind an implementation, such as "codex" for "codex/NAME".
func provider(implementation string) string {
	name, _, _ := strings.Cut(implementation, "/")
	return name
}

// madeBy returns the provider whose attempt made a task's value, if one did. An attempt that
// was refused, failed, or handed the task off made none.
func madeBy(task *taskv1.Task) string {
	for _, attempt := range task.GetAttempts() {
		if attempt.State == taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED {
			return provider(attempt.Implementation)
		}
	}
	return ""
}

// sameRequest compares what is stored, a, with what is asked now, b. What was asked
// before an upgrade is asked again after it under a newer version.
func sameRequest(a, b *taskv1.Task) bool {
	return a.Contract == b.Contract && (a.ContractVersion == b.ContractVersion || contract.Takes(a.Contract, a.ContractVersion)) &&
		proto.Equal(a.Input, b.Input) && a.CapMicrodollars == b.CapMicrodollars && slices.Equal(a.Unlike, b.Unlike) &&
		slices.EqualFunc(a.Bindings, b.Bindings, func(x, y *taskv1.Binding) bool { return proto.Equal(x, y) })
}

// checkOwner allows only an active attempt to submit, and only work that its
// own contract permits.
func (s *step) checkOwner(lease *taskv1.Lease, wanted contract.Definition) error {
	owner, _, err := s.leased(lease)
	if err != nil {
		return err
	}
	allowed, err := contractOf(owner)
	if err != nil {
		return refuse(Conflict, "%v", err)
	}
	for _, effect := range wanted.Effects {
		if !slices.Contains(allowed.Effects, effect) {
			return refuse(Invalid, "%s may not ask for %s, which can %s", allowed.Name, wanted.Name, effect)
		}
	}
	return nil
}

// leased returns the task and attempt that a lease allows to act now.
func (s *step) leased(lease *taskv1.Lease) (*taskv1.Task, *taskv1.Attempt, error) {
	task := s.tree.Task(lease.GetTask())
	if task == nil {
		return nil, nil, refuse(NotFound, "no task %q", lease.GetTask())
	}
	attempt := active(task)
	if attempt == nil || attempt.Number != lease.Attempt {
		return nil, nil, refuse(Conflict, "attempt %d of %s is over", lease.Attempt, task.Id)
	}
	return task, attempt, nil
}

// Claim starts an attempt at one ready task.
type Claim struct {
	Task   string
	Worker string
	Offer  *taskv1.Offer
	// Routed permits the scheduler to try this plan during a plan wait.
	Routed bool
	// Why says why the scheduler chose this offer over others, for the history.
	Why string
	// StandsInFor is the plan that this offer takes the place of, because it is used up.
	StandsInFor string
}

// Claimable reports whether an offer may start a task now, and if not, why.
func (t *Tree) Claimable(task *taskv1.Task, offer *taskv1.Offer, now time.Time) error {
	return t.claimable(task, offer, now, false)
}

// Routable checks an offer selected by the scheduler's routing policy.
func (t *Tree) Routable(task *taskv1.Task, offer *taskv1.Offer, now time.Time) error {
	return t.claimable(task, offer, now, true)
}

func (t *Tree) claimable(task *taskv1.Task, offer *taskv1.Offer, now time.Time, routed bool) error {
	waiting := task.NotBefore != nil && now.Before(task.NotBefore.AsTime())
	switch {
	case offer.GetImplementation() == "" || offer.ImplementationVersion == "":
		return refuse(Invalid, "an offer needs the name and version of an implementation")
	case task.State != taskv1.State_STATE_READY || task.Human:
		return refuse(Conflict, "%s is not waiting for a worker", task.Id)
	case task.Contract != offer.Contract || task.ContractVersion != offer.ContractVersion && !currentFor(task, offer.ContractVersion):
		return refuse(Conflict, "%s needs %s version %d", task.Id, task.Contract, task.ContractVersion)
	case waiting && (!routed || offer.Quota == "" || !PlanWindow(task) || now.Before(task.Attempts[len(task.Attempts)-1].PauseUntil.AsTime())):
		return refuse(Conflict, "%s is waiting for %s", task.Id, task.WaitingFor)
	case offer.Quota != "" && now.Before(PlanWaits(task)[offer.Quota]):
		return refuse(Conflict, "%s is waiting for plan %s", task.Id, offer.Quota)
	case offer.MaxMicrodollars < 0:
		return refuse(Invalid, "a cost cannot be negative")
	case len(offer.Quota) > maxQuotaLength:
		// Cut or dropped, it would read as money or as another plan.
		return refuse(Invalid, "the name of a quota has at most %d bytes", maxQuotaLength)
	}
	for _, id := range task.Unlike {
		if madeBy(t.Task(id)) == provider(offer.Implementation) {
			return refuse(Conflict, "%s needs another provider than %s", task.Id, id)
		}
	}
	// While servers are being replaced, one that lacks this version of the
	// contract leaves the task to another, because it could not check the value.
	wanted, err := contractOf(task)
	if err != nil {
		return refuse(Conflict, "%v", err)
	}
	if offer.MaxMicrodollars > 0 {
		if !slices.Contains(wanted.Effects, contractv1.Effect_EFFECT_SPEND_MONEY) {
			return refuse(Invalid, "%s does not permit spending", task.Contract)
		}
		if left := t.Left(); offer.MaxMicrodollars > left {
			return &Refusal{
				Kind:    Conflict,
				Message: fmt.Sprintf("%s is held by its budget: an attempt may cost %d and %d is left", task.Id, offer.MaxMicrodollars, left),
				cause:   ErrUnaffordable,
			}
		}
	}
	return nil
}

func (c Claim) apply(s *step) error {
	task := s.tree.Task(c.Task)
	if task == nil {
		return refuse(NotFound, "no task %q", c.Task)
	}
	if c.Worker == "" {
		return refuse(Invalid, "a claim needs the name of the worker")
	}
	if err := s.tree.claimable(task, c.Offer, s.env.Now, c.Routed); err != nil {
		if errors.Is(err, ErrUnaffordable) {
			if lowest := task.UnaffordableMicrodollars; lowest == 0 || c.Offer.MaxMicrodollars < lowest {
				task.UnaffordableMicrodollars = c.Offer.MaxMicrodollars
			}
			if s.env.DatePrices && task.UnaffordableSince == nil {
				task.UnaffordableSince = s.now()
			}
		}
		return err
	}
	if err := s.withinMonth(task, c.Offer); err != nil {
		return err
	}
	task.MonthlyHeldMicrodollars = 0
	attempt := &taskv1.Attempt{
		Number: int32(len(task.Attempts) + 1), Worker: c.Worker,
		Implementation: c.Offer.Implementation, ImplementationVersion: c.Offer.ImplementationVersion,
		State: taskv1.AttemptState_ATTEMPT_STATE_ACTIVE, StartedAt: s.now(), RetiredView: s.retiredView(task),
		Deadline: timestamppb.New(s.env.Now.Add(s.env.Lease)), ReservedMicrodollars: c.Offer.MaxMicrodollars,
		Build: boundedBuild(c.Offer.Build), Quota: c.Offer.Quota, StandsInFor: c.StandsInFor,
	}
	task.Attempts = append(task.Attempts, attempt)
	why := c.Why
	if why != "" {
		why = " (" + why + ")"
	}
	s.move(task, taskv1.State_STATE_RUNNING, "attempt %d by %s, using %s%s", attempt.Number, c.Worker, c.Offer.Implementation, why)
	return nil
}

// withinMonth refuses a billed attempt that the month's budget cannot cover,
// and records on the task the lowest price that was refused.
func (s *step) withinMonth(task *taskv1.Task, offer *taskv1.Offer) error {
	price := offer.MaxMicrodollars
	if price == 0 || offer.Quota != "" {
		return nil
	}
	left := s.monthLeft()
	if price <= left {
		return nil
	}
	if lowest := task.MonthlyHeldMicrodollars; lowest == 0 || price < lowest {
		task.MonthlyHeldMicrodollars = price
	}
	return &Refusal{
		Kind:    Conflict,
		Message: fmt.Sprintf("%s is held by the monthly budget: an attempt may cost %d and %d is left", task.Id, price, max(left, 0)),
		cause:   ErrOverMonthlyBudget,
	}
}

// monthLeft returns what is left of this month's budget, which is less than
// nothing if more was spent than it allows.
func (s *step) monthLeft() int64 {
	budget := s.env.MonthlyBudget
	if budget <= 0 {
		return 0
	}
	since := MonthStart(s.env.Now)
	spent := CommittedSince(s.tree.Tasks(), since)
	if s.env.SpentElsewhere != nil {
		spent = add(spent, s.env.SpentElsewhere(since))
	}
	return budget - spent
}

// retiredView returns the retirement that a new attempt has seen. It looks
// again each time, because one may have committed while the task was ready, or
// between attempts. A task with children does not: the new attempt gets the
// same children back, so its result may rest on work from before a retirement,
// and it keeps what the attempt before it saw.
func (s *step) retiredView(task *taskv1.Task) int64 {
	// Only an earlier attempt can have left children.
	if before := len(task.Attempts); before > 0 {
		for id := range s.tree.tasks {
			if Owner(id) == task.Id {
				return task.Attempts[before-1].RetiredView
			}
		}
	}
	if view := s.env.FindView(task.Contract, task.CompleteInput); view != nil && view.Retired {
		return view.ID
	}
	return 0
}

// Renew extends the lease of an active attempt.
type Renew struct{ Lease *taskv1.Lease }

func (c Renew) apply(s *step) error {
	_, attempt, err := s.leased(c.Lease)
	if err != nil {
		return err
	}
	// Another server may have granted a longer lease.
	if later := s.env.Now.Add(s.env.Lease); later.After(attempt.Deadline.AsTime()) {
		attempt.Deadline = timestamppb.New(later)
	}
	return nil
}

// Finish ends an active attempt with its result.
type Finish struct {
	Request *taskv1.FinishRequest
	// Routed identifies the plans allowed to postpone independently.
	Routed func(contract, plan string) bool
}

func (c Finish) apply(s *step) error {
	r := c.Request
	task, attempt, err := s.leased(r.Lease)
	if err != nil {
		if s.alreadyFinished(r) {
			return nil
		}
		return err
	}
	switch result := r.Result.(type) {
	case *taskv1.FinishRequest_Value:
		promised, err := contractOf(task)
		if err != nil {
			return refuse(Elsewhere, "%v", err)
		}
		value, err := promised.CheckTaskOutput(task.Id, task.CompleteInput, result.Value)
		if err != nil {
			s.breakAttempt(task, attempt, err.Error())
			break
		}
		s.end(attempt, taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED, "")
		s.succeed(task, value, "attempt %d returned a value", attempt.Number)
	case *taskv1.FinishRequest_HandOffTo:
		child, err := s.checkHandoff(task, result.HandOffTo)
		if err != nil {
			return err
		}
		s.end(attempt, taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF, "")
		task.HandedOffTo = child.Id
		s.move(task, taskv1.State_STATE_HANDED_OFF, "attempt %d handed off to %s", attempt.Number, child.Id)
		s.dropUnneeded(task)
	case *taskv1.FinishRequest_Failure:
		if !reportable(result.Failure.GetReason()) {
			return refuse(Invalid, "a worker cannot report %s", result.Failure.GetReason())
		}
		if result.Failure.Explanation == "" {
			return refuse(Invalid, "a failure needs an explanation")
		}
		failure := &taskv1.Failure{Reason: result.Failure.Reason, Explanation: result.Failure.Explanation, Cause: result.Failure.Cause}
		if cause := s.tree.Task(failure.Cause); failure.Cause != "" && (cause == nil || Owner(cause.Id) != task.Id || cause.Outcome.GetFailure() == nil) {
			return refuse(Invalid, "%s has no child %q that failed", task.Id, failure.Cause)
		}
		if failure.Reason == taskv1.Reason_REASON_DEPENDENCY_FAILED && failure.Cause == "" {
			return refuse(Invalid, "a failed dependency needs the name of the child")
		}
		s.end(attempt, taskv1.AttemptState_ATTEMPT_STATE_FAILED, failure.Explanation)
		s.fail(task, failure)
	case *taskv1.FinishRequest_RetryBecause:
		if result.RetryBecause == "" {
			return refuse(Invalid, "trying again needs a reason")
		}
		s.breakAttempt(task, attempt, result.RetryBecause)
	case *taskv1.FinishRequest_Postpone:
		delay, waitingFor := result.Postpone.GetDelay().AsDuration(), result.Postpone.GetWaitingFor()
		if result.Postpone.GetDelay().CheckValid() != nil || delay <= 0 || waitingFor == "" {
			return refuse(Invalid, "postponing needs a delay and a reason")
		}
		s.end(attempt, taskv1.AttemptState_ATTEMPT_STATE_POSTPONED, waitingFor)
		attempt.QuotaLimited = result.Postpone.QuotaLimited && !result.Postpone.Incompatible
		why := "postponed: " + waitingFor
		if (result.Postpone.QuotaLimited || result.Postpone.Unavailable || result.Postpone.Incompatible) &&
			attempt.Quota != "" && c.Routed != nil && c.Routed(task.Contract, attempt.Quota) {
			attempt.PlanRetryAt = timestamppb.New(s.env.Now.Add(delay))
			if result.Postpone.Incompatible {
				attempt.PlanRetryAt = timestamppb.New(IncompatibleUntil())
			}
		}
		s.postpone(task, delay, waitingFor, why)
	default:
		return refuse(Invalid, "finishing needs a result")
	}
	// Only here, because a refused result must leave no trace.
	attempt.Models, attempt.FinishedBy = boundedNames(r.Models), fingerprint(r)
	return nil
}

func (s *step) breakAttempt(task *taskv1.Task, attempt *taskv1.Attempt, why string) {
	s.end(attempt, taskv1.AttemptState_ATTEMPT_STATE_FAILED, why)
	s.retry(task, fmt.Sprintf("attempt %d broke: %s", attempt.Number, why))
}

// alreadyFinished recognizes a repeated request whose first answer was lost.
func (s *step) alreadyFinished(r *taskv1.FinishRequest) bool {
	attempts := s.tree.Task(r.Lease.GetTask()).GetAttempts()
	number := int(r.Lease.GetAttempt())
	return number >= 1 && number <= len(attempts) && bytes.Equal(attempts[number-1].FinishedBy, fingerprint(r))
}

// fingerprint identifies a request to finish.
func fingerprint(r *taskv1.FinishRequest) []byte {
	// This fails only for text that is not UTF-8, which cannot arrive.
	encoded, _ := proto.MarshalOptions{Deterministic: true}.Marshal(r)
	sum := sha256.Sum256(encoded)
	return sum[:]
}

// reportable limits the reasons a worker may give to those about the work
// itself. The others are decided by these rules.
func reportable(reason taskv1.Reason) bool {
	switch reason {
	case taskv1.Reason_REASON_INVALID_INPUT, taskv1.Reason_REASON_INSUFFICIENT_INFORMATION,
		taskv1.Reason_REASON_NOT_POSSIBLE, taskv1.Reason_REASON_NOT_PERMITTED,
		taskv1.Reason_REASON_BUDGET_EXHAUSTED, taskv1.Reason_REASON_DEPENDENCY_FAILED:
		return true
	default:
		return false
	}
}

func (s *step) checkHandoff(task *taskv1.Task, key string) (*taskv1.Task, error) {
	child := s.tree.Task(task.Id + "/" + key)
	if child == nil || Owner(child.Id) != task.Id {
		return nil, refuse(Invalid, "%s has no child %q to hand off to", task.Id, key)
	}
	promised, err := contractOf(task)
	if err != nil {
		return nil, refuse(Elsewhere, "%v", err)
	}
	offered, err := contractOf(child)
	if err != nil {
		return nil, refuse(Elsewhere, "%v", err)
	}
	if offered.Output != promised.Output {
		return nil, refuse(Invalid, "%s must return %s, but %s returns %s", task.Id, promised.Output, child.Id, offered.Output)
	}
	return child, nil
}

// dropUnneeded cancels the children that the one taking over does not depend on.
// Nobody can use their values any more, and they would spend from the same cap.
func (s *step) dropUnneeded(task *taskv1.Task) {
	needed := map[string]bool{}
	var need func(id string)
	need = func(id string) {
		if needed[id] {
			return
		}
		needed[id] = true
		for _, binding := range s.tree.Task(id).Bindings {
			need(sibling(id, binding.From))
		}
	}
	need(task.HandedOffTo)
	for _, child := range s.tree.Tasks() {
		if Owner(child.Id) == task.Id && !needed[child.Id] && !Final(child.State) {
			s.cancel(child, "its owner handed off to a task that does not need it", task.Id)
		}
	}
}

// Answer fulfils a task that waits for a person.
type Answer struct {
	Task string
	By   string
	// ContractVersion is the one that the person's program was built with.
	ContractVersion int32
	Value           *anypb.Any
}

func (c Answer) apply(s *step) error {
	task := s.tree.Task(c.Task)
	if task == nil {
		return refuse(NotFound, "no task %q", c.Task)
	}
	if !task.Human {
		return refuse(Invalid, "%s is not waiting for a person", task.Id)
	}
	if c.By == "" {
		return refuse(Invalid, "an answer needs the name of who gave it")
	}
	promised, err := contractOf(task)
	if err != nil {
		return refuse(Conflict, "%v", err)
	}
	if c.ContractVersion != promised.Version {
		return refuse(Conflict, "%s needs an answer under version %d of its contract, not %d", task.Id, promised.Version, c.ContractVersion)
	}
	if task.CompleteInput == nil {
		return refuse(Conflict, "%s cannot be answered now: it is %s", task.Id, task.State)
	}
	value, err := promised.CheckTaskOutput(task.Id, task.CompleteInput, c.Value)
	if err != nil {
		return refuse(Invalid, "%v", err)
	}
	if task.State == taskv1.State_STATE_SUCCEEDED && task.ReusedView == 0 && task.Attempts[0].Worker == c.By && proto.Equal(value, task.Outcome.GetValue()) {
		return nil
	}
	if task.State != taskv1.State_STATE_READY {
		return refuse(Conflict, "%s cannot be answered now: it is %s", task.Id, task.State)
	}
	task.Attempts = append(task.Attempts, &taskv1.Attempt{
		Number: 1, Worker: c.By, Implementation: "person", ImplementationVersion: "1",
		State: taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED, StartedAt: s.now(), EndedAt: s.now(),
		RetiredView: s.retiredView(task),
	})
	s.succeed(task, value, "answered by %s", c.By)
	return nil
}

// Cancel stops a task and everything below it.
type Cancel struct{ Task, Reason string }

func (c Cancel) apply(s *step) error {
	task := s.tree.Task(c.Task)
	if task == nil {
		return refuse(NotFound, "no task %q", c.Task)
	}
	if c.Reason == "" {
		return refuse(Invalid, "cancelling a task needs a reason")
	}
	if !Final(task.State) {
		s.cancel(task, "cancelled: "+c.Reason, "")
	}
	return nil
}

// ReportUsage records what an attempt really cost in total. It is accepted even
// after the attempt has ended, because the money was spent either way.
type ReportUsage struct {
	Lease *taskv1.Lease
	Usage *taskv1.Usage
}

func (c ReportUsage) apply(s *step) error {
	task := s.tree.Task(c.Lease.GetTask())
	if task == nil || c.Lease.Attempt < 1 || int(c.Lease.Attempt) > len(task.Attempts) {
		return refuse(NotFound, "no attempt %d of %q", c.Lease.GetAttempt(), c.Lease.GetTask())
	}
	if c.Usage == nil || min(c.Usage.Microdollars, c.Usage.InputTokens, c.Usage.OutputTokens,
		c.Usage.GetCachedInputTokens(), c.Usage.GetCacheWriteInputTokens(), c.Usage.GetReasoningTokens()) < 0 {
		return refuse(Invalid, "a usage report needs a cost, and its numbers cannot be negative")
	}
	attempt := task.Attempts[c.Lease.Attempt-1]
	if attempt.Usage != nil {
		// A repeat changes nothing. Usage that was stored without a time stays
		// without one, because this is not when it first arrived.
		if !proto.Equal(attempt.Usage, c.Usage) {
			return refuse(Conflict, "attempt %d of %s has already reported a different cost", c.Lease.Attempt, task.Id)
		}
		return nil
	}
	attempt.Usage, attempt.UsageReportedAt = proto.CloneOf(c.Usage), s.now()
	return nil
}

// Workers name their commit and models, and a record must stay small. What is
// too much is dropped and not refused, so that no answer or cost is lost for it.
const (
	maxBuildLength = 100
	maxModelLength = 200
	maxModels      = 16
	maxQuotaLength = 100
)

func boundedBuild(commit string) string {
	if len(commit) > maxBuildLength {
		return build.Unknown // A part of a hash would name something else.
	}
	return commit
}

// boundedNames drops names that are too long, rather than cutting them into
// other names, and those beyond the most that are kept.
func boundedNames(names []string) []string {
	var kept []string
	for _, name := range names {
		if len(name) <= maxModelLength && len(kept) < maxModels {
			kept = append(kept, name)
		}
	}
	return kept
}

// currentFor reports whether a worker with this version of the task's contract
// has the current one, which takes the task's older one.
func currentFor(task *taskv1.Task, version int32) bool {
	d, err := contractOf(task)
	return err == nil && d.Version == version
}

// contractOf returns the contract a stored task was submitted under. This
// program may be older or newer than the one that stored the task, so the
// contract may be missing or have moved on to another version.
func contractOf(task *taskv1.Task) (contract.Definition, error) {
	d, err := contract.Find(task.Contract)
	if err == nil && !d.Takes(task.ContractVersion) {
		err = fmt.Errorf("%s needs version %d of %s, but this program has version %d",
			task.Id, task.ContractVersion, task.Contract, d.Version)
	}
	return d, err
}
