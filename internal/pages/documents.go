package pages

// What a page says from a project document is read from the project documents
// as Knowledge holds them, and only from an edition that was checked against
// main.

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/project"
)

const (
	// documentWait is how long reading a document may hold up the rest of a page.
	documentWait = 2 * time.Second
	// documentBytes is the longest document that is shown.
	documentBytes = 256 << 10
)

// projectDocument is one document as one version of the project documents holds it.
type projectDocument struct {
	// Problem says why there is no text.
	Problem string
	// Text has lines that end with a line feed alone.
	Text     string
	Version  int32
	Revision string
	// RecordedAt is when what main said was recorded.
	RecordedAt *timestamppb.Timestamp
}

// documentCache keeps each document as it was read from the latest version that
// was checked against its source. A version never changes, so a page that asks
// again and again does not fetch it again.
type documentCache struct {
	mu   sync.Mutex
	last map[string]projectDocument
}

// document reads a project document. A failure is something to say on the page,
// and never keeps the rest of the page from being shown.
func (p pages) document(ctx context.Context, path string) projectDocument {
	return p.documentsOf(ctx, path)[0]
}

// documentsOf reads project documents from one version, which holds them all,
// so that what is read of one fits what is read of another. It returns one for
// each path, in their order.
func (p pages) documentsOf(ctx context.Context, paths ...string) []projectDocument {
	none := func(problem string) []projectDocument {
		return slices.Repeat([]projectDocument{{Problem: problem}}, len(paths))
	}
	if authority.Reader(ctx) { // Also what is kept from an earlier reading is not for them.
		return none("Only who may act here sees what the project documents say.")
	}
	ctx, cancel := context.WithTimeout(ctx, documentWait)
	defer cancel()
	const unreadable = "Denden cannot read the project documents now."
	listed, err := p.Knowledge.ListItems(ctx, connect.NewRequest(&knowledgev1.ListItemsRequest{Prefix: project.Documents, Limit: 1}))
	if err != nil {
		return none(unreadable)
	}
	items := listed.Msg.Items
	if len(items) == 0 || items[0].GetRef().GetItem() != project.Documents {
		return none("The project documents have not been synced yet.")
	}
	version, revision := items[0].Ref.Version, items[0].GetSource().GetRevision()
	read := make([]projectDocument, len(paths))
	all := true
	p.documents.mu.Lock()
	for i, path := range paths {
		last, kept := p.documents.last[path]
		read[i] = last
		all = all && kept && last.Version == version && last.Revision == revision
	}
	p.documents.mu.Unlock()
	if all {
		return read
	}
	// The latest version may be an edit by hand, which is not what the document
	// says at its revision.
	checked, err := project.Reconciled(ctx, p.Tasks, revision, version)
	if err != nil {
		return none(unreadable)
	}
	if !checked {
		return none("Denden has no record that it checked the latest project documents against main, so nothing of them is shown.")
	}
	got, err := p.Knowledge.GetVersion(ctx, connect.NewRequest(&knowledgev1.GetVersionRequest{Item: project.Documents, Version: version}))
	if err != nil {
		return none(unreadable)
	}
	for i, path := range paths {
		read[i] = textIn(got.Msg.GetVersion(), path)
		read[i].Version, read[i].Revision, read[i].RecordedAt = version, revision, items[0].GetRecordedAt()
	}
	p.documents.mu.Lock()
	for i, path := range paths {
		p.documents.last[path] = read[i]
	}
	p.documents.mu.Unlock()
	return read
}

func textIn(version *knowledgev1.Version, path string) projectDocument {
	documents := &structpb.Struct{}
	if version.GetValue().UnmarshalTo(documents) != nil {
		return projectDocument{Problem: "The project documents are in a form that this program does not know."}
	}
	text := documents.Fields[path].GetStringValue()
	switch {
	case text == "":
		return projectDocument{Problem: "The project documents hold no " + path + "."}
	case len(text) > documentBytes:
		return projectDocument{Problem: path + " is too large to show here."}
	}
	return projectDocument{Text: strings.ReplaceAll(text, "\r\n", "\n")}
}
