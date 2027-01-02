package review

import (
	"testing"

	"google.golang.org/protobuf/proto"

	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	"github.com/davecarr1024/denden/internal/project"
)

// B is the last section of the changed design that is kept, and only because A links to it.
// Were it taken for altered, its link would be followed into the document that stays whole.
func TestTheListOfWhatWasLeftOutAltersNoSection(t *testing.T) {
	t.Parallel()
	b := section("b", "B", "See [more](developing.md#c).") + section("z", "Z", "Not.")
	design := section("a", "A", "Does [this](#b).") + b
	all := touching(design, "docs/design.md", "")
	all.Files[0].Text = section("a", "A", "Now does [this](#b).") + b
	developing := "`docs/design.md` is [here](design.md#a).\n\n" + section("c", "C", "Too far.")
	all.Rules = append(all.Rules, &reviewv1.File{Path: "docs/developing.md", Text: developing})
	kept := proto.CloneOf(all)

	keepShown(kept)

	if kept.Rules[0].Text == design || kept.Rules[1].Text != developing {
		t.Fatalf("kept = %v, want an excerpt of the design, and all of the other", kept.Rules)
	}
	if got, want := question(defects, kept, nil), question(defects, all, nil); got != want {
		t.Errorf("asks %q, want %q", got, want)
	}
}

func TestWhatIsKeptAsksWhatAllOfItAsked(t *testing.T) {
	t.Parallel()
	const linking = "`internal/a` does [this](developing.md#d).\n\n"
	other := section("d", "D", "Linked.") + section("e", "E", "Not.")
	for name, test := range map[string]struct {
		design string
		whole  bool
	}{
		"a section concerns it": {section("one", "One", linking) + section("two", "Two", "Not."), false},
		"nothing concerns it":   {section("two", "Two", "Not."), false},
		// Without its names, nobody would follow the link of what stands first.
		"only an unnamed part with a link": {linking + section("two", "Two", "Not."), true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			all := touching(test.design, "internal/a/a.go", "+x\n")
			all.Rules = append(all.Rules, &reviewv1.File{Path: "docs/developing.md", Text: other})
			all.Commits = []*reviewv1.Commit{{Id: "head", Message: "m", Patch: all.Difference}}
			kept := proto.CloneOf(all)

			keepShown(kept)

			if whole := kept.Rules[0].Text == test.design; whole != test.whole {
				t.Errorf("kept = %q, want all of it: %v", kept.Rules[0].Text, test.whole)
			}
			if kept.Rules[1].Text == other || kept.Commits[0].Patch == all.Difference {
				t.Errorf("kept what nobody is shown: %v", kept)
			}
			standIn := defects
			standIn.room = standInRoom
			for _, k := range []kind{defects, simplifications, opinion, standIn} {
				for _, rule := range []*reviewv1.ProjectInvariant{nil, project.Definition()} {
					if got, want := question(k, kept, rule), question(k, all, rule); got != want {
						t.Errorf("%s asks %q, want %q", k.source, got, want)
					}
				}
			}
		})
	}
}
