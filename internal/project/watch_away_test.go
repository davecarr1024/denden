package project

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/github"
)

// mainAt is a GitHub that says that main is at one commit.
type mainAt string

func (m mainAt) RoundTrip(*http.Request) (*http.Response, error) {
	body := io.NopCloser(strings.NewReader(`{"object":{"sha":"` + string(m) + `"}}`))
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: body}, nil
}

type sameToken struct{}

func (sameToken) Token(context.Context) (string, error) { return "t", nil }

// submissions has no task yet, unless finished says that each one succeeded, and
// counts those that are asked for.
type submissions struct {
	taskv1connect.TaskServiceClient
	made     int
	finished bool
}

func (s *submissions) Get(context.Context, *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	if !s.finished {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no task"))
	}
	return connect.NewResponse(&taskv1.GetResponse{Task: &taskv1.Task{
		Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: &anypb.Any{}}},
	}}), nil
}

// counted is a GitHub that counts how often it is asked.
type counted struct {
	mainAt
	asked *atomic.Int32
}

func (c counted) RoundTrip(request *http.Request) (*http.Response, error) {
	c.asked.Add(1)
	return c.mainAt.RoundTrip(request)
}

// An outage gives way to missing documents, which no retry repairs.
func TestTheWatchSaysANewReasonAndDoesNotHurryForIt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		items := &shaky{answers: &answers{}}
		items.away.Store(true)
		asked, logs := &atomic.Int32{}, &bytes.Buffer{}
		hub := github.Client{
			HTTP: &http.Client{Transport: counted{mainAt(strings.Repeat("a", 40)), asked}}, API: "http://github.invalid",
			Repository: Repository, Tokens: sameToken{},
		}
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		done := make(chan struct{})
		go func() {
			defer close(done)
			Watch(ctx, items, &submissions{finished: true}, hub, slog.New(slog.NewJSONHandler(logs, nil)))
		}()

		<-time.After(time.Minute)
		items.away.Store(false)
		<-time.After(longestRetry)
		synctest.Wait()
		if got := logs.String(); strings.Count(got, `"project sync paused"`) != 2 || !strings.Contains(got, errInconsistent.Error()) {
			t.Errorf("logged %s, want a second pause with its reason", got)
		}
		before := asked.Load()
		<-time.After(time.Hour)
		synctest.Wait()

		// Four looks, and each asks GitHub once for the documents and once for help.
		if got := asked.Load() - before; got != 8 {
			t.Errorf("asked GitHub %d times in an hour, want 8", got)
		}
		stop()
		<-done
	})
}

func (s *submissions) Submit(_ context.Context, request *connect.Request[taskv1.SubmitRequest]) (*connect.Response[taskv1.SubmitResponse], error) {
	s.made++
	return connect.NewResponse(&taskv1.SubmitResponse{Task: &taskv1.Task{Id: request.Msg.Key}}), nil
}

// shaky is Knowledge that can be away.
type shaky struct {
	*answers
	away atomic.Bool
}

func (s *shaky) GetVersion(ctx context.Context, request *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	if s.away.Load() {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("private address"))
	}
	return s.answers.GetVersion(ctx, request)
}

func TestTheWatchGoesOnOnceKnowledgeIsBack(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		items := &shaky{answers: &answers{}}
		items.away.Store(true)
		tasks, logs := &submissions{}, &bytes.Buffer{}
		hub := github.Client{
			HTTP: &http.Client{Transport: mainAt(strings.Repeat("a", 40))}, API: "http://github.invalid",
			Repository: Repository, Tokens: sameToken{},
		}
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		done := make(chan struct{})
		go func() {
			defer close(done)
			Watch(ctx, items, tasks, hub, slog.New(slog.NewJSONHandler(logs, nil)))
		}()

		// It looks at the start, and after waits of 30s, 1, 2, 4, 5 and 5 minutes.
		<-time.After(20 * time.Minute)
		synctest.Wait()
		if got := logs.String(); strings.Count(got, `"project sync paused"`) != 1 || !strings.Contains(got, errUnavailable.Error()) {
			t.Errorf("logged %s, want one pause and its reason", got)
		}
		items.away.Store(false)
		<-time.After(longestRetry)
		synctest.Wait()

		if tasks.made == 0 {
			t.Error("asked for no task")
		}
		for _, message := range []string{"project sync goes on", "the record of help goes on"} {
			if got := strings.Count(logs.String(), `"`+message+`"`); got != 1 {
				t.Errorf("%q was logged %d times, want once", message, got)
			}
		}
		if strings.Contains(logs.String(), "private") {
			t.Errorf("logged the text of an error: %s", logs)
		}
		items.away.Store(true)
		<-time.After(every)
		synctest.Wait()
		stopped := time.Now()
		stop()
		<-done
		if took := time.Since(stopped); took != 0 {
			t.Errorf("stopping took %s", took)
		}
	})
}
