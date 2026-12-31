//go:build integration

package propose_test

import (
	"errors"
	"strings"
	"testing"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	"github.com/davecarr1024/denden/internal/propose"
)

// roadmap is too long to be read whole, and three of its parts do not fit together.
var roadmap = "Before all.\n# Plan\nWhat it is for.\n## Bells\nThey ring.\n```sh\n# No heading\n```\n## Long\n" + strings.Repeat("long\n", 12000) +
	"## Longer\n" + strings.Repeat("longer\n", 9000) + "## Lamps\nThey shine.\n"

func TestADraftReadsOnlyTheChosenPartsOfALongDocument(t *testing.T) {
	t.Parallel()
	s := startOn(t, roadmap, writer{output: good, parts: `{"parts": [
		{"path": "docs/roadmap.md", "heading": "## Lamps"}, {"path": "docs/roadmap.md", "heading": "## Made up"}, {"path": "code.go", "heading": "## Bells"},
		{"path": "docs/roadmap.md", "heading": "## Long"}, {"path": "docs/roadmap.md", "heading": "## Long"},
		{"path": "docs/roadmap.md", "heading": "## Longer"}, {"path": "docs/roadmap.md", "heading": "## Bells"}]}`})
	h := submit(s, propose.Propose, &proposalv1.ProposeRequest{Repository: s.at(s.hub.Base), Wish: "ringing"})
	s.answer(&decisionv1.Response{Choice: "no"})
	if _, err := await(s, h); err != nil {
		t.Fatal(err)
	}
	if len(s.asked) != 2 {
		t.Fatalf("the model was asked %d times", len(s.asked))
	}
	choosing, drafting := <-s.asked, <-s.asked
	if !strings.Contains(choosing, "about this:\n\nringing") || !strings.HasSuffix(choosing, "The headings of docs/roadmap.md:\n\n# Plan (23 bytes)\n## Bells (43 bytes)\n## Long (60008 bytes)\n## Longer (63010 bytes)\n## Lamps (21 bytes)\n") {
		t.Errorf("chose from:\n%s", choosing)
	}
	want := "# File docs/roadmap.md\n\n## Bells\nThey ring.\n```sh\n# No heading\n```\n## Long\n" + strings.Repeat("long\n", 12000) +
		"## Lamps\nThey shine.\n\n[Left out: what stands before the first heading; Plan; Longer]\n"
	if !strings.Contains(drafting, want) {
		t.Errorf("drafted from:\n%.900s\n...\n%s", drafting, drafting[max(0, len(drafting)-600):])
	}
}

func TestADraftWaitsForWhatItReads(t *testing.T) {
	t.Parallel()
	s := startOn(t, roadmap, writer{output: good, err: errors.New("it is away")})
	if _, err := await(s, submit(s, propose.Propose, &proposalv1.ProposeRequest{Repository: s.at(s.hub.Base)})); err == nil || !strings.Contains(err.Error(), "it is away") {
		t.Errorf("got %v", err)
	}
}

func TestAChoiceOfOnlyMadeUpHeadingsFails(t *testing.T) {
	t.Parallel()
	s := startOn(t, roadmap, writer{output: good, parts: `{"parts": [{"path": "docs/roadmap.md", "heading": "## Made up"}]}`})
	if _, err := await(s, submit(s, propose.Propose, &proposalv1.ProposeRequest{Repository: s.at(s.hub.Base)})); err == nil || !strings.Contains(err.Error(), "no heading that is there") {
		t.Errorf("got %v", err)
	}
}

func TestOnlyPartsThatAreThereAreChosenAndOnlyLongDocumentsCut(t *testing.T) {
	t.Parallel()
	project := &proposalv1.Project{Files: []string{"a.md"}, Documents: []*proposalv1.Document{{Path: "long.md", Text: roadmap}, {Path: "a.md", Text: "# A\n"}}}
	for want, part := range map[string]*proposalv1.Part{
		"":                  {Path: "long.md", Heading: "## Bells"},
		`heading "# A"`:     {Path: "a.md", Heading: "# A"},
		`heading "## None"`: {Path: "long.md", Heading: "## None"},
		`heading ""`:        {Path: "long.md"},
	} {
		err := refusal(t, propose.ChooseParts, &proposalv1.ChoosePartsRequest{Project: project}, &proposalv1.Parts{Parts: []*proposalv1.Part{part}})
		if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
	long := func(text string) []*proposalv1.Document {
		return []*proposalv1.Document{{Path: "long.md", Text: text}, project.Documents[1]}
	}
	short := long("# Plan\nWhat it is for.\n## Lamps\nThey shine.\n\n[Left out: Bells]\n")
	for want, out := range map[string]*proposalv1.Project{
		"":                         {Files: project.Files, Documents: short},
		"keeps its repository":     {Documents: short},
		`"a.md" was not to be cut`: {Files: project.Files, Documents: []*proposalv1.Document{short[0], {Path: "a.md"}}},
		"is no part of":            {Files: project.Files, Documents: long("# Plan\nWhat it is not for.\n")},
		"have room":                {Files: project.Files, Documents: long(roadmap)},
	} {
		err := refusal(t, propose.CutProject, &proposalv1.CutProjectRequest{Project: project}, out)
		if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}
