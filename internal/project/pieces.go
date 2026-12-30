package project

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	pieces = prefix + "pieces/"
	// Outline is the item that names the pieces of the latest edition.
	Outline = prefix + "outline"
	// Review is the item that says which commits the last review of the project covered,
	// and what it found.
	Review = prefix + "review"
	// ruleSection is the section whose rules are pieces of their own, so that each can
	// be checked, and its check reused, apart from the others.
	ruleSection = pieces + "agents.md/invariants"
	// partOf relates a piece to the one above it.
	partOf = "part-of"
	// RefersTo relates a piece to those that its text links to.
	RefersTo = "refers-to"
	// maxAnchor keeps the names of items short enough to store.
	maxAnchor = 80
)

// RecordPieces breaks one recorded edition of the documents into its parts.
var RecordPieces = contract.Must[*reviewv1.RecordPiecesRequest, *reviewv1.Outline]("denden.review.v1.ProjectService.RecordPieces")

// piece is a part of an edition: the item that holds it, and what is recorded there.
type piece struct {
	item  string
	value *reviewv1.Piece
	links []*knowledgev1.Link
}

// Goals returns the pieces that say what the project is for.
func Goals() []string {
	return []string{itemOf("docs/roadmap.md", "the-goal"), itemOf("docs/philosophy.md", "what-i-do-not-want-denden-to-become")}
}

// IsInvariant reports whether an item is the piece of an invariant.
func IsInvariant(item string) bool { return strings.HasPrefix(item, ruleSection+"/") }

// AssessmentOf names the item that holds the judgments about a piece.
func AssessmentOf(item string) (string, bool) {
	about, ok := strings.CutPrefix(item, pieces)
	return prefix + "assessments/" + about, ok && about != ""
}

var (
	heading = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*$`)
	fence   = regexp.MustCompile("^ {0,3}(```|~~~)")
	rule    = regexp.MustCompile(`^- \*\*(.+?)\.?\*\*`)
	inline  = regexp.MustCompile(`\]\(([^()\s]+)\)`)
	unnamed = regexp.MustCompile(`[^a-z0-9._-]+`)
)

// split breaks documents into pieces, in the order of the paths and then of the text.
func split(documents map[string]string) []piece {
	var all []piece
	for _, name := range slices.Sorted(maps.Keys(documents)) {
		all = append(all, splitDocument(name, documents[name])...)
	}
	known := map[string]bool{}
	for _, p := range all {
		known[p.item] = true
	}
	for i := range all {
		all[i].refer(known)
	}
	return all
}

// itemOf names the piece of a document, or of a section of it.
func itemOf(name, anchor string) string {
	item := pieces + strings.TrimPrefix(strings.ToLower(name), ".")
	if anchor != "" {
		item += "/" + anchor
	}
	return item
}

func splitDocument(name, text string) []piece {
	root := itemOf(name, "")
	all := []piece{{item: root, value: &reviewv1.Piece{Path: name, Title: path.Base(name)}}}
	if !strings.HasSuffix(name, ".md") {
		all[0].value.Text = text
		return all
	}
	// above[n] is the item of the open section at level n.
	above := [7]string{1: root}
	used := map[string]bool{}
	fenced, titled, section := false, false, root
	open := func(anchor, title, parent string) {
		all = append(all, piece{
			item:  itemOf(name, anchor),
			value: &reviewv1.Piece{Path: name, Title: title},
			links: []*knowledgev1.Link{{Relation: partOf, Item: parent}},
		})
	}
	for line := range strings.Lines(text) {
		bare := strings.TrimRight(line, "\r\n")
		if fence.MatchString(bare) {
			fenced = !fenced
		}
		if found := heading.FindStringSubmatch(bare); found != nil && !fenced {
			level, title := len(found[1]), found[2]
			if level == 1 && !titled {
				all[0].value.Title, titled = title, true
				continue
			}
			parent := root
			for _, item := range above[:level] {
				if item != "" {
					parent = item
				}
			}
			open(anchorOf(title, used), title, parent)
			section = all[len(all)-1].item
			above[level] = section
			clear(above[level+1:])
			continue
		}
		if found := rule.FindStringSubmatch(bare); found != nil && !fenced && section == ruleSection {
			open("invariants/"+anchorOf(found[1], used), found[1], section)
		}
		last := all[len(all)-1].value
		last.Text += line
	}
	for _, p := range all {
		p.value.Text = strings.TrimSpace(p.value.Text)
	}
	return all
}

// anchorOf names a section as GitHub does in a link, so that links between documents
// can be followed.
func anchorOf(title string, used map[string]bool) string {
	anchor := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '-', r == '_':
			return unicode.ToLower(r)
		case r == ' ':
			return '-'
		}
		return -1
	}, title)
	anchor = strings.TrimLeft(unnamed.ReplaceAllString(anchor, ""), "._-")
	if anchor == "" {
		anchor = "section"
	}
	anchor = anchor[:min(len(anchor), maxAnchor)]
	free := anchor
	for n := 1; used[free]; n++ {
		free = anchor + "-" + strconv.Itoa(n)
	}
	used[free] = true
	return free
}

