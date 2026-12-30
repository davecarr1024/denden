//go:build integration

package pages_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func (s *site) expect(path string, status int, parts ...string) {
	s.t.Helper()
	got, body := servertest.Get(s.t, s.URL+path)
	if got != status {
		s.t.Errorf("%s = %d, want %d", path, got, status)
	}
	for _, part := range parts {
		if !strings.Contains(body, part) {
			s.t.Errorf("%s does not show %q:\n%s", path, part, body)
		}
	}
}

func TestATaskPageTellsTheWholeStory(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "plan", tt.Study("rail").Cap(2_000_000))
	plan, err := s.tasks.Claim(t.Context(), connect.NewRequest(&taskv1.ClaimRequest{Worker: "ann", Offers: []*taskv1.Offer{{
		Contract: "denden.testing.v1.WritingService.Study", ContractVersion: 1, Implementation: "ink", ImplementationVersion: "v3", MaxMicrodollars: 500_000,
	}}}))
	s.must(err)
	s.submit(plan.Msg.Lease, "facts", tt.Look("rail"))
	s.submit(plan.Msg.Lease, "check", tt.Review("draft"))
	facts := s.claim("bob")
	value, err := anypb.New(tt.Note("twelve trains"))
	s.must(err)
	_, err = s.tasks.Finish(t.Context(), connect.NewRequest(&taskv1.FinishRequest{Lease: facts, Result: &taskv1.FinishRequest_Value{Value: value}}))
	s.must(err)

	s.expect("/overview", http.StatusOK, "plan/check", "by ink on ann; unfinished below it: check", "$0.5000 of $2.0000 counted against the cap")
	s.expect("/task?id=plan", http.StatusOK, "Cost: $0.0000 and $0.5000 set aside", "ink v3", "rail")
	s.expect("/task?id=plan/facts", http.StatusOK, "twelve trains", "succeeded", "by pen")
	s.expect("/task?id=plan/check", http.StatusOK, "scripts/denden answer plan/check", "ReviewResponse")
	s.submit(nil, "free", tt.Study("sea"))
	s.expect("/task?id=free", http.StatusOK, "no worker has taken it", "May not spend money.")
	s.expect("/task?id=plan/missing", http.StatusNotFound, "There is no such task.")
	s.expect("/task?id=missing", http.StatusNotFound, "There is no such task.")
	s.expect("/task?id=%00", http.StatusNotFound, "There is no such task.")
	s.expect("/missing", http.StatusNotFound)
}
