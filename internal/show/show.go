// Package show describes tasks and values in words, the same for the command
// line and the pages.
package show

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/anypb"

	contractv1 "github.com/davecarr1024/denden/gen/denden/contract/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/drift"
	"github.com/davecarr1024/denden/internal/task"
)

// AnswerForm names the fields that an answer can have.
func AnswerForm(t *taskv1.Task) string {
	d, err := contract.Find(t.Contract)
	if err != nil {
		return "value that this program does not know"
	}
	// A contract is only found together with its types.
	found, _ := protoregistry.GlobalFiles.FindDescriptorByName(d.Output)
	var fields []string
	for i := range found.(protoreflect.MessageDescriptor).Fields().Len() {
		field := found.(protoreflect.MessageDescriptor).Fields().Get(i)
		kind := field.Kind().String()
		if field.IsList() {
			kind = "list of " + kind
		}
		fields = append(fields, fmt.Sprintf("%q: %s", field.JSONName(), kind))
	}
	return fmt.Sprintf("%s: {%s}", d.Output.Name(), strings.Join(fields, ", "))
}

// State describes where a task stands, including why it waits.
func State(t *taskv1.Task) string {
	switch {
	case t.Stalled:
		return "waiting for another server"
	case t.State == taskv1.State_STATE_READY && t.Human:
		return "waiting for a person"
	case task.PlanWindow(t):
		return planWaits(t)
	case t.MonthlyHeldMicrodollars > 0:
		return "held by the monthly budget"
	case t.UnaffordableMicrodollars > 0:
		return "waiting for budget"
	case t.State == taskv1.State_STATE_READY && t.WaitingFor != "":
		return "waiting for " + t.WaitingFor
	default:
		return StateName(t.State)
	}
}

// planWaits shows the retry times outstanding at the last postponement.
func planWaits(t *taskv1.Task) string {
	waits := task.PlanWaits(t)
	var parts []string
	for _, plan := range slices.Sorted(maps.Keys(waits)) {
		if at := waits[plan]; at.Equal(task.IncompatibleUntil()) {
			parts = append(parts, plan+" unsupported for this task")
		} else if at.After(t.Attempts[len(t.Attempts)-1].EndedAt.AsTime()) {
			parts = append(parts, plan+" retry from "+at.Format(time.RFC3339Nano))
		}
	}
	if t.UnaffordableMicrodollars > 0 {
		parts = append(parts, "waiting for budget")
	}
	return drift.OneLine(strings.Join(parts, " · "))
}

// StateName is the word for a state.
func StateName(s taskv1.State) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(s.String(), "STATE_"), "_", " "))
}

// FulfilledBy names what fulfilled a task, or is fulfilling it.
func FulfilledBy(t *taskv1.Task) string {
	switch {
	case t.ReusedView != 0:
		return fmt.Sprintf("view %d", t.ReusedView)
	case len(t.Attempts) == 0:
		return "-"
	default:
		return t.Attempts[len(t.Attempts)-1].Implementation
	}
}

// Commit names the commit that an attempt ran from, shortened.
func Commit(a *taskv1.Attempt) string {
	switch a.Build {
	case "": // A person, or a worker from before commits were recorded.
		return "-"
	case build.Unknown:
		return "not known"
	}
	// What follows a hyphen says how the copy differed from its commit.
	hash, changed, found := strings.Cut(a.Build, "-")
	short := fmt.Sprintf("%.12s", hash)
	if found {
		short += "-" + changed
	}
	return drift.OneLine(short)
}

// Models names the models that answered in an attempt, as reported.
func Models(a *taskv1.Attempt) string {
	if len(a.Models) == 0 {
		return "-"
	}
	return drift.OneLine(strings.Join(a.Models, ", "))
}

// Tokens says what an attempt's models read and wrote. A part that is not named
// is not known.
func Tokens(a *taskv1.Attempt) string {
	u := a.Usage
	if u == nil {
		return "-"
	}
	read := parts(part{u.CachedInputTokens, "cached"}, part{u.CacheWriteInputTokens, "cache write"})
	wrote := parts(part{u.ReasoningTokens, "reasoning"})
	switch {
	case u.InputTokens > 0 || u.OutputTokens > 0 || read != "" || wrote != "":
		return fmt.Sprintf("%d in%s, %d out%s", u.InputTokens, read, u.OutputTokens, wrote)
	case u.Microdollars > 0: // A model was paid, and did not say how much it read.
		return "not reported"
	}
	return "none"
}

type part struct {
	tokens *int64
	name   string
}

func parts(all ...part) string {
	var known []string
	for _, p := range all {
		if p.tokens != nil {
			known = append(known, fmt.Sprintf("%d %s", *p.tokens, p.name))
		}
	}
	if len(known) == 0 {
		return ""
	}
	return " (" + strings.Join(known, ", ") + ")"
}

// MaySpend reports whether the contract of a task permits spending. The effects
// can differ between versions, so it is false for a task of a version that this
// server does not know, whatever that version permits.
func MaySpend(t *taskv1.Task) bool { return permits(t, contractv1.Effect_EFFECT_SPEND_MONEY) }

