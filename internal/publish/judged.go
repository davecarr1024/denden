package publish

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/work"
)

// judgment is what a model that wrote none of a change said about it.
type judgment struct {
	task   *taskv1.Task
	asked  *changev1.JudgeChangeRequest
	answer changev1.Judgment_Answer
	reason string
}

// judgments returns every judgment that was asked for of a patch in one work, and whether
// each counts: one attempt made it, by another provider than wrote the patch.
func (p Publisher) judgments(ctx context.Context, t *work.Task, patch *changev1.Patch) (found []judgment, count []bool, err error) {
	tasks, err := p.tree(ctx, t)
	writers := writers(tasks, patch)
	wrote := map[string]bool{"": true} // Nobody known is nobody else.
	for _, one := range tasks {
		if slices.Contains(writers, one.Id) {
			wrote[provider(one)] = true
		}
	}
	for _, one := range tasks {
		asked, said := &changev1.JudgeChangeRequest{}, &changev1.Judgment{}
		if one.Contract != judge.JudgeChange.Name || one.Input.UnmarshalTo(asked) != nil || !proto.Equal(asked.Patch, patch) {
			continue
		}
		counts := succeeded(one, said) && one.HandedOffTo == "" && len(writers) > 0 && slices.Equal(one.Unlike, writers) && !wrote[provider(one)]
		found, count = append(found, judgment{one, asked, said.Answer, said.Reason}), append(count, counts)
	}
	return found, count, err
}

// unjudged says why no model's yes lands a change, or nothing if one does. It has to be the
// only judgment of this patch, so that nobody asks until one says yes, and given for what
// the standards want and the reviewers found, as both are looked up now.
func (p Publisher) unjudged(ctx context.Context, t *work.Task, made commit, needs []string, in *changev1.LandChangeRequest) (string, error) {
	found, count, err := p.judgments(ctx, t, in.GetPatch())
	first, second, lookErr := p.opinions(ctx, t, made, in)
	if err := errors.Join(err, lookErr); err != nil {
		return "", err
	}
	if len(found) != 1 || !count[0] {
		return "no single judgment of this patch by a model of another provider than its writer's is recorded", nil
	}
	one, now := found[0], &changev1.JudgeChangeRequest{Patch: in.GetPatch(), Reasons: needs, Findings: slices.Concat(first.findings, second.findings)}
	if !proto.Equal(one.asked, now) {
		return "the model that judged it was told something else than what holds now", nil
	}
	if one.answer != changev1.Judgment_ANSWER_YES {
		return fmt.Sprintf("a model says %s to it, in task %s", inWords(one.answer), one.task.Id), nil
	}
	return "", nil
}

// judged tells a reader what a model that wrote none of the change says about landing it.
func (p Publisher) judged(ctx context.Context, t *work.Task, made commit, in *changev1.OpenChangeRequest) (string, error) {
	if in.Judgment == "" {
		return "", nil
	}
	found, count, err := p.judgments(ctx, t, in.Patch)
	i := slices.IndexFunc(found, func(one judgment) bool { return one.task.Id == in.Judgment })
	if err != nil || i < 0 || !count[i] {
		return "", err
	}
	standards, _, _, err := p.standards(ctx, made, in.Patch)
	means := "This is an opinion on trial. Nothing lands by it."
	if judgeable(standards, made) {
		means = "Only a yes lets it land, and only if nothing else is in the way."
	}
	one := found[i]
	return fmt.Sprintf("\n## May it land?\n\n%s, in task %s, says **%s**: %s\n\n%s\n",
		Public(provider(one.task)), Public(one.task.Id), inWords(one.answer), Public(strings.Join(strings.Fields(one.reason), " ")), means), err
}

func inWords(answer changev1.Judgment_Answer) string {
	return strings.ToLower(strings.TrimPrefix(answer.String(), "ANSWER_"))
}
