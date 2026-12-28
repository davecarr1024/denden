//go:build integration

package knowledge_test

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/knowledgetest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

const (
	limit  = 30 * time.Second
	latest = knowledgetest.Latest
)

var (
	request = knowledgetest.Request
	link    = knowledgetest.Link
)

// start returns the client of a server with an empty store of its own.
func start(t *testing.T) (knowledgetest.Store, knowledgev1connect.KnowledgeServiceClient) {
	t.Helper()
	client := servertest.Start(t, dbtest.URL(dbtest.New(t))).Knowledge
	return knowledgetest.In(t, client), client
}

func TestReplacingAnItemKeepsItsHistory(t *testing.T) {
	t.Parallel()
	store, _ := start(t)

	store.Put(request("status", 0, "planned"))
	store.Put(request("status", 1, "running"))
	store.Put(request("status", 2, "finished"))

	store.Expect("status", latest, "finished")
	store.Expect("status", 1, "planned")
	store.Expect("status", 2, "running")
	store.Expect("status", 3, "finished")
	store.ExpectVersions("status", 3)
}

func TestAVersionReturnsEverythingItWasGiven(t *testing.T) {
	t.Parallel()
	store, client := start(t)
	sent := request("repository/denden", 0, "text", link("about", "project/denden"), link("uses", "repository/loom"))
	store.Put(sent)

	got := store.Get("repository/denden", latest)

	if got.RecordedAt.AsTime().Unix() <= 0 {
		t.Errorf("recorded at %v, want the time it was stored", got.RecordedAt.AsTime())
	}
	want := &knowledgev1.Version{
		Ref:   &knowledgev1.Ref{Item: "repository/denden", Version: 1},
		Value: sent.Value, Source: sent.Source, Links: sent.Links, RecordedAt: got.RecordedAt,
	}
	if !proto.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}

	history, err := client.ListVersions(t.Context(), connect.NewRequest(&knowledgev1.ListVersionsRequest{Item: "repository/denden"}))
	if err != nil {
		t.Fatal(err)
	}
	summary := &knowledgev1.VersionSummary{
		Ref: want.Ref, Type: "denden.knowledge.v1.Source", Source: want.Source, RecordedAt: want.RecordedAt,
	}
	if len(history.Msg.Versions) != 1 || !proto.Equal(history.Msg.Versions[0], summary) {
		t.Errorf("history is %v, want only %v", history.Msg.Versions, summary)
	}
}

func TestTheLargestNamesAreStored(t *testing.T) {
	t.Parallel()
	store, _ := start(t)
	item, relation, target := randomText(200), randomText(200), randomText(200)

	store.Put(request(item, 0, "text", link(relation, target)))

	if got := store.Get(item, latest).Links; len(got) != 1 || !proto.Equal(got[0], link(relation, target)) {
		t.Errorf("links are %v, want the one that was stored", got)
	}
}

func TestWhatDoesNotExistIsNotFound(t *testing.T) {
	t.Parallel()
	store, client := start(t)
	store.Put(request("known", 0, "text"))

	for _, test := range []struct {
		name    string
		request *knowledgev1.GetVersionRequest
		want    string
	}{
		{"item", &knowledgev1.GetVersionRequest{Item: "missing"}, `no item named "missing"`},
		{"later version", &knowledgev1.GetVersionRequest{Item: "known", Version: 2}, `"known" has no version 2`},
		{"negative version", &knowledgev1.GetVersionRequest{Item: "known", Version: -1}, `"known" has no version -1`},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := client.GetVersion(t.Context(), connect.NewRequest(test.request))
			expectError(t, err, connect.CodeNotFound, test.want)
		})
	}
	_, err := client.ListVersions(t.Context(), connect.NewRequest(&knowledgev1.ListVersionsRequest{Item: "missing"}))
	expectError(t, err, connect.CodeNotFound, `no item named "missing"`)
}

func TestAWriterMustReplaceTheLatestVersion(t *testing.T) {
	t.Parallel()
	store, _ := start(t)
	store.Put(request("status", 0, "first"))
	store.Put(request("status", 1, "second"))

	for _, test := range []struct {
		name     string
		item     string
		replaces int32
	}{
		{"creates an item that exists", "status", 0},
		{"replaces an old version", "status", 1},
		{"replaces a version that does not exist yet", "status", 3},
		{"replaces an item that does not exist", "missing", 1},
		{"replaces the highest number", "status", math.MaxInt32},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := store.Try(t.Context(), request(test.item, test.replaces, "mine"))
			expectError(t, err, connect.CodeAborted, fmt.Sprintf("%s is not at version %d", test.item, test.replaces))
		})
	}
	store.ExpectVersions("status", 2)
	store.Expect("status", latest, "second")
}

