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
	"github.com/davecarr1024/denden/internal/approval"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/work"
)

// judgment is what a model that wrote none of a change said about landing it.
type judgment struct {
	task *taskv1.Task
	said *changev1.Judgment
}

// judgment looks up what a model said about a patch in one work, or nothing if that does not
// count. It has to be the only one that was asked for, so that nobody asks until one says yes,
// and given in one attempt by another provider than wrote the patch. And it was told what the
// standards want and what the reviewers found, as both are now.
func (p Publisher) judgment(ctx context.Context, t *work.Task, patch *changev1.Patch, needs []approval.Need, first, second opinion) (*judgment, error) {
	tasks, err := p.tree(ctx, t)
	writers := writers(tasks, patch)
	wrote := map[string]bool{"": true} // Nobody known is nobody else.
	for _, one := range tasks {
		if slices.Contains(writers, one.Id) {
			wrote[provider(one)] = true
		}
	}
	now := &changev1.JudgeChangeRequest{Patch: patch, Reasons: beyond(needs, approval.Rule), Findings: slices.Concat(first.findings, second.findings)}
	var found *judgment
	asked := 0
	for _, one := range tasks {
		in, said := &changev1.JudgeChangeRequest{}, &changev1.Judgment{}
		if one.Contract != judge.JudgeChange.Name || one.CompleteInput.UnmarshalTo(in) != nil || !proto.Equal(in.Patch, patch) {
			continue
		}
		asked++
		// An earlier version was asked another question.
		if judge.JudgeChange.Takes(one.ContractVersion) && succeeded(one, said) && one.HandedOffTo == "" && proto.Equal(in, now) &&
			len(writers) > 0 && slices.Equal(one.Unlike, writers) && !wrote[provider(one)] {
			found = &judgment{one, said}
		}
	}
	if asked != 1 {
		return nil, err
	}
	return found, err
}

// unjudged says why no model's yes lands a change, or nothing if one does.
func (p Publisher) unjudged(ctx context.Context, t *work.Task, made commit, needs []approval.Need, in *changev1.LandChangeRequest) (string, error) {
	first, second, err := p.opinions(ctx, t, made, in)
	one, judgedErr := p.judgment(ctx, t, in.GetPatch(), needs, first, second)
	switch {
	case err != nil || judgedErr != nil:
		return "", errors.Join(err, judgedErr)
	case one == nil:
		return "no single judgment by a model of another provider than the writer's, which was told what holds now, is recorded", nil
	case one.said.Answer != changev1.Judgment_ANSWER_YES:
		return fmt.Sprintf("a model says %s to it, in task %s", inWords(one.said.Answer), one.task.Id), nil
	}
	return "", nil
}

// cleared says whose model cleared a change for landing, and why, or nothing if a rule could
// approve it or the model did not say yes, such as for a commit that a person landed.
func (p Publisher) cleared(ctx context.Context, t *work.Task, made commit, in *changev1.LandChangeRequest) (string, error) {
	standards, needs, _, err := p.standards(ctx, made, in.Patch)
	if err != nil || !judgeable(standards, needs) {
		return "", err
	}
	first, second, err := p.opinions(ctx, t, made, in)
	one, judgedErr := p.judgment(ctx, t, in.Patch, needs, first, second)
	if err := errors.Join(err, judgedErr); err != nil || one == nil || one.said.Answer != changev1.Judgment_ANSWER_YES {
		return "", err
	}
	return provider(one.task) + ": " + one.said.Reason, nil
}

// judged tells a reader what a model that wrote none of the change says about landing it, if
// that counts.
func (p Publisher) judged(ctx context.Context, t *work.Task, made commit, in *changev1.OpenChangeRequest, first, second opinion) (string, error) {
	if in.Judgment == "" {
		return "", nil
	}
	_, needs, _, err := p.standards(ctx, made, in.Patch)
	one, judgedErr := p.judgment(ctx, t, in.Patch, needs, first, second)
	if err := errors.Join(err, judgedErr); err != nil || one == nil || one.task.Id != in.Judgment {
		return "", err
	}
	return fmt.Sprintf("\n## May it land without the owner?\n\n%s, in task %s, says **%s**: %s\n\nIt is a yes only if the change loosens nothing, costs nothing and can be undone.\n",
		Public(provider(one.task)), Public(one.task.Id), inWords(one.said.Answer), Public(strings.Join(strings.Fields(one.said.Reason), " "))), nil
}

func inWords(answer changev1.Judgment_Answer) string {
	return strings.ToLower(strings.TrimPrefix(answer.String(), "ANSWER_"))
}
