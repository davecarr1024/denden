package drift

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/work"
)

// Method is a way to compare.
type Method struct{ compare, judge work.Implementation }

// Directly returns the implementations with which a worker compares everything
// in one step.
func (m Method) Directly() []work.Implementation { return []work.Implementation{m.compare, m.judge} }

// PerProject returns the implementations with which a worker divides a
// comparison into a judgement of each project.
func (m Method) PerProject() []work.Implementation {
	return []work.Implementation{work.Implement(Compare, "per-project", version, comparePerProject), m.judge}
}

// ByRules finds claims that call a project a future idea although it has code.
func ByRules() Method {
	return Method{
		compare: work.Implement(Compare, "rules", version, func(_ context.Context, _ *work.Task, in *driftv1.CompareRequest) (work.Result[*driftv1.Findings], error) {
			found := &driftv1.Findings{}
			for _, one := range split(in) {
				found.Findings = append(found.Findings, applyRules(one).Findings...)
			}
			return work.Return(found)
		}),
		judge: work.Implement(Judge, "rules", version, func(_ context.Context, _ *work.Task, in *driftv1.JudgeRequest) (work.Result[*driftv1.Findings], error) {
			return work.Return(applyRules(in))
		}),
	}
}

// ByModel asks a language model.
func ByModel(m model.Model) Method {
	return Method{
		compare: work.Implement(Compare, m.Name(), version, func(ctx context.Context, t *work.Task, in *driftv1.CompareRequest) (work.Result[*driftv1.Findings], error) {
			return askModel(ctx, t, m, in)
		}).Costing(m.MaxMicrodollars()),
		judge: work.Implement(Judge, m.Name(), version, func(ctx context.Context, t *work.Task, in *driftv1.JudgeRequest) (work.Result[*driftv1.Findings], error) {
			return askModel(ctx, t, m, &driftv1.CompareRequest{
				Claims: &driftv1.Claims{Claims: in.Claims}, Facts: []*driftv1.Facts{in.Facts},
			})
		}).Costing(m.MaxMicrodollars()),
	}
}

// OnQuota returns the method as one whose model draws on the named plan and
// bills no money, or, for "", as one that is billed.
func (m Method) OnQuota(plan string) Method {
	m.compare, m.judge = m.compare.OnQuota(plan), m.judge.OnQuota(plan)
	return m
}

// split divides a comparison into one judgement for each project.
func split(in *driftv1.CompareRequest) []*driftv1.JudgeRequest {
	var all []*driftv1.JudgeRequest
	for _, facts := range in.Facts {
		one := &driftv1.JudgeRequest{Facts: facts}
		for _, claim := range in.Claims.GetClaims() {
			if claim.Project == facts.Repository.GetName() {
				one.Claims = append(one.Claims, claim)
			}
		}
		all = append(all, one)
	}
	return all
}

var future = regexp.MustCompile(`(?i)\b(future (project )?designs?|not (yet )?started|planned|proposal)\b`)

func applyRules(in *driftv1.JudgeRequest) *driftv1.Findings {
	found := &driftv1.Findings{}
	if in.Facts.GetTestFiles() == 0 {
		return found // It may well be only an idea.
	}
	for _, claim := range in.Claims {
		if claim.Project == in.Facts.Repository.GetName() && (future.MatchString(claim.Heading) || future.MatchString(claim.Text)) {
			found.Findings = append(found.Findings, &driftv1.Finding{
				Project: claim.Project, Claim: claim,
				Contradiction: fmt.Sprintf("The project exists: it has %d files, %d of them tests.", in.Facts.Files, in.Facts.TestFiles),
			})
		}
	}
	return found
}

func comparePerProject(ctx context.Context, t *work.Task, in *driftv1.CompareRequest) (work.Result[*driftv1.Findings], error) {
	p := work.NewPlan(ctx, t)
	var judgements []work.Handle[*driftv1.Findings]
	for i, one := range split(in) {
		judgements = append(judgements, work.Step(p, fmt.Sprintf("project-%d", i+1), Judge, one))
	}
	if p.Err != nil {
		return work.Result[*driftv1.Findings]{}, p.Err
	}
	all := &driftv1.Findings{}
	for _, judgement := range judgements {
		found, err := work.Await(ctx, t, judgement)
		if err != nil {
			return work.Result[*driftv1.Findings]{}, err
		}
		all.Findings = append(all.Findings, found.Findings...)
	}
	return work.Return(all)
}

// quoting is what Compare and Judge promise about their findings.
func quoting(claims []*driftv1.Claim, facts []*driftv1.Facts, out *driftv1.Findings) error {
	for i, finding := range out.Findings {
		quoted := slices.ContainsFunc(claims, func(c *driftv1.Claim) bool {
			return c.Project == finding.Project && proto.Equal(c, finding.Claim)
		})
		known := slices.ContainsFunc(facts, func(f *driftv1.Facts) bool { return f.GetRepository().GetName() == finding.Project })
		if finding.Project == "" || !quoted || !known || strings.TrimSpace(finding.Contradiction) == "" {
			return fmt.Errorf("finding %d must quote a claim about a project whose facts are known, and say what contradicts it", i+1)
		}
	}
	return nil
}

// choosing is what Choose promises.
func choosing(in *driftv1.ChooseRequest, out *driftv1.Choice) error {
	for _, position := range out.Accepted {
		if count := len(in.Findings.GetFindings()); position < 1 || int(position) > count {
			return fmt.Errorf("finding %d was chosen, but there are %d", position, count)
		}
	}
	return nil
}
