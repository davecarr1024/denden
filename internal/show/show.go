// Package show describes tasks and values in words, the same for the command
// line and the pages.
package show

import (
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/anypb"

	contractv1 "github.com/davecarr1024/denden/gen/denden/contract/v1"
	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/drift"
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
	case t.UnaffordableMicrodollars > 0:
		return "waiting for budget"
	case t.State == taskv1.State_STATE_READY && t.WaitingFor != "":
		return "waiting for " + t.WaitingFor
	default:
		return StateName(t.State)
	}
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

// Models names the models that answered in an attempt, and says of which the
// exact version is not known.
func Models(a *taskv1.Attempt) string {
	exact, unresolved := a.Usage.GetModels(), a.Usage.GetUnresolvedModels()
	if a.Usage == nil {
		exact, unresolved = a.UnpricedModels.GetModels(), a.UnpricedModels.GetUnresolvedModels()
	}
	names := slices.Clone(exact)
	for _, name := range unresolved {
		names = append(names, name+" (exact version not known)")
	}
	if len(names) == 0 {
		return "-"
	}
	return drift.OneLine(strings.Join(names, ", "))
}

// MaySpend reports whether the contract of a task permits spending.
func MaySpend(t *taskv1.Task) bool {
	d, err := contract.Find(t.Contract)
	return err == nil && slices.Contains(d.Effects, contractv1.Effect_EFFECT_SPEND_MONEY)
}

// Dollars writes an amount of money, exactly.
func Dollars(micro int64) string {
	fraction := strings.TrimSuffix(fmt.Sprintf("%06d", micro%1e6), "00")
	return fmt.Sprintf("$%d.%s", micro/1e6, fraction)
}

// Cost adds up a task's own attempts, and apart from them the reservations
// whose real cost was never reported.
func Cost(t *taskv1.Task) string {
	var spent, unknown int64
	for _, a := range t.Attempts {
		if a.Usage == nil && a.ReservedMicrodollars > 0 {
			unknown += a.ReservedMicrodollars
		}
		spent += a.Usage.GetMicrodollars()
	}
	if unknown > 0 {
		return fmt.Sprintf("%s and %s set aside, real cost unknown", Dollars(spent), Dollars(unknown))
	}
	return Dollars(spent)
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
