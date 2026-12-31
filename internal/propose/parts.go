package propose

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	// maxWhole is the most bytes of a document that is always read whole.
	maxWhole = 16 << 10
	// maxChosen is the most bytes of the chosen parts of all longer ones together. With
	// it, a draft reads about half of what its price allows, however the documents grow.
	maxChosen = 100 << 10
)

// section is a part of a document. The text before the first heading has none.
type section struct{ heading, text string }

var heading = regexp.MustCompile(`^#{1,6} \S`)

// sections cuts a document at its headings. Joined again, they are the document.
func sections(document string) []section {
	all := []section{{}}
	// The last section goes from start to at.
	start, at, fenced := 0, 0, false
	for line := range strings.Lines(document) {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
		}
		if !fenced && heading.MatchString(line) {
			all = append(all, section{heading: strings.TrimSpace(line)})
			start = at
		}
		at += len(line)
		all[len(all)-1].text = document[start:at]
	}
	return all
}

// long returns the documents of a project of which only parts are read.
func long(p *proposalv1.Project) []*proposalv1.Document {
	return slices.DeleteFunc(slices.Clone(p.GetDocuments()), func(d *proposalv1.Document) bool { return len(d.Text) <= maxWhole })
}

// there checks that the chosen parts are there.
func there(in *proposalv1.ChoosePartsRequest, out *proposalv1.Parts) error {
	known := places(in.Project)
	for _, part := range out.Parts {
		if !known[place{part.Path, part.Heading}] {
			return fmt.Errorf("no long document %q has the heading %q", part.Path, part.Heading)
		}
	}
	return nil
}

// place says where a part stands.
type place struct{ path, heading string }

// places returns all parts of the long documents that have a heading.
func places(p *proposalv1.Project) map[place]bool {
	known := map[place]bool{}
	for _, d := range long(p) {
		for _, s := range sections(d.Text) {
			if s.heading != "" {
				known[place{d.Path, s.heading}] = true
			}
		}
	}
	return known
}

// leftOut begins the line that names what a cut document leaves out.
const leftOut = "\n[Left out: "

// fits checks that a cut project is still the same one, and that its long documents hold
// nothing but parts of the originals, in their order and with room for all.
func fits(in *proposalv1.CutProjectRequest, out *proposalv1.Project) error {
	if !proto.Equal(in.Project.GetRepository(), out.Repository) || !slices.Equal(in.Project.GetFiles(), out.Files) || len(in.Project.GetDocuments()) != len(out.Documents) {
		return errors.New("a cut project keeps its repository, files and documents")
	}
	size := 0
	for i, d := range in.Project.GetDocuments() {
		cut := out.Documents[i]
		if cut.Path != d.Path || len(d.Text) <= maxWhole && cut.Text != d.Text {
			return fmt.Errorf("%q was not to be cut", d.Path)
		}
		if len(d.Text) <= maxWhole {
			continue
		}
		rest := cut.Text
		if at := strings.LastIndex(rest, leftOut); at >= 0 && rest != d.Text {
			rest = rest[:at]
		}
		size += len(rest)
		for _, s := range sections(d.Text) {
			rest = strings.TrimPrefix(rest, s.text)
		}
		if rest != "" {
			return fmt.Errorf("%q holds what is no part of the original", d.Path)
		}
	}
	if size > maxChosen {
		return fmt.Errorf("the parts have %d bytes, and only %d have room", size, maxChosen)
	}
	return nil
}

type partsAnswer struct {
	Parts []struct {
		Path    string `json:"path"`
		Heading string `json:"heading"`
	} `json:"parts"`
}

const partsSchema = `{
  "type": "object",
  "properties": {
    "parts": {
      "type": "array",
      "items": {
        "type": "object",
        "properties": {"path": {"type": "string"}, "heading": {"type": "string"}},
        "required": ["path", "heading"],
        "additionalProperties": false
      }
    }
  },
  "required": ["parts"],
  "additionalProperties": false
}`

