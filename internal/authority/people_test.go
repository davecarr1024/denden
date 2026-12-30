package authority_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
	"github.com/davecarr1024/denden/internal/authority"
)

// taking takes everything.
type taking struct {
	taskv1connect.UnimplementedTaskServiceHandler
	viewv1connect.UnimplementedViewServiceHandler
}

func (taking) Submit(context.Context, *connect.Request[taskv1.SubmitRequest]) (*connect.Response[taskv1.SubmitResponse], error) {
	return connect.NewResponse(&taskv1.SubmitResponse{}), nil
}

func (taking) Answer(context.Context, *connect.Request[taskv1.AnswerRequest]) (*connect.Response[taskv1.AnswerResponse], error) {
	return connect.NewResponse(&taskv1.AnswerResponse{}), nil
}

func (taking) RetireView(context.Context, *connect.Request[viewv1.RetireViewRequest]) (*connect.Response[viewv1.RetireViewResponse], error) {
	return connect.NewResponse(&viewv1.RetireViewResponse{}), nil
}

func TestWhatAPersonDidIsRecorded(t *testing.T) {
	t.Parallel()
	var acts []string
	record := func(_ context.Context, a authority.Act) { acts = append(acts, a.Who+" "+a.What+" "+a.Subject) }
	mux, guard := http.NewServeMux(), authority.Require(authority.Workers{Secret: secret}, record)
	mux.Handle(taskv1connect.NewTaskServiceHandler(taking{}, guard))
	mux.Handle(viewv1connect.NewViewServiceHandler(taking{}, guard))
	server := httptest.NewServer(twoDoors(mux))
	t.Cleanup(server.Close)
	tasks := func(options ...connect.ClientOption) taskv1connect.TaskServiceClient {
		return taskv1connect.NewTaskServiceClient(http.DefaultClient, server.URL, options...)
	}
	must := func(err error) {
		if err != nil {
			t.Error(err)
		}
	}

	// A person who also shows the secret is still a person.
	_, err := tasks(as("ann"), authority.Show(secret)).Submit(t.Context(), connect.NewRequest(&taskv1.SubmitRequest{Key: "a"}))
	must(err)
	_, err = tasks(as("ann")).Answer(t.Context(), connect.NewRequest(&taskv1.AnswerRequest{Id: "b"}))
	must(err)
	_, err = viewv1connect.NewViewServiceClient(http.DefaultClient, server.URL, as("bob")).RetireView(t.Context(), connect.NewRequest(&viewv1.RetireViewRequest{Id: 7}))
	must(err)
	// What a worker did is in the records of tasks, and what was refused was not done.
	_, err = tasks(authority.Show(secret)).Submit(t.Context(), connect.NewRequest(&taskv1.SubmitRequest{Key: "c"}))
	must(err)
	if _, err = tasks(as("ann")).Cancel(t.Context(), connect.NewRequest(&taskv1.CancelRequest{Id: "d"})); err == nil {
		t.Error("cancelled what this server cannot")
	}

	if want := []string{"ann Submit a", "ann Answer b", "bob RetireView 7"}; !slices.Equal(acts, want) {
		t.Errorf("recorded %q, want %q", acts, want)
	}
}

func TestOnlyAPersonSendsAForm(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		method, login, field string
		only                 []string
		answer, status       int
		want                 []string
	}{
		"a person":                              {http.MethodPost, "ann", "id", nil, 303, 303, []string{"ann /form 7"}},
		"a form about nothing":                  {http.MethodPost, "ann", "", nil, 0, 200, []string{"ann /form "}},
		"a form that was refused":               {http.MethodPost, "ann", "id", nil, 409, 409, nil},
		"nobody":                                {http.MethodPost, "", "id", nil, 303, 303, []string{authority.Nameless + " /form 7"}},
		"what is no name":                       {http.MethodPost, "\xff ", "id", nil, 303, 303, []string{authority.Nameless + " /form 7"}},
		"a long name":                           {http.MethodPost, strings.Repeat("é", 300), "id", nil, 303, 303, []string{strings.Repeat("é", 100) + " /form 7"}},
		"nobody where there is a list":          {http.MethodPost, "", "id", []string{"Ann@example.com"}, 0, 403, nil},
		"a name on the list":                    {http.MethodPost, "ann@example.com", "id", []string{"Ann@example.com"}, 303, 303, []string{"ann@example.com /form 7"}},
		"a name that is not on the list":        {http.MethodPost, "eve@example.com", "id", []string{"ann@example.com"}, 0, 403, nil},
		"whoever is on the machine, on no list": {http.MethodPost, "ann, on Den's machine", "id", []string{"bob@example.com"}, 303, 303, []string{"ann, on Den's machine /form 7"}},
		"more than a name on the list":          {http.MethodPost, strings.Repeat("a", 200) + "@evil", "id", []string{strings.Repeat("a", 200)}, 0, 403, nil},
		"a very long name on the list":          {http.MethodPost, strings.Repeat("a", 210), "id", []string{strings.Repeat("a", 210)}, 303, 303, []string{strings.Repeat("a", 200) + " /form 7"}},
		"who only reads, where there is a list": {http.MethodGet, "", "id", []string{"Ann@example.com"}, 0, 200, nil},
		"nobody who only reads":                 {http.MethodGet, "", "id", nil, 0, 200, nil},
		"nobody who asks if it can":             {http.MethodHead, "", "id", nil, 0, 200, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var acts []string
			form := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if test.answer != 0 {
					w.WriteHeader(test.answer)
				}
			})
			record := func(_ context.Context, a authority.Act) { acts = append(acts, a.Who+" "+a.What+" "+a.Subject) }
			request := httptest.NewRequestWithContext(t.Context(), test.method, "/form", strings.NewReader("id=7"))
			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			request.Header.Set("Tailscale-User-Login", test.login)
			response := httptest.NewRecorder()

			mayAct := authority.Anyone
			if test.only != nil {
				mayAct = authority.Only(test.only)
			}
			authority.Entrance(mayAct)(authority.People(form, test.field, record)).ServeHTTP(response, request)

			if response.Code != test.status || !slices.Equal(acts, test.want) {
				t.Errorf("status %d and %q, want %d and %q", response.Code, acts, test.status, test.want)
			}
		})
	}
}

// A name that does not come in by the entrance for people counts for nothing.
func TestAWorkerCannotNameItselfAsAPerson(t *testing.T) {
	t.Parallel()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/form", http.NoBody)
	request.Header.Set("Tailscale-User-Login", "ann")
	response := httptest.NewRecorder()

	authority.People(http.NotFoundHandler(), "", nothing).ServeHTTP(response, request)

	if response.Code != http.StatusForbidden {
		t.Errorf("status %d, want a refusal", response.Code)
	}
}

func TestTheCommandLineSaysWhoRunsIt(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(authority.Entrance(authority.Only(nil))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, _ := authority.Person(r.Context())
		_, _ = io.WriteString(w, name)
	})))
	t.Cleanup(server.Close)

	response, err := (&http.Client{Transport: authority.As("ann", http.DefaultTransport)}).Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if body, err := io.ReadAll(response.Body); err != nil || string(body) != "ann, on Den's machine" {
		t.Errorf("came in as %q, %v", body, err)
	}
}
