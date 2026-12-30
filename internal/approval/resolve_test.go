package approval_test

import (
	"encoding/base64"
	"fmt"
	"reflect"
	"testing"

	"github.com/davecarr1024/denden/internal/approval"
	"github.com/davecarr1024/denden/internal/testkit/passkeytest"
)

func TestTheRulesSayWhatOneChangeNeeds(t *testing.T) {
	t.Parallel()
	owner := fmt.Sprintf(`"owner": {"origin": %q, "keys": [%q], "files": ["docs/decisions.md"]}, `, passkeytest.Origin, base64.StdEncoding.EncodeToString(passkeytest.New(t).Public()))
	const policies = `"approval": [
		{"effect": "small", "step": "rule", "files": ["docs/", "web/"], "reviews": {"judgments": 1, "providers": 1}},
		{"effect": "seen", "step": "rule", "files": ["web/", "app/"], "reviews": {"judgments": 2, "providers": 1}},
		{"effect": "plain", "step": "rule", "files": ["app/main"]},
		{"effect": "large", "step": "model", "files": ["docs/all"], "reviews": {"judgments": 1, "providers": 1}}]}`
	const rules = `{"landing": {"by": "denden"}, ` + policies
	lost := approval.Need{Step: approval.Model, Why: "it deletes a file", Source: approval.Floor}
	all := approval.Reviews{Judgments: 2, Providers: 2}
	for name, test := range map[string]struct {
		text     string
		missing  bool
		change   approval.Change
		needs    []approval.Need
		reviews  approval.Reviews
		problems []string
	}{
		"one review will do":         {text: rules, change: approval.Change{Files: []string{"docs/a"}}, needs: []approval.Need{{approval.Rule, "docs/a: ", approval.File}}, reviews: approval.Reviews{Judgments: 1, Providers: 1}},
		"the strictest policy holds": {text: rules, change: approval.Change{Files: []string{"docs/a", "web/a"}}, needs: []approval.Need{{approval.Rule, "docs/a: ", approval.File}, {approval.Rule, "web/a: ", approval.File}}, reviews: approval.Reviews{Judgments: 2, Providers: 1}},
		"a policy that says nothing": {text: rules, change: approval.Change{Files: []string{"app/main"}}, needs: []approval.Need{{approval.Rule, "app/main: ", approval.File}}, reviews: all},
		"no file":                    {text: rules, reviews: all},
		// Fewer reviews are only for what a rule may approve.
		"a higher step":       {text: rules, change: approval.Change{Files: []string{"docs/all"}}, needs: []approval.Need{{approval.Model, "docs/all: large", approval.File}}, reviews: all},
		"something it does":   {text: rules, change: approval.Change{Files: []string{"docs/a"}, Found: []approval.Need{lost}}, needs: []approval.Need{lost, {approval.Rule, "docs/a: ", approval.File}}, reviews: all},
		"what the owner may":  {text: `{` + owner + rules[1:], change: approval.Change{Files: []string{"docs/decisions.md"}}, needs: []approval.Need{{approval.Owner, "docs/decisions.md: it holds what the owner has decided", approval.Floor}}, reviews: all},
		"more than the owner": {text: `{` + owner + rules[1:], change: approval.Change{Files: []string{"docs/decisions.md", "docs/a"}}, needs: []approval.Need{{approval.Owner, "docs/decisions.md: it holds what the owner has decided", approval.Floor}, {approval.Rule, "docs/a: ", approval.File}}, reviews: all, problems: []string{"unauthorized: no signed yes may cover docs/a"}},
		"no rules":            {missing: true, change: approval.Change{Files: []string{"docs/a"}, Found: []approval.Need{lost}}, needs: []approval.Need{lost}, reviews: all, problems: []string{"unauthorized: the project has no .denden/project.json"}},
		"broken rules":        {text: `{}`, change: approval.Change{Files: []string{"docs/a"}}, reviews: all, problems: []string{"invalid: .denden/project.json is not a valid setting"}},
		"two problems": {
			text:     `{"landing": {"by": "person"}, "approval": [{"effect": "odd", "step": "rule", "files": ["other"], "reviews": {"judgments": 1, "providers": 2}}, {"effect": "small", "step": "rule", "files": ["docs/"]}]}`,
			change:   approval.Change{Files: []string{"docs/a"}},
			needs:    []approval.Need{{approval.Rule, "docs/a: ", approval.File}},
			reviews:  all,
			problems: []string{"unauthorized: the project has a person land every change", `contradictory: the policy "odd" wants 2 providers for 1 review`},
		},
	} {
		got := approval.Resolve(test.text, !test.missing, test.change)
		var problems []string
		for _, problem := range got.Problems {
			problems = append(problems, problem.String())
		}
		if !reflect.DeepEqual(got.Needs, test.needs) || got.Reviews != test.reviews || !reflect.DeepEqual(problems, test.problems) {
			t.Errorf("%s: needs %v, reviews %v, problems %q", name, got.Needs, got.Reviews, problems)
		}
	}
}
