//go:build integration

package pages_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/durationpb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	reviewing "github.com/davecarr1024/denden/internal/review"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// picturesVariable names a folder for the pictures that a reviewer of the pages looks
// at. Without it none are taken, which spares the checks the time.
const picturesVariable = "DENDEN_TEST_PICTURES"

// at claims the oldest ready task under a contract.
func (s *site) at(name string) *taskv1.Lease {
	s.t.Helper()
	wanted, _ := contract.Find(name)
	claimed, err := s.tasks.Claim(s.t.Context(), connect.NewRequest(&taskv1.ClaimRequest{
		Worker: "ann", Offers: []*taskv1.Offer{{Contract: name, ContractVersion: wanted.Version, Implementation: "pen", ImplementationVersion: "v1"}},
	}))
	s.must(err)
	if claimed.Msg.Lease == nil {
		s.t.Fatalf("no task is ready under %s", name)
	}
	return claimed.Msg.Lease
}

// change asks for a made-up change, and returns the task that plans it.
func (s *site) change(key, text string) *taskv1.Lease {
	s.t.Helper()
	s.submit(nil, key, tt.Any(develop.DevelopChange.Name, &changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{Text: text}}).Cap(5_000_000))
	return s.at(develop.DevelopChange.Name)
}

// busy has three requests at work, each at another step, and one that ended.
func (s *site) busy() {
	s.submit(nil, "stations", tt.Any(reviewing.FindSimplifications.Name, &reviewv1.FindSimplificationsRequest{}))
	s.gives(s.at(reviewing.FindSimplifications.Name), &reviewv1.Findings{})

	bells := s.change("bells", "Ring a bell when a train leaves")
	s.submit(bells, "write", tt.Any(develop.WriteChange.Name, &changev1.WriteChangeRequest{}))
	s.gives(s.at(develop.WriteChange.Name), &changev1.Patch{Title: "Ring a bell", Explanation: "It rings.", Diff: "diff --git a/docs/bell.md b/docs/bell.md\nnew file mode 100644\n--- /dev/null\n+++ b/docs/bell.md\n@@ -0,0 +1 @@\n+Ring.\n"})
	s.submit(bells, "defects", tt.Any(reviewing.FindDefects.Name, &reviewv1.FindDefectsRequest{}))
	s.at(reviewing.FindDefects.Name)
	s.submit(bells, "simplifications", tt.Any(reviewing.FindSimplifications.Name, &reviewv1.FindSimplificationsRequest{}))
	s.submit(bells, "combine", tt.Any(reviewing.Combine.Name, &reviewv1.CombineFindingsRequest{}).Fill("defects", "defects").Fill("simplifications", "simplifications"))

	timetable := s.change("timetable", "Show the timetable in large letters")
	s.submit(timetable, "write", tt.Any(develop.WriteChange.Name, &changev1.WriteChangeRequest{}))
	s.at(develop.WriteChange.Name)

	s.change("maps", "Draw a map of every station")
}

// The pictures show made-up requests only, because everybody may see them.
func TestTheWorldCanBePicturedInEachOfItsStates(t *testing.T) {
	t.Parallel()
	folder := os.Getenv(picturesVariable)
	if folder == "" {
		t.Skipf("%s names no folder for the pictures", picturesVariable)
	}
	const live = `!document.body.classList.contains("old") && document.querySelector(".feed").innerText.includes("Live")`
	for name, state := range map[string]struct {
		arrange func(*site)
		cutOff  bool
		shown   string
	}{
		"busy":  {arrange: (*site).busy, shown: `document.querySelectorAll(".point.placed.lit").length >= 4`},
		"empty": {arrange: func(*site) {}, shown: `!document.querySelector(".point")`},
		"quiet": {arrange: func(s *site) {
			bells := s.change("bells", "Ring a bell when a train leaves")
			s.finish(&taskv1.FinishRequest{Lease: bells, Result: &taskv1.FinishRequest_Postpone{Postpone: &taskv1.Postponement{
				Delay: durationpb.New(time.Hour), WaitingFor: "GitHub's check",
			}}})
		}, shown: `document.querySelectorAll(".point.placed").length === 1 && !document.querySelector(".point.lit")`},
		"cut-off": {arrange: (*site).busy, cutOff: true, shown: dark},
		"waiting-for-the-owner": {arrange: func(s *site) {
			s.busy()
			s.submit(nil, "ask", tt.Any(decision.Decide.Name, &decisionv1.DecideRequest{Brief: ringing()}))
		}, shown: `document.querySelectorAll(".point.placed.asks").length === 1`},
		"in-trouble": {arrange: func(s *site) {
			s.busy()
			signals := s.change("signals", "Turn the signals green at night")
			s.finish(&taskv1.FinishRequest{Lease: signals, Result: &taskv1.FinishRequest_Failure{Failure: &taskv1.Failure{
				Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "the signals cannot be reached",
			}}})
		}, shown: `document.querySelectorAll(".point.placed.failed").length === 1`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSite(t, time.Hour)
			s.person.Store(decision.Decide.Name)
			state.arrange(s)
			w := watch(t, s.URL+"/world")
			for screen, size := range map[string][2]int64{"phone": {390, 844}, "large": {1440, 900}} {
				// A page that opens in its window has nothing to arrange anew, so no shape glides.
				s.broken.Store(false)
				w.Resize(size[0], size[1])
				load(w.Tab, `location.assign("/world")`)
				w.Wait(live)
				s.broken.Store(state.cutOff)
				w.Wait(state.shown + ` && ` + rested)
				s.must(os.WriteFile(filepath.Join(folder, name+"-"+screen+".webp"), w.Picture(), 0o600))
			}
		})
	}
}