// refer links a piece to those that its text links to, if they are in the edition.
func (p *piece) refer(known map[string]bool) {
	for _, found := range inline.FindAllStringSubmatch(p.value.Text, -1) {
		target, anchor, _ := strings.Cut(found[1], "#")
		if strings.Contains(target, ":") {
			continue
		}
		if target == "" {
			target = p.value.Path
		} else {
			target = path.Join(path.Dir(p.value.Path), target)
		}
		item := itemOf(target, anchor)
		if !known[item] || item == p.item {
			continue
		}
		link := &knowledgev1.Link{Relation: RefersTo, Item: item}
		if !slices.ContainsFunc(p.links, func(l *knowledgev1.Link) bool { return proto.Equal(l, link) }) {
			p.links = append(p.links, link)
		}
	}
}

// pieceRecorder writes the pieces of an edition. It reads nothing but Knowledge.
type pieceRecorder struct {
	items knowledgev1connect.KnowledgeServiceClient
	log   *slog.Logger
}

// Recorder is offered only by Denden's publisher.
func PieceRecorder(items knowledgev1connect.KnowledgeServiceClient, log *slog.Logger) work.Implementation {
	return work.Implement(RecordPieces, "sections", "v1", pieceRecorder{items, log}.perform)
}

func (r pieceRecorder) perform(ctx context.Context, _ *work.Task, in *reviewv1.RecordPiecesRequest) (work.Result[*reviewv1.Outline], error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	made, err := r.record(ctx, in.GetDocuments())
	switch {
	case errors.Is(err, errConflict), errors.Is(err, errStale):
		return work.Result[*reviewv1.Outline]{}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_PERMITTED, Explanation: err.Error()}
	case err != nil:
		return work.Result[*reviewv1.Outline]{}, err
	}
	return work.Return(made)
}

// record writes each piece that differs from its latest version, and last the outline.
// An attempt that starts over finds what the one before it wrote, and goes on.
func (r pieceRecorder) record(ctx context.Context, edition *knowledgev1.Ref) (*reviewv1.Outline, error) {
	if edition.GetItem() != documents || edition.GetVersion() < 1 {
		return nil, errConflict
	}
	source, err := latest(ctx, r.items, documents, edition.Version)
	if err != nil {
		return nil, err
	}
	texts := &structpb.Struct{}
	if source == nil || source.GetSource().GetUri() != origin || source.GetValue().UnmarshalTo(texts) != nil {
		return nil, errConflict
	}
	before, err := latest(ctx, r.items, Outline, 0)
	if err != nil {
		return nil, err
	}
	last := &reviewv1.Outline{}
	if before != nil && (before.GetSource().GetUri() != origin || before.GetValue().UnmarshalTo(last) != nil) {
		return nil, errConflict
	}
	switch {
	case proto.Equal(last.Documents, edition):
		return last, nil
	case last.GetDocuments().GetVersion() > edition.Version:
		return nil, errStale
	}
	files := map[string]string{}
	for name, text := range texts.Fields {
		files[name] = text.GetStringValue()
	}
	made := &reviewv1.Outline{Documents: edition}
	for _, p := range split(files) {
		ref, err := r.keep(ctx, p.item, p.value, p.links, source.Source)
		if err != nil {
			return nil, err
		}
		made.Pieces = append(made.Pieces, ref)
	}
	if _, err := r.keep(ctx, Outline, made, nil, source.Source); err != nil {
		return nil, err
	}
	r.log.InfoContext(ctx, "project pieces recorded", "documents", edition.Version, "pieces", len(made.Pieces))
	return made, nil
}

// keep returns the version of an item that says this, and adds one if the latest says
// something else. What came from elsewhere than main is somebody's own edit, and stays.
func (r pieceRecorder) keep(ctx context.Context, item string, value proto.Message, links []*knowledgev1.Link, source *knowledgev1.Source) (*knowledgev1.Ref, error) {
	stored := &anypb.Any{}
	if err := anypb.MarshalFrom(stored, value, proto.MarshalOptions{Deterministic: true}); err != nil {
		return nil, err
	}
	now, err := latest(ctx, r.items, item, 0)
	if err != nil {
		return nil, err
	}
	if now != nil && now.GetSource().GetUri() != origin {
		return nil, errConflict
	}
	if now != nil && proto.Equal(now.Value, stored) && sameLinks(now.Links, links) {
		return now.Ref, nil
	}
	request := &knowledgev1.PutVersionRequest{Item: item, Replaces: now.GetRef().GetVersion(), Value: stored, Source: source, Links: links}
	if err := put(ctx, r.items, request); err != nil {
		return nil, err
	}
	return &knowledgev1.Ref{Item: item, Version: request.Replaces + 1}, nil
}

// sameLinks compares links without their order, which carries no meaning.
func sameLinks(a, b []*knowledgev1.Link) bool {
	names := func(links []*knowledgev1.Link) []string {
		var all []string
		for _, l := range links {
			all = append(all, l.Relation+" "+l.Item)
		}
		slices.Sort(all)
		return all
	}
	return slices.Equal(names(a), names(b))
}

// latest returns a version of an item, the latest for 0, or nil if there is none.
func latest(ctx context.Context, items knowledgev1connect.KnowledgeServiceClient, item string, version int32) (*knowledgev1.Version, error) {
	got, err := items.GetVersion(ctx, connect.NewRequest(&knowledgev1.GetVersionRequest{Item: item, Version: version}))
	switch {
	case connect.CodeOf(err) == connect.CodeNotFound:
		return nil, nil
	case err != nil:
		return nil, errUnavailable
	}
	return got.Msg.Version, nil
}
