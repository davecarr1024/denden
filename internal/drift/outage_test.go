//go:build integration

package drift_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/drift"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/work"
)

// unreachable is a knowledge store whose first reads fail, in turn because it
// cannot be reached and because it answers too late.
type unreachable struct {
	knowledgev1connect.KnowledgeServiceClient
	outages int32
	reads   atomic.Int32
}

func (u *unreachable) GetVersion(ctx context.Context, request *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	if n := u.reads.Add(1); n <= u.outages {
		code := connect.CodeUnavailable
		if n%2 == 0 {
			code = connect.CodeDeadlineExceeded
		}
		return nil, connect.NewError(code, errors.New("no answer"))
	}
	return u.KnowledgeServiceClient.GetVersion(ctx, request)
}

// losing is a knowledge store that stores the second item, but whose answer
// about it is lost.
type losing struct {
	knowledgev1connect.KnowledgeServiceClient
	puts atomic.Int32
}

func (l *losing) PutVersion(ctx context.Context, request *connect.Request[knowledgev1.PutVersionRequest]) (*connect.Response[knowledgev1.PutVersionResponse], error) {
	response, err := l.KnowledgeServiceClient.PutVersion(ctx, request)
	if l.puts.Add(1) == 2 && err == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("the answer was lost"))
	}
	return response, err
}

// hurried is a scheduler that cuts every postponement short, so that a test need
// not wait for it. It counts those that asked for half a minute for Knowledge.
type hurried struct {
	taskv1connect.TaskServiceClient
	waits atomic.Int32
}

func (h *hurried) Finish(ctx context.Context, request *connect.Request[taskv1.FinishRequest]) (*connect.Response[taskv1.FinishResponse], error) {
	if p := request.Msg.GetPostpone(); p != nil {
		if p.Delay.AsDuration() == 30*time.Second && strings.HasPrefix(p.WaitingFor, "Knowledge to answer") {
			h.waits.Add(1)
		}
		p.Delay = durationpb.New(time.Millisecond)
	}
	return h.TaskServiceClient.Finish(ctx, request)
}

// outlasting is a system whose worker sees the given knowledge store.
func outlasting(t *testing.T, knowledge func(knowledgev1connect.KnowledgeServiceClient) knowledgev1connect.KnowledgeServiceClient) (*system, *hurried) {
	t.Helper()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), map[string]string{config.HumanContracts: drift.Choose.Name, config.MonthlyBudget: "100"})
	tasks := &hurried{TaskServiceClient: server.Tasks}
	startWorker(t, server, tasks,
		append(drift.Implementations(github(t).GitHub, knowledge(server.Knowledge)), drift.ByRules().Directly()...)...)
	return &system{t: t, server: server, client: work.Client{Tasks: server.Tasks, CapMicrodollars: 1_000_000}}, tasks
}

// A task gives up after three broken attempts, but an outage breaks none.
func TestACheckOutlastsAnOutageOfKnowledge(t *testing.T) {
	t.Parallel()
	s, tasks := outlasting(t, func(k knowledgev1connect.KnowledgeServiceClient) knowledgev1connect.KnowledgeServiceClient {
		return &unreachable{KnowledgeServiceClient: k, outages: 4}
	})
	h, err := work.Submit(t.Context(), s.client, "drift", drift.CheckDrift, everything)
	if err != nil {
		t.Fatal(err)
	}
	s.choose("drift", 1)

	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	report, err := work.Await(ctx, s.client, h)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.Text, "- claims/dave/record, version 1") {
		t.Errorf("report:\n%s\nwant one that names its evidence", report.Text)
	}
	if got := tasks.waits.Load(); got != 4 {
		t.Errorf("the check waited %d times for Knowledge, want 4", got)
	}
}

func TestWhatWasStoredBeforeAnOutageIsFoundAgain(t *testing.T) {
	t.Parallel()
	store := &losing{}
	s, tasks := outlasting(t, func(k knowledgev1connect.KnowledgeServiceClient) knowledgev1connect.KnowledgeServiceClient {
		store.KnowledgeServiceClient = k
		return store
	})
	got, err := run(s, "remember", drift.Remember, &driftv1.RememberRequest{
		Claims: &driftv1.Claims{Record: recordAt},
		Facts:  []*driftv1.Facts{{Repository: softAt, Files: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := &driftv1.Remembered{Refs: []*knowledgev1.Ref{
		{Item: "facts/" + soft, Version: 1}, {Item: "claims/" + record, Version: 1},
	}}
	if !proto.Equal(got, want) {
		t.Errorf("remembered %v, want %v", got, want)
	}
	if got := tasks.waits.Load(); got != 1 {
		t.Errorf("the task waited %d times for Knowledge, want once", got)
	}
	if got := store.puts.Load(); got != 2 {
		t.Errorf("%d versions were put, want 2", got)
	}
}

// cutOff is a transport that reaches nothing.
type cutOff struct{}

func (cutOff) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("no route")
}

// telling is a knowledge store whose own answer names an address.
type telling struct {
	knowledgev1connect.KnowledgeServiceClient
}

func (telling) GetVersion(context.Context, *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("cannot reach dave:secret@db:5432"))
}

func TestAnAddressInAnOutageIsNotRecorded(t *testing.T) {
	t.Parallel()
	for name, knowledge := range map[string]knowledgev1connect.KnowledgeServiceClient{
		// The client's own error names the address that it asked.
		"of the client":  knowledgev1connect.NewKnowledgeServiceClient(&http.Client{Transport: cutOff{}}, "http://knowledge.invalid"),
		"of the service": telling{},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, _ := outlasting(t, func(knowledgev1connect.KnowledgeServiceClient) knowledgev1connect.KnowledgeServiceClient {
				return knowledge
			})
			if _, err := work.Submit(t.Context(), s.client, "remember", drift.Remember, &driftv1.RememberRequest{
				Claims: &driftv1.Claims{Record: recordAt},
			}); err != nil {
				t.Fatal(err)
			}
			eventually.Within(t, limit, "the task to wait", func() error {
				attempts := s.task("remember").Attempts
				if len(attempts) == 0 || attempts[0].Explanation != "Knowledge to answer (unavailable)" {
					return fmt.Errorf("attempts: %v", attempts)
				}
				return nil
			})
		})
	}
}
