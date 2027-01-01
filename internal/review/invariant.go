package review

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/work"
)

// The three steps have different authority. Only the middle one asks a model.
var (
	ReadInvariant      = contract.Must[*reviewv1.ReadInvariantRequest, *reviewv1.ProjectInvariant]("denden.review.v1.InvariantService.ReadInvariant")
	FindProjectDefects = contract.Must[*reviewv1.FindProjectDefectsRequest, *reviewv1.ProjectReport]("denden.review.v1.InvariantService.FindProjectDefects").
				Promising(checkReport)
	// AvailableProjectDefects is the same search, which the provider of the second opinion
	// may do while the other's plan is used up. Reviews ask for this one.
	AvailableProjectDefects = contract.Must[*reviewv1.AvailableProjectDefectsRequest, *reviewv1.ProjectReport]("denden.review.v1.ReviewService.AvailableProjectDefects").
				Promising(func(in *reviewv1.AvailableProjectDefectsRequest, out *reviewv1.ProjectReport) error {
			return checkReport(plain(in), out)
		})
	ProjectFindings = contract.Must[*reviewv1.ProjectFindingsRequest, *reviewv1.Findings]("denden.review.v1.InvariantService.ProjectFindings").
			Promising(func(in *reviewv1.ProjectFindingsRequest, out *reviewv1.Findings) error {
			if !proto.Equal(out, findingsFor(in.Report)) {
				return errors.New("keep every defect and block unless the invariant passed")
			}
			return nil
		})
)

// The trusted deployment, never the proposed patch, chooses the rule and its version.
// Bind both inputs separately so a reused PrepareReview cannot skip the rule.
func submitDefects(ctx context.Context, t *work.Task, in *reviewv1.ReviewChangeRequest, material work.Handle[*reviewv1.Material]) (work.Handle[*reviewv1.Findings], error) {
	change := in.Change
	ref := project.Composition(change.GetRepository())
	if ref == nil || change.Base == change.Head {
		return work.Submit(ctx, t, "defects", FindDefects, &reviewv1.FindDefectsRequest{}, work.Bind("material", material))
	}
	rule, err := work.Submit(ctx, t, "invariant", ReadInvariant, &reviewv1.ReadInvariantRequest{Ref: ref})
	if err != nil {
		return work.Handle[*reviewv1.Findings]{}, err
	}
	bound := []work.Binding{work.Bind("material", material), work.Bind("invariant", rule)}
	report, err := work.Submit(ctx, t, "defects", AvailableProjectDefects, &reviewv1.AvailableProjectDefectsRequest{Ref: ref}, bound...)
	if err != nil {
		return work.Handle[*reviewv1.Findings]{}, err
	}
	return work.Submit(ctx, t, "findings", ProjectFindings, &reviewv1.ProjectFindingsRequest{}, work.Bind("report", report))
}

// projectVersion is that of the search for defects under the project's rules. v2 also
// tries out rules, v3 puts the task after the material, v4 shows of the long documents
// only the sections that concern the change, v5 ranks a break by its rule, and v6 shows
// once a patch that is the whole difference.
const projectVersion = "v6"

// upgradeDelay is how long ReadInvariant waits for a newer program before it looks again.
const upgradeDelay = 30 * time.Second

// readInvariant reads the rule from this program. During an upgrade a newer program may have
// asked for a version that this one does not know, and then the review waits for one that does.
func readInvariant(_ context.Context, _ *work.Task, in *reviewv1.ReadInvariantRequest) (work.Result[*reviewv1.ProjectInvariant], error) {
	none := work.Result[*reviewv1.ProjectInvariant]{}
	if rule := project.Invariant(in.Ref); rule != nil {
		return work.Return(rule)
	}
	if project.Newer(in.Ref) {
		return none, &work.Postponement{Delay: upgradeDelay, WaitingFor: "a program that knows this version of the project's invariant"}
	}
	return none, &work.Failure{Reason: taskv1.Reason_REASON_INVALID_INPUT, Explanation: "this is not the invariant that the project is reviewed against"}
}

