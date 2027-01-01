package ask

// A test that fails GitHub's check on a head, and passes on the very same head, fails by
// chance: nothing was changed in between. Once is enough for such a finding.

import (
	"context"
	"errors"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/workspace"
)

const (
	// chanceKept is how long a failure by chance is a finding.
	chanceKept = 3 * 24 * time.Hour
	// byChance begins what was last said of such a finding.
	byChance = "The test failed and then passed on the same version, so it fails by chance. Find the cause, and do not hide it by a longer wait or a second try.\n"
)

// failedPackage is how go test names the package of the tests that failed above it.
var failedPackage = regexp.MustCompile(`(?m)^FAIL[ \t]+(\S+)`)

// looked is what was found in the tasks of a finished request. They no longer change.
type looked struct {
	// wrong says for each task what went wrong in it.
	wrong   []map[string]string
	chances []chance
	// here is as noteBuild leaves it, for the failed attempts of all its tasks.
	here map[string]bool
}

// chance is a test that failed by chance.
type chance struct {
	// what and said are as in a finding.
	what, said string
	// test failed in the package pkg, at the commit head.
	test, pkg, head string
	// at is when the head passed after all, which made it certain.
	at time.Time
	// request is filled in by whoever asks.
	request *taskv1.Task
}

// lookAt reads the tasks of a finished request, or remembers what was in them.
func (d Desk) lookAt(ctx context.Context, request string) (looked, error) {
	if found, ok := d.looked[request]; ok {
		return found, nil
	}
	listed, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Root: request}))
	if err != nil {
		return looked{}, err
	}
	found := looked{here: map[string]bool{}}
	passed := map[string]time.Time{}
	var failed []*changev1.Checked
	for _, t := range listed.Msg.Tasks {
		found.wrong = append(found.wrong, wrong(t))
		for _, a := range t.Attempts {
			if a.State == taskv1.AttemptState_ATTEMPT_STATE_FAILED {
				noteBuild(found.here, failedAs(t.Contract, a.Explanation), a.Build == d.Commit)
			}
		}
		checked := &changev1.Checked{}
		if !returned(t, checked) {
			continue
		}
		if checked.Result == changev1.Checked_RESULT_FAILED {
			failed = append(failed, checked)
			continue
		}
		// A task does not say when it ended, but its attempts do.
		at := t.SubmittedAt.AsTime()
		for _, a := range t.Attempts {
			if ended := a.EndedAt.AsTime(); ended.After(at) {
				at = ended
			}
		}
		passed[checked.Head.GetRepository().GetCommit()] = at
	}
	for _, checked := range failed {
		head := checked.Head.GetRepository().GetCommit()
		at, ok := passed[head]
		if !ok {
			continue
		}
		for test, from := range failedTests(checked.Log) {
			// Without its package the test cannot be looked up, to tell when this is over.
			if pkg := failedPackage.FindStringSubmatch(checked.Log[from:]); pkg != nil {
				found.chances = append(found.chances, chance{
					what: testFailed + test, said: short(checked.Log[from:]),
					test: test, pkg: pkg[1], head: head, at: at,
				})
			}
		}
	}
	d.looked[request] = found
	return found, nil
}

// chances returns the failures by chance in these requests that are not too old. It forgets
// what it remembers of other requests, so that what a choice is shown does not depend on
// when the desk started.
func (d Desk) chances(ctx context.Context, requests []*taskv1.Task, now time.Time) ([]chance, error) {
	maps.DeleteFunc(d.looked, func(id string, _ looked) bool {
		return !slices.ContainsFunc(requests, func(r *taskv1.Task) bool { return r.Id == id })
	})
	var all []chance
	for _, request := range requests {
		found, err := d.lookAt(ctx, request.Id)
		if err != nil {
			return nil, err
		}
		for _, c := range found.chances {
			if now.Sub(c.at) < chanceKept {
				c.request = request
				all = append(all, c)
			}
		}
	}
	return all, nil
}

// holds reports whether a failure by chance is still to be repaired: its request is on
// main, no repair is on main since, and the test is there as it was. Repair is the commit
// of the last repair of the finding that is on main, if there is one.
func (d Desk) holds(ctx context.Context, main string, c chance, repair string) (bool, error) {
	before, err := d.without(ctx, repair, beganAt(c.request))
	if err != nil || before {
		return false, err
	}
	_, onMain, err := d.fate(ctx, c.request)
	if err != nil || !onMain {
		return false, err
	}
	return d.unchanged(ctx, main, c)
}

// unchanged reports whether main has the test in the same file as the version that failed.
// It does not report so if that version cannot be had any more.
func (d Desk) unchanged(ctx context.Context, main string, c chance) (bool, error) {
	source := workspace.Source{Repository: d.Hub.Repository, Base: main, Head: c.head, LocalRepositories: d.Local}
	w, err := workspace.Open(ctx, source)
	if err != nil {
		return false, d.passOver(ctx, source, c, err)
	}
	goMod, _, err := w.File(ctx, main, "go.mod", maxPlan)
	files, listErr := w.Files(ctx, main)
	err = errors.Join(err, listErr)
	_, module, _ := strings.Cut("\n"+goMod, "\nmodule ")
	module, _, _ = strings.Cut(module, "\n")
	// The package of the module itself is in the top folder.
	dir := path.Clean(strings.TrimPrefix(c.pkg+"/", strings.TrimSpace(module)+"/"))
	declares := regexp.MustCompile(`(?m)^func ` + c.test + `\(`)
	same := false
	for _, name := range slices.DeleteFunc(files, func(name string) bool {
		return path.Dir(name) != dir || !strings.HasSuffix(name, "_test.go")
	}) {
		now, _, nowErr := w.File(ctx, main, name, maxPlan)
		then, _, thenErr := w.File(ctx, c.head, name, maxPlan)
		err = errors.Join(err, nowErr, thenErr)
		if declares.MatchString(now) {
			same = same || now == then
		}
	}
	return same, errors.Join(err, w.Close())
}

// passOver takes the failure to fetch main and the version that failed by chance. It
// returns nil, and logs it, if main can be fetched alone, so that only the version is
// missing. If the repository was not reached, or main cannot be read either, it returns an
// error, so that the desk tries again.
func (d Desk) passOver(ctx context.Context, source workspace.Source, c chance, failed error) error {
	if errors.Is(failed, workspace.ErrUnreachable) {
		return failed
	}
	source.Head = source.Base
	w, err := workspace.Open(ctx, source)
	if err != nil {
		return errors.Join(failed, err)
	}
	d.Log.WarnContext(ctx, "takes a failure by chance for no finding, because the version that failed cannot be fetched",
		"test", c.test, "commit", c.head, "error", failed)
	return w.Close()
}

// beganAt returns the commit that a request that is mine was made on.
func beganAt(t *taskv1.Task) string {
	asked := &changev1.DevelopChangeRequest{}
	_ = t.Input.UnmarshalTo(asked) // mine has read it already.
	return asked.Request.Repository.GetCommit()
}
