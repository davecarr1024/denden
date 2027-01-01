//go:build integration

package app_test

import (
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/propose"
	reviews "github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/upkeep"
)

// A record tells apart the attempts of Codex before and after it was asked for
// high effort by their versions. Claude and what asks no model keep theirs.
func TestOnlyWhatAsksCodexHasARevisedVersion(t *testing.T) {
	standIn(t, "codex", "exit 1")
	standIn(t, "claude", "exit 1")
	asking := []string{
		reviews.FindProjectDefects.Name, reviews.FindDefects.Name,
		reviews.FindSimplifications.Name, propose.ChooseParts.Name, propose.DraftProposal.Name, reviews.AvailableProjectDefects.Name,
	}
	for reviewer, want := range map[string][]string{
		"codex": append(slices.Clone(asking),
			judge.JudgeChange.Name, judge.ExplainChange.Name, develop.WriteChange.Name, develop.FixChange.Name,
			planning.PickNext.Name, planning.WordChange.Name, upkeep.JudgeAlignment.Name, upkeep.JudgePiece.Name),
		"claude": nil,
	} {
		t.Run(reviewer, func(t *testing.T) {
			capture := captureOffers{claims: make(chan *taskv1.ClaimRequest, 1)}
			_, handler := taskv1connect.NewTaskServiceHandler(capture)
			server := httptest.NewServer(handler)
			t.Cleanup(server.Close)

			worker(t, map[string]string{config.ServerURL: server.URL, config.Review: reviewer})

			claim := eventually.Receive(t, 30*time.Second, "the worker to offer work", capture.claims)
			var revised []string
			for _, offer := range slices.Concat(claim.Offers, claim.Registrations) {
				if strings.HasSuffix(offer.ImplementationVersion, ".1") {
					revised = append(revised, offer.Contract)
				}
			}
			slices.Sort(revised)
			slices.Sort(want)
			if !slices.Equal(revised, want) {
				t.Errorf("revised %v, want %v", revised, want)
			}
		})
	}
}