func TestRepeatingARequestAddsNothing(t *testing.T) {
	t.Parallel()
	// Languages order these names differently than bytes do.
	names := []string{"a_b", "a-b", "a.b", "a/b", "ab", "a0"}
	var links, reversed []*knowledgev1.Link
	for _, name := range names {
		links = append(links, link("about", name), link("uses", name))
	}
	reversed = slices.Clone(links)
	slices.Reverse(reversed)

	store, _ := start(t)
	for _, test := range []struct {
		item          string // Also says what is repeated.
		first, repeat []*knowledgev1.Link
	}{
		{"no-links", nil, nil},
		{"the-same-links", links, links},
		{"links-in-another-order", links, reversed},
		{"links-now-twice", links, slices.Concat(links, reversed)},
		{"links-now-once", slices.Concat(links, reversed), links},
	} {
		store.Put(request(test.item, 0, "text", test.first...))
		store.Put(request(test.item, 0, "text", test.repeat...))
		store.ExpectVersions(test.item, 1)
	}
}

func TestARequestCanBeRepeatedAfterItsVersionWasReplaced(t *testing.T) {
	t.Parallel()
	store, _ := start(t)
	store.Put(request("status", 0, "first"))
	store.Put(request("status", 1, "second"))

	store.Put(request("status", 0, "first"))

	store.ExpectVersions("status", 2)
	store.Expect("status", latest, "second")
}

// A caller built from a newer API definition may send fields that this server
// does not know. Those outside the value are ignored.
func TestARequestFromANewerProgramCanBeRepeated(t *testing.T) {
	t.Parallel()
	store, _ := start(t)
	newer := request("status", 0, "text")
	newer.Source.ProtoReflect().SetUnknown(protowire.AppendVarint(protowire.AppendTag(nil, 99, protowire.VarintType), 1))

	store.Put(newer)
	store.Put(newer)

	store.ExpectVersions("status", 1)
}

func TestADifferentRequestIsNotARepeat(t *testing.T) {
	t.Parallel()
	store, _ := start(t)
	original := func() *knowledgev1.PutVersionRequest {
		return request("status", 0, "text", link("about", "a"), link("uses", "b"))
	}
	store.Put(original())
	sameBytes, err := anypb.New(&knowledgev1.Link{Relation: "text"})
	if err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name   string
		change func(*knowledgev1.PutVersionRequest)
	}{
		{"value", func(r *knowledgev1.PutVersionRequest) { r.Value = knowledgetest.Text("other") }},
		{"type with the same bytes", func(r *knowledgev1.PutVersionRequest) { r.Value = sameBytes }},
		{"source location", func(r *knowledgev1.PutVersionRequest) { r.Source.Uri = "https://example.com/other" }},
		{"source revision", func(r *knowledgev1.PutVersionRequest) { r.Source.Revision = "def456" }},
		{"no links", func(r *knowledgev1.PutVersionRequest) { r.Links = nil }},
		{"one link fewer", func(r *knowledgev1.PutVersionRequest) { r.Links = r.Links[:1] }},
		{"one link more", func(r *knowledgev1.PutVersionRequest) { r.Links = append(r.Links, link("about", "b")) }},
		{"link relation", func(r *knowledgev1.PutVersionRequest) { r.Links[0].Relation = "uses" }},
		{"link target", func(r *knowledgev1.PutVersionRequest) { r.Links[0].Item = "c" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			changed := original()
			test.change(changed)
			_, err := store.Try(t.Context(), changed)
			expectError(t, err, connect.CodeAborted, "status is not at version 0")
		})
	}
	store.Expect("status", latest, "text")
	store.ExpectVersions("status", 1)
}

