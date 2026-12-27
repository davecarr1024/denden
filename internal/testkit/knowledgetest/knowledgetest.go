// Package knowledgetest writes and expects items in a few words, so that a
// test about knowledge states only what matters to it.
package knowledgetest

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
)

// Latest asks Expect for the latest version, as version 0 does in the API.
const Latest = 0

// Store is a knowledge service as one test uses it.
type Store struct {
	t      testing.TB
	client knowledgev1connect.KnowledgeServiceClient
}

// In returns the store that a client reaches.
func In(t testing.TB, client knowledgev1connect.KnowledgeServiceClient) Store {
	return Store{t: t, client: client}
}

// Text returns a value that holds only text. Its type is one that every denden
// server knows, including one in a container, which has no types for tests.
func Text(text string) *anypb.Any {
	// Encoding fails only for text that is not valid UTF-8.
	value, err := anypb.New(&knowledgev1.Source{Uri: text})
	if err != nil {
		panic(err)
	}
	return value
}

// Link returns a link to an item.
func Link(relation, item string) *knowledgev1.Link {
	return &knowledgev1.Link{Relation: relation, Item: item}
}

// Request returns a valid request to replace a version of an item with text.
func Request(item string, replaces int32, text string, links ...*knowledgev1.Link) *knowledgev1.PutVersionRequest {
	return &knowledgev1.PutVersionRequest{
		Item:     item,
		Replaces: replaces,
		Value:    Text(text),
		Source:   &knowledgev1.Source{Uri: "https://example.com/source", Revision: "abc123"},
		Links:    links,
	}
}

// Try sends a request and returns the answer. Unlike the other methods, it may
// be called from any goroutine.
func (s Store) Try(ctx context.Context, request *knowledgev1.PutVersionRequest) (*knowledgev1.Ref, error) {
	response, err := s.client.PutVersion(ctx, connect.NewRequest(request))
	if err != nil {
		return nil, err
	}
	return response.Msg.Ref, nil
}

// Put sends a request and expects it to add, or to have added, the version
// after the one it replaces.
func (s Store) Put(request *knowledgev1.PutVersionRequest) {
	s.t.Helper()
	ref, err := s.Try(s.t.Context(), request)
	if err != nil {
		s.t.Fatalf("put %s after version %d: %v", request.Item, request.Replaces, err)
	}
	if ref.GetItem() != request.Item || ref.GetVersion() != request.Replaces+1 {
		s.t.Fatalf("put %s after version %d returned the ref {%v}", request.Item, request.Replaces, ref)
	}
}

// Get returns one version of an item, or the latest.
func (s Store) Get(item string, version int32) *knowledgev1.Version {
	s.t.Helper()
	response, err := s.client.GetVersion(s.t.Context(), connect.NewRequest(&knowledgev1.GetVersionRequest{Item: item, Version: version}))
	if err != nil {
		s.t.Fatalf("get %s version %d: %v", item, version, err)
	}
	return response.Msg.Version
}

// Expect checks the text of one version of an item, or of the latest.
func (s Store) Expect(item string, version int32, want string) {
	s.t.Helper()
	got := s.Get(item, version)
	held := &knowledgev1.Source{}
	if err := got.GetValue().UnmarshalTo(held); err != nil {
		s.t.Fatalf("%s version %d does not hold text: %v", item, version, err)
	}
	if held.Uri != want {
		s.t.Errorf("%s version %d is %q, want %q", item, got.GetRef().GetVersion(), held.Uri, want)
	}
}

// ExpectVersions checks that an item has had exactly the versions 1 to newest,
// listed newest first.
func (s Store) ExpectVersions(item string, newest int) {
	s.t.Helper()
	response, err := s.client.ListVersions(s.t.Context(), connect.NewRequest(&knowledgev1.ListVersionsRequest{Item: item}))
	if err != nil {
		s.t.Fatalf("list versions of %s: %v", item, err)
	}
	if got := len(response.Msg.Versions); got != newest {
		s.t.Fatalf("%s has %d versions, want %d", item, got, newest)
	}
	for i, summary := range response.Msg.Versions {
		if got, want := summary.GetRef().GetVersion(), int32(newest-i); got != want || summary.GetRef().GetItem() != item {
			s.t.Errorf("entry %d in the history of %s is {%v}, want version %d", i, item, summary.Ref, want)
		}
	}
}
