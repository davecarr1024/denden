package upkeep

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	upkeepv1 "github.com/davecarr1024/denden/gen/denden/upkeep/v1"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

const (
	// maxShown is the most bytes of all that is gathered.
	maxShown = 300 << 10
	// maxNames is the most bytes of the names of what is left out, which are part of it.
	maxNames = 4 << 10
	// maxRead bounds what git shows of the commits, and of the whole difference, before
	// anything is chosen from it.
	maxRead = 16 << 20
	// maxDocument is the most bytes of the document that has the questions.
	maxDocument = 1 << 20

	document = "docs/design-reviews.md"
	heading  = "Questions Of Alignment"
)

// documents are shown whole, before any file, so that a judge can tell whether they keep
// up with each other and with what landed.
var documents = []string{"AGENTS.md", "docs/decisions.md", "docs/standing.md"}

// Repositories says where the projects are read from.
type Repositories struct {
	// Local is for tests only, as in workspace.Source.
	Local string
}

// Gather returns the program that reads what a judge is shown.
func Gather(r Repositories) work.Implementation {
	return work.Implement(GatherLandings, "git", version, r.gather)
}

func (r Repositories) gather(ctx context.Context, _ *work.Task, in *upkeepv1.GatherLandingsRequest) (work.Result[*upkeepv1.Landings], error) {
	landings, err := r.read(ctx, in)
	var refusal *workspace.Refusal
	switch {
	case errors.As(err, &refusal):
		return work.Result[*upkeepv1.Landings]{}, &work.Failure{
			Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "what landed cannot be read: " + refusal.Error(),
		}
	case err != nil:
		return work.Result[*upkeepv1.Landings]{}, err
	}
	return work.Return(landings)
}

func (r Repositories) read(ctx context.Context, in *upkeepv1.GatherLandingsRequest) (landings *upkeepv1.Landings, err error) {
	w, err := workspace.Open(ctx, workspace.Source{Repository: in.Repository, Base: in.Base, Head: in.Head, History: true, LocalRepositories: r.Local})
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, w.Close()) }()
	// This also refuses a base that is no ancestor of the head.
	commits, err := w.Commits(ctx, maxRead)
	landings = &upkeepv1.Landings{}
	left := maxShown - maxNames
	for _, c := range commits {
		subject, _, _ := strings.Cut(strings.TrimSpace(c.Message), "\n")
		left -= len(subject)
		landings.Subjects = append(landings.Subjects, subject)
	}
	if err == nil {
		var text string
		text, _, err = w.File(ctx, in.Head, document, maxDocument)
		landings.Questions = questions(text)
	}
	for _, q := range landings.Questions {
		left -= len(q.Holds) + len(q.Asks)
	}
	switch {
	case err != nil:
	case len(landings.Questions) == 0:
		err = &workspace.Refusal{Path: document, Reason: "has no table under " + strconv.Quote(heading)}
	case left < 0:
		err = &workspace.Refusal{Reason: "the subjects and the questions alone are too long"}
	}
	var difference string
	if err == nil {
		difference, err = w.Difference(ctx, maxRead)
	}
	var whole []*upkeepv1.ShownFile
	for i := 0; err == nil && i < len(documents); i++ {
		var text string
		var found bool
		var tooLarge *workspace.Refusal
		text, found, err = w.File(ctx, in.Head, documents[i], maxShown)
		switch {
		case errors.As(err, &tooLarge):
			landings.LeftOut, err = append(landings.LeftOut, documents[i]), nil
		case found:
			whole = append(whole, &upkeepv1.ShownFile{Path: documents[i], Whole: text})
		}
	}
	if err != nil {
		return nil, err
	}
	show(landings, whole, difference, left)
	return landings, nil
}

// questions returns the rows of the first table under the heading.
func questions(text string) (all []*upkeepv1.Question) {
	under, rows := false, 0
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "#"):
			under = strings.TrimSpace(strings.TrimLeft(line, "#")) == heading
		case under && strings.HasPrefix(line, "|"):
			// The first two rows name the columns and rule them off.
			if rows++; rows > 2 {
				holds, asks, _ := strings.Cut(strings.Trim(line, "|"), "|")
				all = append(all, &upkeepv1.Question{Holds: strings.TrimSpace(holds), Asks: strings.TrimSpace(asks)})
			}
		case rows > 0:
			// The table has ended, and what another one says is no question.
			return all
		}
	}
	return all
}

// show adds the documents, and then what differs in the files that the questions are
// about, as long as there is room: contracts first, then new Go files, then changed ones.
// A file is never cut.
func show(landings *upkeepv1.Landings, whole []*upkeepv1.ShownFile, difference string, left int) {
	const header = "diff --git "
	var ranked [3][]*upkeepv1.ShownFile
	// No line of a file begins like this, because each has a sign before it.
	for _, section := range strings.Split("\n"+difference, "\n"+header)[1:] {
		first, rest, _ := strings.Cut(section, "\n")
		path := pathOf(first)
		shown := &upkeepv1.ShownFile{Path: path, Difference: header + strings.TrimSuffix(section, "\n") + "\n"}
		if i := slices.IndexFunc(whole, func(d *upkeepv1.ShownFile) bool { return d.Path == path }); i >= 0 {
			whole[i].Difference = shown.Difference
			continue
		}
		// A document that is gone has only its difference. One that was too large to be
		// read stays left out.
		if slices.Contains(documents, path) {
			if !slices.Contains(landings.LeftOut, path) {
				whole = append(whole, shown)
			}
			continue
		}
		rank := 2
		switch {
		case strings.HasPrefix(path, "gen/") || strings.HasPrefix(path, "internal/testkit/") || strings.HasSuffix(path, "_test.go"):
			continue
		case strings.HasSuffix(path, ".proto"):
			rank = 0
		case !strings.HasSuffix(path, ".go"):
			continue
		case strings.HasPrefix(rest, "new file mode "):
			rank = 1
		}
		ranked[rank] = append(ranked[rank], shown)
	}
	// What was too large to be read is named already.
	named := len(strings.Join(landings.LeftOut, ""))
	for _, f := range slices.Concat(whole, ranked[0], ranked[1], ranked[2]) {
		switch size := len(f.Path) + len(f.Whole) + len(f.Difference); {
		case size <= left:
			left -= size
			landings.Files = append(landings.Files, f)
		case named+len(f.Path) <= maxNames:
			named += len(f.Path)
			landings.LeftOut = append(landings.LeftOut, f.Path)
		default:
			landings.MoreLeftOut++
		}
	}
}

// pathOf returns the path of "a/path b/path", where both are the same because renames are
// not looked for. git quotes both if a path has unusual characters.
func pathOf(names string) string {
	first := names[:(len(names)-1)/2]
	if unquoted, err := strconv.Unquote(first); err == nil {
		first = unquoted
	}
	return strings.TrimPrefix(first, "a/")
}