func TestConcurrentWritersLoseNothing(t *testing.T) {
	t.Parallel()
	const writers, each = 12, 5
	store, client := start(t)

	// Each writer adds several versions. When another writer gets there first,
	// it reads the item again and retries, as a real caller would.
	write := func(text string) error {
		for {
			var newest int32
			read, err := client.GetVersion(t.Context(), connect.NewRequest(&knowledgev1.GetVersionRequest{Item: "log"}))
			switch {
			case err == nil:
				newest = read.Msg.Version.Ref.Version
			case connect.CodeOf(err) != connect.CodeNotFound:
				return err
			}
			ref, err := store.Try(t.Context(), request("log", newest, text))
			if err == nil && ref.Version != newest+1 {
				return fmt.Errorf("replacing version %d gave version %d", newest, ref.Version)
			}
			if connect.CodeOf(err) != connect.CodeAborted {
				return err
			}
		}
	}
	results := make(chan error, writers)
	var want []string
	for writer := range writers {
		texts := make([]string, each)
		for i := range texts {
			texts[i] = fmt.Sprintf("writer %d, entry %d", writer, i)
		}
		want = append(want, texts...)
		go func() {
			for _, text := range texts {
				if err := write(text); err != nil {
					results <- err
					return
				}
			}
			results <- nil
		}()
	}
	for range writers {
		if err := eventually.Receive(t, limit, "every writer to finish", results); err != nil {
			t.Fatalf("a writer failed: %v", err)
		}
	}

	store.ExpectVersions("log", writers*each)
	var got []string
	for version := range int32(writers * each) {
		held := &knowledgev1.Source{}
		if err := store.Get("log", version+1).Value.UnmarshalTo(held); err != nil {
			t.Fatal(err)
		}
		got = append(got, held.Uri)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("stored %q, want every entry once", got)
	}
}

func TestOneOfManyWritersWinsAVersion(t *testing.T) {
	t.Parallel()
	const writers = 20
	store, _ := start(t)
	type result struct {
		text string
		err  error
	}
	results := make(chan result, writers)
	begin := make(chan struct{})
	for writer := range writers {
		go func() {
			text := fmt.Sprintf("writer %d", writer)
			<-begin
			_, err := store.Try(t.Context(), request("status", 0, text))
			results <- result{text, err}
		}()
	}
	close(begin)

	var winners []string
	for range writers {
		r := eventually.Receive(t, limit, "every writer to finish", results)
		if r.err == nil {
			winners = append(winners, r.text)
		} else {
			expectError(t, r.err, connect.CodeAborted, "status is not at version 0")
		}
	}

	if len(winners) != 1 {
		t.Fatalf("winners are %q, want exactly one", winners)
	}
	store.Expect("status", latest, winners[0])
	store.ExpectVersions("status", 1)
}

func TestAWriterWaitsForAnUnfinishedRival(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	store := knowledgetest.In(t, servertest.Start(t, dbtest.URL(pool)).Knowledge)
	rival := dbtest.Begin(t, pool)
	_, err := rival.Exec(t.Context(), `
		INSERT INTO versions (item, version, type, value, source_uri, source_revision)
		VALUES ('status', 1, 'denden.knowledge.v1.Source', '', 'https://example.com/rival', '')`)
	if err != nil {
		t.Fatal(err)
	}

	result := make(chan error, 1)
	go func() {
		_, err := store.Try(t.Context(), request("status", 0, "mine"))
		result <- err
	}()
	dbtest.WaitUntilBlocked(t, pool)
	if err := rival.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}

	err = eventually.Receive(t, limit, "the writer to finish", result)
	expectError(t, err, connect.CodeAborted, "status is not at version 0")
	store.ExpectVersions("status", 1)
}

func TestListItemsFilters(t *testing.T) {
	t.Parallel()
	store, client := start(t)
	other, err := anypb.New(&knowledgev1.Ref{Item: "any"})
	if err != nil {
		t.Fatal(err)
	}
	// An older version matches filters that the latest one does not.
	old := request("repository/denden", 0, "old", link("about", "project/old"), link("copies", "project/loom"))
	old.Value = other
	store.Put(old)
	store.Put(request("repository/denden", 1, "new", link("about", "project/denden")))
	loom := request("repository/loom", 0, "", link("about", "project/loom"), link("uses", "project/denden"))
	loom.Value = other
	store.Put(loom)
	store.Put(request("project/denden", 0, "no links"))
	store.Put(request("repository-list", 0, "about both", link("about", "project/denden"), link("about", "project/loom")))

	const text, reference = "denden.knowledge.v1.Source", "denden.knowledge.v1.Ref"
	for _, test := range []struct {
		name   string
		filter *knowledgev1.ListItemsRequest
		want   string
	}{
		{"nothing", &knowledgev1.ListItemsRequest{}, "project/denden@1 repository-list@1 repository/denden@2 repository/loom@1"},
		{"empty link", &knowledgev1.ListItemsRequest{Link: link("", "")}, "project/denden@1 repository-list@1 repository/denden@2 repository/loom@1"},
		{"prefix", &knowledgev1.ListItemsRequest{Prefix: "repository/"}, "repository/denden@2 repository/loom@1"},
		{"prefix that ends inside a name", &knowledgev1.ListItemsRequest{Prefix: "repository/l"}, "repository/loom@1"},
		{"prefix with a wildcard", &knowledgev1.ListItemsRequest{Prefix: "repository_"}, ""},
		{"type", &knowledgev1.ListItemsRequest{Type: text}, "project/denden@1 repository-list@1 repository/denden@2"},
		{"type that an older version had", &knowledgev1.ListItemsRequest{Type: reference}, "repository/loom@1"},
		{"link", &knowledgev1.ListItemsRequest{Link: link("about", "project/denden")}, "repository-list@1 repository/denden@2"},
		{"link that an older version had", &knowledgev1.ListItemsRequest{Link: link("about", "project/old")}, ""},
		{"link target", &knowledgev1.ListItemsRequest{Link: link("", "project/denden")}, "repository-list@1 repository/denden@2 repository/loom@1"},
		{"link relation", &knowledgev1.ListItemsRequest{Link: link("uses", "")}, "repository/loom@1"},
		{"relation that an older version had", &knowledgev1.ListItemsRequest{Link: link("copies", "")}, ""},
		{"relation and target of different links", &knowledgev1.ListItemsRequest{Link: link("uses", "project/loom")}, ""},
		{"prefix and type", &knowledgev1.ListItemsRequest{Prefix: "repository", Type: text}, "repository-list@1 repository/denden@2"},
		{"prefix and link", &knowledgev1.ListItemsRequest{Prefix: "repository/", Link: link("about", "project/denden")}, "repository/denden@2"},
		{"type and link", &knowledgev1.ListItemsRequest{Type: reference, Link: link("", "project/denden")}, "repository/loom@1"},
		{
			"prefix, type, and link",
			&knowledgev1.ListItemsRequest{Prefix: "repository/", Type: text, Link: link("", "project/denden")},
			"repository/denden@2",
		},
		{"no match", &knowledgev1.ListItemsRequest{Prefix: "claim/"}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			expectItems(t, client, test.filter, test.want)
		})
	}
}

