package knowledgetest_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"connectrpc.com/connect"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	"github.com/davecarr1024/denden/internal/testkit/knowledgetest"
)

// These tests check that a wrong answer fails the test that sees it. The tests
// of the knowledge service show that right answers pass.

// answers is a service that gives the same answers to every request.
type answers struct {
	knowledgev1connect.KnowledgeServiceClient
	ref     *knowledgev1.Ref
	version *knowledgev1.Version
	history []*knowledgev1.VersionSummary
	err     error
}

func (a answers) PutVersion(context.Context, *connect.Request[knowledgev1.PutVersionRequest]) (*connect.Response[knowledgev1.PutVersionResponse], error) {
	return connect.NewResponse(&knowledgev1.PutVersionResponse{Ref: a.ref}), a.err
}

func (a answers) GetVersion(context.Context, *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	return connect.NewResponse(&knowledgev1.GetVersionResponse{Version: a.version}), a.err
}

func (a answers) ListVersions(context.Context, *connect.Request[knowledgev1.ListVersionsRequest]) (*connect.Response[knowledgev1.ListVersionsResponse], error) {
	return connect.NewResponse(&knowledgev1.ListVersionsResponse{Versions: a.history}), a.err
}

func TestWrongAnswersFailTheTest(t *testing.T) {
	t.Parallel()
	put := func(s knowledgetest.Store) { s.Put(knowledgetest.Request("a", 1, "text")) }
	expect := func(s knowledgetest.Store) { s.Expect("a", knowledgetest.Latest, "text") }
	history := func(s knowledgetest.Store) { s.ExpectVersions("a", 1) }
	broken := answers{err: errors.New("broken service")}
	at := func(version int32) *knowledgev1.Ref { return &knowledgev1.Ref{Item: "a", Version: version} }

	for _, test := range []struct {
		name    string
		answers answers
		use     func(knowledgetest.Store)
		want    string
	}{
		{"put fails", broken, put, "broken service"},
		{"put returns another ref", answers{ref: at(3)}, put, "returned the ref"},
		{"get fails", broken, expect, "broken service"},
		{"other text", answers{version: &knowledgev1.Version{Ref: at(4), Value: knowledgetest.Text("other")}}, expect, `a version 4 is "other", want "text"`},
		{"no text", answers{version: &knowledgev1.Version{}}, expect, "does not hold text"},
		{"history fails", broken, history, "broken service"},
		{"history is short", answers{}, history, "has 0 versions, want 1"},
		{"history has another version", answers{history: []*knowledgev1.VersionSummary{{Ref: at(2)}}}, history, "want version 1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			failure := failureOf(t, func(t testing.TB) { test.use(knowledgetest.In(t, test.answers)) })
			if !strings.Contains(failure, test.want) {
				t.Errorf("failure %q does not mention %q", failure, test.want)
			}
		})
	}
}

func TestTextMustBeValid(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Error("text that cannot be encoded was accepted")
		}
	}()
	knowledgetest.Text("\xff")
}

// fakeTest stands in for a test, so that its failure can be inspected.
type fakeTest struct {
	testing.TB
	failure string
}

func (*fakeTest) Helper()                             {}
func (f *fakeTest) Errorf(format string, args ...any) { f.failure = fmt.Sprintf(format, args...) }
func (f *fakeTest) Fatalf(format string, args ...any) {
	f.Errorf(format, args...)
	runtime.Goexit()
}

// failureOf runs body as a test of its own and returns how it failed.
func failureOf(t *testing.T, body func(testing.TB)) string {
	t.Helper()
	fake := &fakeTest{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		body(fake)
	}()
	<-done
	return fake.failure
}
