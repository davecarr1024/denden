// Package review gathers what reviewers see of a change to a public GitHub
// repository: its commits and their patches, the net difference, the changed
// files, and the rules of the project.
//
// Everything that comes from the repository is treated as hostile: nothing in it
// is checked out or run.
//
// It needs the git program.
package review

import (
	"errors"
	"fmt"
	"os/exec"
	"time"

	"google.golang.org/protobuf/proto"

	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/work"
)

const version = "v1"

// MaxMaterial is the most bytes that the material of a review takes. It is below
// value.MaxSize, so that a later input can hold the material and more.
const MaxMaterial = 768 << 10

// PrepareReview gathers the material of a review.
var PrepareReview = contract.Must[*reviewv1.PrepareReviewRequest, *reviewv1.Material](
	"denden.review.v1.ReviewService.PrepareReview").
	Promising(func(in *reviewv1.PrepareReviewRequest, out *reviewv1.Material) error {
		switch {
		case out.Repository != in.Repository || out.Base != in.Base || out.Head != in.Head:
			return errors.New("the material is of another change")
		case proto.Size(out) > MaxMaterial:
			return fmt.Errorf("the material takes more than %d bytes", MaxMaterial)
		}
		return nil
	})

// limits bound what preparing a review takes.
type limits struct {
	time       time.Duration // for all of it
	look       time.Duration // how often to measure the fetched repository
	repository int64         // bytes that the fetched repository has on disk
	material   int           // bytes of the encoded material
	file       int64         // bytes of a file that is shown or patched
	commits    int           // commits of the change
	changes    int           // changed files, of all commits and the net difference
}

var defaults = limits{
	time:       5 * time.Minute,
	look:       100 * time.Millisecond,
	repository: 200 << 20,
	material:   MaxMaterial,
	file:       256 << 10,
	commits:    200,
	changes:    2000,
}

// Repositories is where repositories are fetched from.
type Repositories struct {
	// address is what the name of a repository is appended to, after a slash.
	address string
	// protocol is the only one that git may use.
	protocol string
	limits   limits
}

// PublicGitHub fetches public repositories from github.com, without a login.
func PublicGitHub() Repositories {
	return Repositories{address: "https://github.com", protocol: "https", limits: defaults}
}

// Local fetches the repository owner/name from the directory of that name below
// a directory. It is for tests.
func Local(directory string) Repositories {
	return Repositories{address: "file://" + directory, protocol: "file", limits: defaults}
}

// Implementations returns how a worker fulfils the contracts of reviews. A
// worker without the git program offers none, and so leaves the work to others.
func Implementations(from Repositories) []work.Implementation {
	if _, err := exec.LookPath("git"); err != nil {
		return nil
	}
	return []work.Implementation{work.Implement(PrepareReview, "git", version, from.prepare)}
}
