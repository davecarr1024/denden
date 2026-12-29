package project

import (
	"slices"
	"strings"
	"testing"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
)

// pieceOf returns the text and links of one piece, written as lines.
func pieceOf(t *testing.T, all []piece, item string) (text string, links []string) {
	t.Helper()
	at := slices.IndexFunc(all, func(p piece) bool { return p.item == pieces+item })
	if at < 0 {
		t.Fatalf("no piece %s", item)
	}
	for _, l := range all[at].links {
		links = append(links, l.Relation+" "+strings.TrimPrefix(l.Item, pieces))
	}
	return all[at].value.Text, links
}

func TestADocumentBecomesLinkedPieces(t *testing.T) {
	t.Parallel()
	all := split(map[string]string{
		"AGENTS.md": "# Guide\n\nRead [the plan](docs/plan.md#next) first.\n\n" +
			"## Invariants\n\n- **One job.** A worker\n  does one thing.\n- **Layers.** Down only.\n\n## Checks\n\n- **Not a rule.** Text.\n",
		".denden/project.json": "{}",
		"docs/plan.md": "# Plan\n\n## Next\n\nSee [here](#next), [below](#next-1), [twice](#next-1), [rules](../AGENTS.md#invariants), " +
			"[gone](#nowhere), [web](https://example.com/docs/plan.md).\n\n```text\n## Not a heading\n```\n\n" +
			"### Deep, *odd* & `long`!\n\nDeep.\n\n## Next\n\nAgain.\n\n## 計画\n\nNo letters that a name can hold.\n\n# Another top\n\nEnd.\n",
	})
	var order []string
	for _, p := range all {
		order = append(order, strings.TrimPrefix(p.item, pieces))
	}
	want := []string{
		"denden/project.json", "agents.md", "agents.md/invariants", "agents.md/invariants/one-job", "agents.md/invariants/layers", "agents.md/checks",
		"docs/plan.md", "docs/plan.md/next", "docs/plan.md/deep-odd--long", "docs/plan.md/next-1", "docs/plan.md/section", "docs/plan.md/another-top",
	}
	if !slices.Equal(order, want) {
		t.Fatalf("pieces = %q", order)
	}
	for item, expect := range map[string]struct {
		text  string
		links []string
	}{
		"denden/project.json":          {"{}", nil},
		"agents.md":                    {"Read [the plan](docs/plan.md#next) first.", []string{"refers-to docs/plan.md/next"}},
		"agents.md/invariants":         {"", []string{"part-of agents.md"}},
		"agents.md/invariants/one-job": {"- **One job.** A worker\n  does one thing.", []string{"part-of agents.md/invariants"}},
		"agents.md/checks":             {"- **Not a rule.** Text.", []string{"part-of agents.md"}},
		"docs/plan.md/deep-odd--long":  {"Deep.", []string{"part-of docs/plan.md/next"}},
		"docs/plan.md/next-1":          {"Again.", []string{"part-of docs/plan.md"}},
	} {
		if text, links := pieceOf(t, all, item); text != expect.text || !slices.Equal(links, expect.links) {
			t.Errorf("%s = %q, %q", item, text, links)
		}
	}
	text, links := pieceOf(t, all, "docs/plan.md/next")
	if !strings.HasSuffix(text, "## Not a heading\n```") ||
		!slices.Equal(links, []string{"part-of docs/plan.md", "refers-to docs/plan.md/next-1", "refers-to agents.md/invariants"}) {
		t.Errorf("next = %q, %q", text, links)
	}
	if all[1].value.Title != "Guide" || all[0].value.Title != "project.json" {
		t.Errorf("titles = %q, %q", all[1].value.Title, all[0].value.Title)
	}
}

func TestALongTitleStillNamesAnItem(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("word ", 60)
	all := split(map[string]string{"docs/a.md": "## " + long + "a\n## " + long + "b\n"})
	if len(all) != 3 || len(all[2].item) > 200 || all[1].item == all[2].item {
		t.Errorf("pieces = %v", all)
	}
}

func TestLinksAreTheSameInAnyOrder(t *testing.T) {
	t.Parallel()
	a, b := &knowledgev1.Link{Relation: partOf, Item: "a"}, &knowledgev1.Link{Relation: RefersTo, Item: "b"}
	if !sameLinks([]*knowledgev1.Link{a, b}, []*knowledgev1.Link{b, a}) || sameLinks([]*knowledgev1.Link{a}, []*knowledgev1.Link{b}) {
		t.Error("links are compared by their order")
	}
}