const invariantForm = `,
    "invariant": {
      "type": "object",
      "properties": {
        "verdict": {"type": "string", "enum": ["pass", "fail", "unknown"]},
        "file": %s,
        "quote": {"type": "string"},
        "evidence": {"type": "string"}
      },
      "required": ["verdict", "file", "quote", "evidence"],
      "additionalProperties": false
    }`

type judgment struct {
	Verdict  string `json:"verdict"`
	File     string `json:"file"`
	Quote    string `json:"quote"`
	Evidence string `json:"evidence"`
}

func invariantQuestion(rule *reviewv1.ProjectInvariant) string {
	return "\n\nAlso assess this project invariant for this change: " + rule.Statement + "\n" + rule.Test +
		" Give pass, fail or unknown. Name one file shown in full after the change, quote part of one of its lines " +
		"character for character, and explain how it supports the verdict. If the change has no bearing on the invariant, " +
		"such as one of documentation or looks, give pass, quote any line of the file, and explain why. " +
		"Give unknown only if the change bears on the invariant and you cannot tell, and explain what is missing. Keep reporting all other defects."
}

// rulesQuestion asks about the project's other rules, in the same call.
func rulesQuestion(rules []project.Rule) string {
	if len(rules) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nThe project has these rules too. If the change breaks one, add a finding whose problem begins with " +
		"the mark of the rule, exactly as it stands here, and then shows the break with a case that can really happen. " +
		"Give the rank that the fault deserves. The rule may change it. What the documents already say on purpose at the base is no break. " +
		"Say nothing about a rule that the change keeps or does not concern.")
	for _, one := range rules {
		b.WriteString("\n" + one.Mark + " " + one.Statement + " " + one.Test)
		if !one.Blocks {
			b.WriteString(" If a break has to block the change by itself, report it once more without the mark.")
		}
	}
	return b.String()
}

// rankByRule gives each finding that a rule is broken the rank of the rule, whatever the
// model gave.
func rankByRule(found *reviewv1.Findings) {
	for _, f := range found.Findings {
		if rank, ok := project.Ruled(f.Problem); ok {
			f.Rank = rank
		}
	}
}

func trusted(in *reviewv1.FindProjectDefectsRequest) bool {
	change := in.Material.GetChange()
	return len(in.Material.GetCommits()) > 0 && change.GetBase() != change.GetHead() &&
		in.Ref != nil && proto.Equal(in.Ref, project.Composition(change.GetRepository())) &&
		proto.Equal(in.Invariant, project.Definition()) && len(files(in.Material)) > 0
}

func projectReviewer(m model.Model, plan string) work.Implementation {
	return work.Implement(FindProjectDefects, m.Name(), projectVersion, func(ctx context.Context, t *work.Task,
		in *reviewv1.FindProjectDefectsRequest,
	) (work.Result[*reviewv1.ProjectReport], error) {
		return assess(ctx, t, m, defects, in)
	}).Costing(m.MaxMicrodollars()).OnQuota(plan)
}

// AvailableProject returns a way to search a change for defects under the
// project's invariant, which the scheduler gives to a second provider only while the
// first one's plan is used up. It is shown fewer rule files if a change is large, so that
// the answer fits its price.
func AvailableProject(m model.Model, plan string) work.Implementation {
	k := defects
	k.room = standInRoom
	return available(m, plan, k)
}

func available(m model.Model, plan string, k kind) work.Implementation {
	return work.Implement(AvailableProjectDefects, m.Name(), projectVersion, func(ctx context.Context, t *work.Task,
		in *reviewv1.AvailableProjectDefectsRequest,
	) (work.Result[*reviewv1.ProjectReport], error) {
		return assess(ctx, t, m, k, plain(in))
	}).Costing(m.MaxMicrodollars()).OnQuota(plan)
}