// MayStore reports whether the contract of a task permits storing knowledge. As
// for MaySpend, it is false for a version that this server does not know.
func MayStore(t *taskv1.Task) bool { return permits(t, contractv1.Effect_EFFECT_WRITE_KNOWLEDGE) }

func permits(t *taskv1.Task, effect contractv1.Effect) bool {
	d, err := contract.Find(t.Contract)
	return err == nil && d.Version == t.ContractVersion && slices.Contains(d.Effects, effect)
}

// Dollars writes an amount of money, exactly.
func Dollars(micro int64) string {
	fraction := strings.TrimSuffix(fmt.Sprintf("%06d", micro%1e6), "00")
	return fmt.Sprintf("$%d.%s", micro/1e6, fraction)
}

// Cost adds up the money of a task's own attempts, and apart from it the
// reservations whose real cost was never reported. An attempt on a plan bills no
// money, so for each plan it says instead what counts against the cap.
func Cost(t *taskv1.Task) string {
	var spent, unknown int64
	plans := map[string][]*taskv1.Attempt{}
	for _, a := range t.Attempts {
		if a.Quota != "" {
			name := drift.OneLine(a.Quota)
			plans[name] = append(plans[name], a)
			continue
		}
		if a.Usage == nil && a.ReservedMicrodollars > 0 {
			unknown += a.ReservedMicrodollars
		}
		spent += a.Usage.GetMicrodollars()
	}
	money := Dollars(spent)
	if unknown > 0 {
		money = fmt.Sprintf("%s and %s set aside, real cost unknown", money, Dollars(unknown))
	}
	if len(plans) == 0 {
		return money
	}
	if spent == 0 && unknown == 0 {
		money = "no money"
	}
	said := []string{money}
	for _, name := range slices.Sorted(maps.Keys(plans)) {
		used := task.NewTree(&taskv1.Task{Attempts: plans[name]}).Committed()
		said = append(said, fmt.Sprintf("%s of the cap used on %s", Dollars(used), name))
	}
	return strings.Join(said, "; ")
}

// ShortName is the last part of a full name.
func ShortName(full string) string { return full[strings.LastIndex(full, ".")+1:] }

// Value writes a value for a person to read.
func Value(value *anypb.Any) string {
	message, err := value.UnmarshalNew()
	if err != nil {
		return fmt.Sprintf("a %s, which this program does not know", value.MessageName())
	}
	switch m := message.(type) {
	case *driftv1.Report:
		return m.Text
	case *decisionv1.DecideRequest:
		return briefText(m.Brief)
	case *decisionv1.ApproveRequest:
		return briefText(m.Brief) + "\n\nOnly the owner can say yes, on the page of this decision."
	case *driftv1.ChooseRequest:
		var b strings.Builder
		for i, f := range m.Findings.GetFindings() {
			_, _ = fmt.Fprintf(&b, "%d. %s\n   claim: %s\n   fact:  %s\n", i+1,
				drift.OneLine(f.Project), drift.Quote(f.Claim), drift.OneLine(f.Contradiction))
		}
		if b.Len() == 0 {
			return "Nothing was found, so there is nothing to accept."
		}
		return b.String() + "Accept the findings that are right by their numbers."
	}
	return protojson.MarshalOptions{Multiline: true}.Format(message)
}

// briefText writes a brief for a terminal, without what could move its cursor.
func briefText(brief *decisionv1.Brief) string {
	parts := []string{brief.GetTitle(), brief.GetSummary()}
	if brief.GetReply() != "" {
		parts = append(parts, brief.Reply)
	}
	for _, fact := range brief.GetFacts() {
		parts = append(parts, fact.Label+": "+fact.Value)
	}
	for i, stage := range brief.GetStages() {
		line := fmt.Sprintf("stage %d: %s", i+1, stage.Label)
		if stage.New {
			line += " (new)"
		}
		parts = append(parts, line)
	}
	for _, section := range brief.GetSections() {
		parts = append(parts, section.Heading+": "+section.Text)
		for _, detail := range section.Details {
			parts = append(parts, "- "+detail.Title+"\n"+detail.Text)
		}
	}
	for _, link := range brief.GetLinks() {
		at := link.GetUrl() + link.GetTask()
		if item := link.GetItem(); item != nil {
			at = fmt.Sprintf("%s, version %d", item.Item, item.Version)
		}
		parts = append(parts, link.Label+": "+at)
	}
	for _, option := range brief.GetOptions() {
		parts = append(parts, fmt.Sprintf("choice %q: %s", option.Key, option.Label))
	}
	return strings.Map(func(r rune) rune {
		if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			return unicode.ReplacementChar
		}
		return r
	}, strings.Join(parts, "\n\n"))
}

// Visible shows the control and formatting characters in text, some of which
// comes from strangers' repositories. They could otherwise hide or reorder it.
func Visible(text string) string {
	var b strings.Builder
	for _, r := range text {
		if r != '\n' && r != '\t' && unicode.In(r, unicode.Cc, unicode.Cf) {
			_, _ = fmt.Fprintf(&b, "[U+%04X]", r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
