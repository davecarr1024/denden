package pages_test

import (
	"strings"
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/project"
)

func TestOnlyTheRecordedLandingSuppliesTheTitle(t *testing.T) {
	t.Parallel()
	s := underWay{}
	root := askedOf(t, project.Repository, "job", "c", 4)
	withLanding(t, &s, root, "Landed title", "c", 4, noon)
	for i, commit := range []string{"c", "other", "c"} {
		var extra underWay
		withLanding(t, &extra, root, "Wrong title", commit, 4, noon.Add(time.Hour))
		land := extra.tasks[1]
		land.Id += strings.Repeat("x", i+1)
		extra.history[0].Task = land.Id
		if i == 2 {
			land.State = taskv1.State_STATE_FAILED
		}
		s.tasks = append(s.tasks, land)
		s.history = append(s.history, extra.history...)
	}
	s.tasks = append(s.tasks, askedOf(t, project.Repository, "hand", "", 4))
	part := improvedPart(t, landings{s, roadmapOf(t, byHandTable), new(int), new(int)})
	shows(t, part, "Landed title</a> — Denden with help")
	if strings.Count(part, "<li>") != 1 || strings.Contains(part, "Wrong title") {
		t.Fatal(part)
	}
}

func TestHandLandingNeedsAnActualRecord(t *testing.T) {
	t.Parallel()
	heading, table, _ := strings.Cut(byHandTable, "\n")
	roadmap := table + heading + "\n```\n" + table + "```\n" + strings.ReplaceAll(strings.ReplaceAll(table, "Review and landing |", "Landing still pending |"), "#3", "#0")
	s := underWay{tasks: []*taskv1.Task{askedOf(t, project.Repository, "hand", "", 4), askedOf(t, project.Repository, "helped", "", 0)}}
	part := improvedPart(t, landings{s, roadmapOf(t, roadmap), new(int), new(int)})
	shows(t, part, "No change in this reading is confirmed on main.")
}

func TestImprovementsDiscloseAnUnavailableRoadmap(t *testing.T) {
	t.Parallel()
	s := underWay{tasks: []*taskv1.Task{askedOf(t, project.Repository, "job", "abcdef", 4)}}
	docs := roadmapOf(t, byHandTable)
	docs.getFails = true
	part := improvedPart(t, landings{s, docs, new(int), new(int)})
	shows(t, part, "The checked roadmap was unavailable.", "Landed as abcdef</a> — who did it: unknown")
}
