package project

import (
	"reflect"
	"strings"
	"testing"
)

func TestADocumentIsCutIntoItsSections(t *testing.T) {
	t.Parallel()
	const (
		before = "See [this](#one).\n\n"
		one    = "<a name=\"one\"></a>\n# One\n\n[two](other.md#two) [up](../AGENTS.md#checks) `[no](#code)`\n" +
			"[out](https://example.com/#x) [whole](other.md)\n" +
			"~~~\n```\n<a name=\"no\"></a>\n## No heading\n[no](#fenced)\n~~~\n" +
			"<a name=\"loose\"></a>\n<a name=\"lost\"></a>\n\n"
		two  = "## Two [three](#three) ##\n\nText\n"
		last = "<a name=\"three\"></a>\n### Three\n<a name=\"end\"></a>\n"
	)

	got := Pieces("docs/a.md", before+one+two+last)

	want := []Piece{
		{Text: before, Links: []Link{{"docs/a.md", "one"}}},
		{Name: "one", Heading: "One", Text: one, Links: []Link{{"docs/other.md", "two"}, {"AGENTS.md", "checks"}}},
		{Heading: "Two [three](#three)", Text: two, Links: []Link{{"docs/a.md", "three"}}},
		{Name: "three", Heading: "Three", Text: last},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("pieces = %#v, want %#v", got, want)
	}
}

func TestADocumentWithoutSectionsIsOnePiece(t *testing.T) {
	t.Parallel()
	for _, document := range []string{"Text\nand more", "```\n# No heading\n```\n"} {
		got := Pieces("a.md", document)
		if len(got) != 1 || got[0].Name != "" || got[0].Heading != "" || got[0].Text != document {
			t.Errorf("pieces of %q = %#v", document, got)
		}
	}
	if got := Pieces("a.md", ""); len(got) != 0 {
		t.Errorf("pieces of nothing = %#v", got)
	}
	var joined strings.Builder
	const document = "# A\r\n\r\n<a name=\"b\"></a>\r\n## B\r\n"
	for _, piece := range Pieces("a.md", document) {
		joined.WriteString(piece.Text)
	}
	if joined.String() != document {
		t.Errorf("joined = %q, want %q", joined.String(), document)
	}
}
