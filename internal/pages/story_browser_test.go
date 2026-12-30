//go:build integration

package pages_test

import (
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestAPhoneTellsHowARequestWent(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "job", tt.Study("rail"))
	plan, err := s.tasks.Claim(t.Context(), connect.NewRequest(&taskv1.ClaimRequest{Worker: "ann", Offers: []*taskv1.Offer{{
		Contract: "denden.testing.v1.WritingService.Study", ContractVersion: 1, Implementation: "ink", ImplementationVersion: "v3",
	}}}))
	s.must(err)
	s.submit(plan.Msg.Lease, "facts", tt.Look("rail"))
	s.submit(plan.Msg.Lease, "ask", tt.Review("draft"))
	_, err = s.tasks.Finish(t.Context(), connect.NewRequest(&taskv1.FinishRequest{
		Lease: s.claim("bob"), Result: &taskv1.FinishRequest_RetryBecause{RetryBecause: "the pen broke"},
	}))
	s.must(err)
	var repair *taskv1.Lease
	eventually.Within(t, limit, "the pause before another try to end", func() error {
		if repair = s.claim("cy"); repair == nil {
			return errors.New("cy got no task")
		}
		return nil
	})
	value, err := anypb.New(tt.Note("twelve trains"))
	s.must(err)
	_, err = s.tasks.Finish(t.Context(), connect.NewRequest(&taskv1.FinishRequest{Lease: repair, Result: &taskv1.FinishRequest_Value{Value: value}}))
	s.must(err)

	tab := browser.Open(t, s.URL+"/task?id=job")
	tab.Phone(360, 640)
	const (
		went   = `document.querySelector("#went").innerText`
		folded = `document.querySelector("#timeline details")`
		// Nothing runs past the edge of the screen.
		within = `document.documentElement.scrollWidth <= 360 &&
			[...document.querySelectorAll("#went, #went *, #timeline, #timeline *")].every((n) => n.getBoundingClientRect().right <= 360)`
	)
	tab.Wait(`document.querySelectorAll("#went li").length === 3 && ` + went + `.includes("2 tries") && !` + folded + `.open`)
	tab.Wait(within)

	browser.Eval[bool](tab, `(document.querySelector("#timeline summary").scrollIntoView({block: "center"}), true)`)
	tab.Tap(tab.Middle("#timeline summary"))
	tab.Wait(folded + `.open`)

	// The history stays open when the page is drawn anew.
	value, err = anypb.New(tt.Yes)
	s.must(err)
	_, err = s.tasks.Answer(t.Context(), connect.NewRequest(&taskv1.AnswerRequest{Id: "job/ask", By: "dave", ContractVersion: 1, Value: value}))
	s.must(err)
	tab.Wait(went + `.includes("by dave")`)
	tab.Wait(folded + `.open`)
	tab.Wait(within)
}
