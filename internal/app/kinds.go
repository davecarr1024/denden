package app

import (
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/codex"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/drift"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/upkeep"
)

// What each kind of worker fulfils in Den. A contract that no list has is refused to all.
var (
	byClaude = []string{
		develop.WriteChange.Name, develop.FixChange.Name, judge.JudgeChange.Name, judge.ExplainChange.Name,
		review.SecondOpinion.Name, review.AvailableOpinion.Name, propose.DraftProposal.Name, propose.ChooseParts.Name, review.FindSimplifications.Name,
		review.AvailableProjectDefects.Name,
		planning.PickNext.Name, planning.WordChange.Name, upkeep.JudgeAlignment.Name, upkeep.JudgePiece.Name,
	}
	byCodex = []string{
		develop.WriteChange.Name, develop.FixChange.Name, judge.JudgeChange.Name, judge.ExplainChange.Name,
		review.FindDefects.Name, review.FindProjectDefects.Name,
		review.FindSimplifications.Name, propose.DraftProposal.Name, propose.ChooseParts.Name, review.AvailableProjectDefects.Name,
		planning.PickNext.Name, planning.WordChange.Name, upkeep.JudgeAlignment.Name, upkeep.JudgePiece.Name,
	}
	// besideCodex is what programs do in the worker that holds Codex's login.
	besideCodex = []string{
		review.ReviewChange.Name, review.Prepare.Name, review.ReadInvariant.Name,
		review.ProjectFindings.Name, review.Combine.Name,
		propose.Propose.Name, propose.FollowUp.Name, propose.BriefProposal.Name, propose.GatherProject.Name, propose.CutProject.Name,
		upkeep.GatherLandings.Name, upkeep.GatherPieces.Name,
	}
	// byWorker needs no login.
	byWorker = []string{
		develop.DevelopChange.Name, develop.NextStep.Name, develop.Answered.Name, planning.ChooseNext.Name,
		upkeep.ReviewAlignment.Name, upkeep.CheckPieces.Name, drift.CheckDrift.Name, drift.ExtractFacts.Name, drift.ExtractClaims.Name, drift.Compare.Name,
		drift.Judge.Name, drift.Remember.Name, drift.WriteReport.Name,
	}
	byPublisher = []string{
		publish.UpdateChange.Name, publish.PublishChange.Name, publish.CheckChange.Name, publish.OpenChange.Name,
		publish.CheckQuickly.Name, publish.AskOwner.Name, publish.AssessChange.Name, publish.LandChange.Name, project.ReconcileDocuments.Name,
		project.RecordHelp.Name, publish.KeepLessons.Name,
	}
)

// kinds are named like their services in compose.yaml.
var kinds = []authority.Kind{
	{Name: "worker", Programs: byWorker, Calls: []string{knowledgev1connect.KnowledgeServicePutVersionProcedure}},
	{
		Name: "writer", Provider: "claude-code", Plan: "claude-plan", Models: byClaude,
		Calls: []string{planv1connect.PlanServiceReportReadingProcedure},
	},
	{
		Name: "reviewer", Provider: "codex", Plan: codex.PlanName, Models: byCodex, Programs: besideCodex,
		Calls: []string{planv1connect.PlanServiceReportReadingProcedure},
	},
	// It takes requests from GitHub, and records what the project's documents say.
	{Name: "publisher", Programs: byPublisher, Calls: []string{
		taskv1connect.TaskServiceSubmitProcedure, taskv1connect.TaskServiceCancelProcedure,
		knowledgev1connect.KnowledgeServicePutVersionProcedure,
	}},
}

// knownPlans are what the kinds draw on.
func knownPlans() []string {
	var plans []string
	for _, kind := range kinds {
		if kind.Plan != "" {
			plans = append(plans, kind.Plan)
		}
	}
	return plans
}