// plain is the same question as FindProjectDefects asks.
func plain(in *reviewv1.AvailableProjectDefectsRequest) *reviewv1.FindProjectDefectsRequest {
	return &reviewv1.FindProjectDefectsRequest{Material: in.Material, Ref: in.Ref, Invariant: in.Invariant}
}

func assess(ctx context.Context, t *work.Task, m model.Model, k kind, in *reviewv1.FindProjectDefectsRequest) (work.Result[*reviewv1.ProjectReport], error) {
	none := work.Result[*reviewv1.ProjectReport]{}
	if !trusted(in) {
		return none, &work.Failure{Reason: taskv1.Reason_REASON_INVALID_INPUT, Explanation: "the project review lacks its trusted invariant or material"}
	}
	found, judgment, err := inspect(ctx, t, m, k, in.Material, in.Invariant)
	if err != nil {
		return none, err
	}
	return work.Return(judgment.report(in, found))
}

func (j judgment) report(in *reviewv1.FindProjectDefectsRequest, found *reviewv1.Findings) *reviewv1.ProjectReport {
	out := &reviewv1.ProjectReport{
		Change: in.Material.Change, Ref: in.Ref, File: j.File, Quote: j.Quote, Evidence: j.Evidence, Defects: found,
	}
	switch j.Verdict {
	case "pass":
		out.Verdict = reviewv1.Verdict_VERDICT_PASS
	case "fail":
		out.Verdict = reviewv1.Verdict_VERDICT_FAIL
	case "unknown":
		out.Verdict = reviewv1.Verdict_VERDICT_UNKNOWN
		out.Quote = ""
	}
	// Preserve every other defect even when the model omitted the assessment
	// or quoted something absent from the head.
	if checkReport(in, out) != nil {
		out.Verdict = reviewv1.Verdict_VERDICT_UNKNOWN
		out.File, out.Quote = files(in.Material)[0], ""
		out.Evidence = "The review did not supply a verdict with verifiable evidence."
	}
	return out
}

func checkReport(in *reviewv1.FindProjectDefectsRequest, out *reviewv1.ProjectReport) error {
	if !trusted(in) || !proto.Equal(out.Ref, in.Ref) || out.Change == nil ||
		!proto.Equal(out.Change, in.Material.GetChange()) || out.Defects == nil {
		return errors.New("a report needs its exact change, knowledge version and defects")
	}
	if err := grounded(in.Material, out.Defects); err != nil {
		return err
	}
	if strings.TrimSpace(out.Evidence) == "" || !slices.Contains(files(in.Material), out.File) {
		return errors.New("an invariant assessment needs evidence about a file of the material")
	}
	switch out.Verdict {
	case reviewv1.Verdict_VERDICT_UNKNOWN:
		if out.Quote == "" {
			return nil
		}
	case reviewv1.Verdict_VERDICT_PASS, reviewv1.Verdict_VERDICT_FAIL:
		for _, f := range in.Material.Files {
			if f.Path == out.File && strings.TrimSpace(out.Quote) != "" && strings.Contains(f.Text, out.Quote) {
				return nil
			}
		}
	}
	return errors.New("give a verdict with a quote from the file at the head, or say unknown")
}

func projectFindings(_ context.Context, _ *work.Task, in *reviewv1.ProjectFindingsRequest) (work.Result[*reviewv1.Findings], error) {
	return work.Return(findingsFor(in.Report))
}

func findingsFor(report *reviewv1.ProjectReport) *reviewv1.Findings {
	found := &reviewv1.Findings{Findings: slices.Clone(report.GetDefects().GetFindings())}
	if report.GetVerdict() != reviewv1.Verdict_VERDICT_PASS {
		ref := report.GetRef()
		found.Findings = append(found.Findings, &reviewv1.Finding{
			Source: "project invariant", Rank: reviewv1.Rank_RANK_BLOCKING, File: report.GetFile(),
			Problem: fmt.Sprintf("%s@%d %s: %s", ref.GetItem(), ref.GetVersion(), report.GetVerdict(), report.GetEvidence()),
		})
	}
	return found
}
