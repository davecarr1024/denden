//go:build integration

package app_test

import (
	"html"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

const written = "secretplans"

// signedIn has a client come in with a login, as Tailscale's proxy gives it.
type signedIn string

func (s signedIn) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Tailscale-User-Login", string(s))
	return http.DefaultTransport.RoundTrip(r)
}

// Every text here holds the same word. It follows every link, so a new page is covered too.
func TestAReaderFindsNothingThatSomebodyWrote(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), env{config.PeopleAddr: "localhost:0", config.PublicName: "den.example", config.People: "ann", config.HumanContracts: decision.Decide.Name})
	server.WaitReady()
	ctx := t.Context()
	pack := func(m proto.Message) *anypb.Any {
		packed, err := anypb.New(m)
		if err != nil {
			t.Fatal(err)
		}
		return packed
	}
	done := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	ann := &http.Client{Transport: signedIn("ann")}
	tasks := taskv1connect.NewTaskServiceClient(ann, server.Entrance)
	for key, asked := range map[string]struct {
		contract contract.Definition
		input    proto.Message
	}{
		"ask-1":  {develop.DevelopChange.Definition, &changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{Text: written, Repository: &changev1.Repository{Name: "a/b", Commit: strings.Repeat("a", 40)}}}},
		"wish-1": {propose.Propose.Definition, &proposalv1.ProposeRequest{Wish: written, Repository: &changev1.Repository{Name: "a/b", Commit: strings.Repeat("a", 40)}}},
		"q-1":    {decision.Decide.Definition, &decisionv1.DecideRequest{Brief: &decisionv1.Brief{Title: written, Summary: written, Options: []*decisionv1.Option{{Key: "yes", Label: written}, {Key: "no", Label: written}}}}},
		"q-2":    {decision.Decide.Definition, &decisionv1.DecideRequest{Brief: &decisionv1.Brief{Title: written, Summary: written, Options: []*decisionv1.Option{{Key: "yes", Label: written}, {Key: "no", Label: written}}}}},
	} {
		_, err := tasks.Submit(ctx, connect.NewRequest(&taskv1.SubmitRequest{Key: key, Contract: asked.contract.Name, ContractVersion: asked.contract.Version, Input: pack(asked.input)}))
		done(err)
	}
	_, err := tasks.Cancel(ctx, connect.NewRequest(&taskv1.CancelRequest{Id: "ask-1", Reason: written}))
	done(err)
	_, err = tasks.Answer(ctx, connect.NewRequest(&taskv1.AnswerRequest{Id: "q-2", By: written, ContractVersion: decision.Decide.Version, Value: pack(&decisionv1.Response{Choice: "yes", Text: written})}))
	done(err)
	document, err := structpb.NewStruct(map[string]any{written: written})
	done(err)
	_, err = server.Knowledge.PutVersion(ctx, connect.NewRequest(&knowledgev1.PutVersionRequest{Item: "notes", Value: pack(document), Source: &knowledgev1.Source{Uri: "https://example.com/" + written}}))
	done(err)
	stop, err := http.NewRequestWithContext(ctx, http.MethodPost, server.Entrance+"/stop", strings.NewReader("to=stop"))
	done(err)
	stop.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	stop.Header.Set("Sec-Fetch-Site", "same-origin")
	response, err := ann.Do(stop)
	done(err)
	_ = response.Body.Close()

	link := regexp.MustCompile(`(?:href|src)="(/[^"#]*)`)
	// read is every page that somebody finds, by its path.
	read := func(login string, also ...string) map[string]string {
		client, found := &http.Client{Transport: signedIn(login)}, map[string]string{}
		for next := slices.Concat(also, []string{"/", "/stop", authority.ActsPath}); len(next) > 0; next = next[1:] {
			if _, ok := found[next[0]]; ok || strings.HasPrefix(next[0], "/static/") {
				continue
			}
			request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.Entrance+next[0], http.NoBody)
			done(err)
			response, err := client.Do(request)
			done(err)
			body, err := io.ReadAll(response.Body)
			done(err)
			_ = response.Body.Close()
			if response.StatusCode != http.StatusOK {
				t.Errorf("%s gets %d from %s", login, response.StatusCode, next[0])
			}
			found[next[0]] = string(body)
			for _, to := range link.FindAllStringSubmatch(string(body), -1) {
				next = append(next, html.UnescapeString(to[1]))
			}
		}
		return found
	}
	telling := 0
	seen := read("ann", "/item?name=notes&version=1", "/task?id=ask-1")
	for path, body := range seen {
		if strings.Contains(body, written) {
			telling++
		}
		if path == authority.ActsPath && !strings.Contains(body, "ann") {
			t.Error("ann does not see who did what")
		}
	}
	if telling < 5 {
		t.Errorf("only %d pages show ann what was written, so this test shows little", telling)
	}
	for path, body := range read("eve", slices.Collect(maps.Keys(seen))...) {
		for _, private := range []string{written, "ann"} {
			if words := regexp.MustCompile(`\b` + private).FindString(body); words != "" {
				t.Errorf("%s shows eve %q:\n%s", path, private, body)
			}
		}
	}

	hers := taskv1connect.NewTaskServiceClient(&http.Client{Transport: signedIn("eve")}, server.Entrance)
	got, err := hers.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: "q-2"}))
	done(err)
	if text := protojson.Format(got.Msg); strings.Contains(text, written) || !strings.Contains(text, authority.Hidden) {
		t.Errorf("a call tells eve: %s", text)
	}
}