// expectItems checks the names and versions that a filter finds, in order.
func expectItems(t *testing.T, client knowledgev1connect.KnowledgeServiceClient, filter *knowledgev1.ListItemsRequest, want string) {
	t.Helper()
	response, err := client.ListItems(t.Context(), connect.NewRequest(filter))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, item := range response.Msg.Items {
		got = append(got, fmt.Sprintf("%s@%d", item.Ref.Item, item.Ref.Version))
	}
	if strings.Join(got, " ") != want {
		t.Errorf("found %q, want %q", got, want)
	}
}

func TestALimitKeepsTheFirstItemsAndCountsAll(t *testing.T) {
	t.Parallel()
	store, client := start(t)
	for _, item := range []string{"b", "c", "a"} {
		store.Put(request(item, 0, "text"))
	}
	expectItems(t, client, &knowledgev1.ListItemsRequest{Limit: 2}, "a@1 b@1")
	response, err := client.ListItems(t.Context(), connect.NewRequest(&knowledgev1.ListItemsRequest{Limit: 2}))
	if err != nil || response.Msg.Total != 3 || response.Msg.ReadAt.AsTime().Before(store.Get("a", latest).RecordedAt.AsTime()) {
		t.Errorf("listed {%v}, %v; want a total of 3, read after they were recorded", response, err)
	}
}

func TestItemsAreListedInByteOrder(t *testing.T) {
	t.Parallel()
	store, client := start(t)
	for _, name := range []string{"ab", "a_b", "a/b", "a0", "a.b", "a-b"} {
		store.Put(request(name, 0, "text"))
	}
	expectItems(t, client, &knowledgev1.ListItemsRequest{}, "a-b@1 a.b@1 a/b@1 a0@1 a_b@1 ab@1")
}

func TestALinkMayNameAnItemThatDoesNotExistYet(t *testing.T) {
	t.Parallel()
	store, client := start(t)

	store.Put(request("claim", 0, "it will exist", link("about", "future")))

	expectItems(t, client, &knowledgev1.ListItemsRequest{Link: link("about", "future")}, "claim@1")
	_, err := client.GetVersion(t.Context(), connect.NewRequest(&knowledgev1.GetVersionRequest{Item: "future"}))
	expectError(t, err, connect.CodeNotFound, `no item named "future"`)
}

func TestAFailureWhileComparingARepeatHidesItsCause(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	server := servertest.Start(t, dbtest.URL(pool))
	store := knowledgetest.In(t, server.Knowledge)
	store.Put(request("status", 0, "text"))
	// Adding a version does not name this column, but reading one does.
	if _, err := pool.Exec(t.Context(), "ALTER TABLE versions RENAME COLUMN recorded_at TO renamed"); err != nil {
		t.Fatal(err)
	}

	_, err := store.Try(t.Context(), request("status", 0, "text"))

	expectHiddenFailure(t, server, "compare versions", err, "recorded_at")
}
