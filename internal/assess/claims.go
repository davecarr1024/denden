package assess

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	// maxParts is how many parts of the design one review judges, those first that name
	// most of what changed. Each costs an answer.
	maxParts = 6
	// maxRelated is how many pieces a statement brings along.
	maxRelated = 4
)

// described are the documents that say what runs.
var described = []string{"docs/design.md", "docs/developing.md", "docs/hosting.md", "docs/knowledge-sync.md", "docs/watching.md"}

var (
	quoted = regexp.MustCompile("`([^`\n]+)`")
	name   = regexp.MustCompile(`[A-Za-z0-9_./-]{6,}`)
)

// names returns the names of code in a text: what stands in backticks and looks like a
// path, a setting, or a name in Go. Words such as `person` are in too many places.
func names(text string) []string {
	found := map[string]bool{}
	for _, span := range quoted.FindAllStringSubmatch(text, -1) {
		for _, n := range name.FindAllString(span[1], -1) {
			if strings.ContainsAny(n, "/_.") || strings.IndexFunc(n[1:], unicode.IsUpper) >= 0 {
				found[strings.Trim(n, "/.")] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(found))
}

// changed returns the lines of a difference that name a file or were added or removed.
func changed(difference string) string {
	var b strings.Builder
	for line := range strings.Lines(difference) {
		if strings.HasPrefix(line, "+") || strings.HasPrefix(line, "-") || strings.HasPrefix(line, "diff --git") {
			b.WriteString(line)
		}
	}
	return b.String()
}

// stated is a piece of an edition with its links.
type stated struct {
	ref   *knowledgev1.Ref
	piece *reviewv1.Piece
	links []*knowledgev1.Link
}

func (s shelf) selectClaims(ctx context.Context, _ *work.Task, in *reviewv1.SelectClaimsRequest) (work.Result[*reviewv1.StatedClaims], error) {
	none := work.Result[*reviewv1.StatedClaims]{}
	edition, err := s.edition(ctx, in.Outline)
	if err != nil {
		return none, err
	}
	out := &reviewv1.StatedClaims{}
	if in.Evidence.GetDifference() == "" {
		return work.Return(out)
	}
	at := map[string]stated{}
	for _, p := range edition {
		at[p.ref.Item] = p
	}
	always := project.Goals()
	for _, p := range edition {
		if project.IsInvariant(p.ref.Item) {
			always = append(always, p.ref.Item)
		}
	}
	if len(always) == len(project.Goals()) {
		return none, invalid("the edition has no invariants")
	}
	for _, item := range always {
		p, ok := at[item]
		if !ok {
			return none, invalid("the edition has no " + item)
		}
		out.Claims = append(out.Claims, claim(p, at))
	}
	parts := touched(edition, in.Evidence.Difference)
	for i, p := range parts {
		if i < maxParts {
			out.Claims = append(out.Claims, claim(p, at))
		} else {
			out.LeftOut = append(out.LeftOut, p.ref)
		}
	}
	return work.Return(out)
}

// touched returns the parts of the design that name something that changed, those first
// that name most of it.
func touched(edition []stated, difference string) []stated {
	lines, hits := changed(difference), map[string]int{}
	var parts []stated
	for _, p := range edition {
		if !slices.Contains(described, p.piece.Path) {
			continue
		}
		for _, n := range names(p.piece.Text) {
			if strings.Contains(lines, n) {
				hits[p.ref.Item]++
			}
		}
		if hits[p.ref.Item] > 0 {
			parts = append(parts, p)
		}
	}
	slices.SortStableFunc(parts, func(a, b stated) int { return cmp.Compare(hits[b.ref.Item], hits[a.ref.Item]) })
	return parts
}

// claim puts a statement together with what it refers to.
func claim(p stated, at map[string]stated) *reviewv1.StatedClaim {
	c := &reviewv1.StatedClaim{Ref: p.ref, Piece: p.piece}
	for _, l := range p.links {
		if other, ok := at[l.Item]; ok && l.Relation == project.RefersTo && len(c.Related) < maxRelated {
			c.Related = append(c.Related, other.piece)
		}
	}
	return c
}

// edition reads the pieces of an outline, at the versions that it names.
func (s shelf) edition(ctx context.Context, ref *knowledgev1.Ref) ([]stated, error) {
	if ref.GetItem() != project.Outline || ref.GetVersion() < 1 {
		return nil, invalid("a review needs a pinned outline")
	}
	outline := &reviewv1.Outline{}
	if _, err := s.unpack(ctx, ref, outline); err != nil {
		return nil, err
	}
	var all []stated
	for _, r := range outline.Pieces {
		p := stated{ref: r, piece: &reviewv1.Piece{}}
		v, err := s.unpack(ctx, r, p.piece)
		if err != nil {
			return nil, err
		}
		p.links = v.Links
		all = append(all, p)
	}
	return all, nil
}

func missing(ref *knowledgev1.Ref) error {
	return invalid(fmt.Sprintf("knowledge has no usable %s@%d", ref.GetItem(), ref.GetVersion()))
}