var partsInstructions = fmt.Sprintf(`Somebody will propose a new feature for the project below to its owner, or answer what the
owner said. Choose what they need to read of its long documents, of which you see only the
headings, each with the size of what stands under it up to the next heading.

They need to know what is built already and how, what is planned or decided about it, and
the rules that hold for it. If the owner asked for nothing, they need what is planned, what is
missing, and what the project is for.

- parts: the path of the document, and the whole line of the heading with its #, copied
  exactly and without the size. The most needed comes first. What stands under a smaller
  heading is a part of its own.
- About %d bytes have room together. What comes after that is left out. Choose less if less
  will do.
`, maxChosen)

// ChooseBy registers just the model's offer to choose what a draft reads.
func ChooseBy(m model.Model, plan string) work.Implementation {
	return work.Implement(ChooseParts, m.Name(), version, func(ctx context.Context, t *work.Task, in *proposalv1.ChoosePartsRequest) (work.Result[*proposalv1.Parts], error) {
		out := &proposalv1.Parts{}
		if len(long(in.Project)) == 0 {
			return work.Return(out)
		}
		a, err := model.Ask[partsAnswer](ctx, t, m, partsQuestion(in), partsSchema)
		if err != nil {
			return work.Result[*proposalv1.Parts]{}, err
		}
		known := places(in.Project)
		for _, chosen := range a.Parts {
			// A heading that it made up is no reason to go without the others.
			if part := (&proposalv1.Part{Path: chosen.Path, Heading: strings.TrimSpace(chosen.Heading)}); known[place{part.Path, part.Heading}] {
				out.Parts = append(out.Parts, part)
			}
		}
		if len(out.Parts) == 0 && len(a.Parts) > 0 {
			return work.Result[*proposalv1.Parts]{}, errors.New("the model named no heading that is there")
		}
		return work.Return(out)
	}).Costing(m.MaxMicrodollars()).OnQuota(plan).Registered()
}

func partsQuestion(in *proposalv1.ChoosePartsRequest) string {
	var b strings.Builder
	b.WriteString(partsInstructions + said(in.Wish, in.Earlier) + data)
	for _, d := range long(in.Project) {
		fmt.Fprintf(&b, "\nThe headings of %s:\n\n", d.Path)
		for _, s := range sections(d.Text) {
			if s.heading != "" {
				fmt.Fprintf(&b, "%s (%d bytes)\n", s.heading, len(s.text))
			}
		}
	}
	return b.String()
}

// cut keeps the chosen parts that have room, the most needed first, where they stand in
// their document.
func cut(_ context.Context, _ *work.Task, in *proposalv1.CutProjectRequest) (work.Result[*proposalv1.Project], error) {
	size, keep := map[place]int{}, map[place]bool{}
	for _, d := range long(in.Project) {
		for _, s := range sections(d.Text) {
			size[place{d.Path, s.heading}] += len(s.text)
		}
	}
	left := maxChosen
	for _, part := range in.Parts.GetParts() {
		p := place{part.Path, part.Heading}
		if !keep[p] && size[p] <= left {
			keep[p] = true
			left -= size[p]
		}
	}
	out := &proposalv1.Project{Repository: in.Project.GetRepository(), Files: in.Project.GetFiles()}
	for _, d := range in.Project.GetDocuments() {
		if len(d.Text) <= maxWhole {
			out.Documents = append(out.Documents, d)
			continue
		}
		var text strings.Builder
		var missing []string
		for _, s := range sections(d.Text) {
			switch {
			case keep[place{d.Path, s.heading}]:
				text.WriteString(s.text)
			case s.heading != "":
				missing = append(missing, strings.TrimLeft(s.heading, "# "))
			case s.text != "":
				missing = append(missing, "what stands before the first heading")
			}
		}
		if len(missing) > 0 {
			text.WriteString(leftOut + strings.Join(missing, "; ") + "]\n")
		}
		out.Documents = append(out.Documents, &proposalv1.Document{Path: d.Path, Text: text.String()})
	}
	return work.Return(out)
}
