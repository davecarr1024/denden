package drift

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	maxDocument = 1 << 20 // bytes
	// maxExtension is the longest file extension that is taken for one.
	maxExtension = 16 // bytes
)

var (
	// Both parts start with a letter or digit, as the names of items do.
	repositoryName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*/[A-Za-z0-9][A-Za-z0-9_.-]*$`)
	commitHash     = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// GitHub reads public repositories.
type GitHub struct {
	Client *http.Client
	// Archives is the address that serves archives of repositories.
	Archives string
	// API is the address of GitHub's API.
	API string
	// MaxBytes and MaxFiles are how much an unpacked repository may hold.
	MaxBytes int64
	MaxFiles int32
}

// Resolve returns a repository at a commit. The text is "owner/name", which
// means its newest commit, or "owner/name@commit".
func (g GitHub) Resolve(ctx context.Context, text string) (*driftv1.Repository, error) {
	name, commit, pinned := strings.Cut(text, "@")
	if !repositoryName.MatchString(name) || (pinned && !commitHash.MatchString(commit)) {
		return nil, fmt.Errorf("%q is not a repository: use owner/name, or owner/name@ and a full commit hash", text)
	}
	if pinned {
		return &driftv1.Repository{Name: name, Commit: commit}, nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, g.API+"/repos/"+name+"/commits/HEAD", nil)
	var response *http.Response
	if err == nil {
		request.Header.Set("Accept", "application/vnd.github.sha") // Only the hash.
		response, err = g.Client.Do(request)
	}
	if err != nil {
		return nil, fmt.Errorf("find the newest commit of %s: %w", name, err)
	}
	defer func() { _ = response.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(response.Body, maxDocument))
	if err != nil || response.StatusCode != http.StatusOK || !commitHash.Match(answer) {
		return nil, fmt.Errorf("find the newest commit of %s: GitHub answered %s", name, response.Status)
	}
	return &driftv1.Repository{Name: name, Commit: string(answer)}, nil
}

// contents is what a repository holds at one commit.
type contents struct {
	committedAt time.Time
	files       int32
	testFiles   int32
	// kinds counts the files that have each extension.
	kinds map[string]int32
	// documents maps the path of each requested file to its text.
	documents map[string]string
	// shortened says that a requested file was too long to keep all of it.
	shortened bool
}

// read downloads a repository at a commit and keeps the text of the wanted
// files. Nothing is written to disk or run.
func (g GitHub) read(ctx context.Context, r *driftv1.Repository, wanted func(path string) bool) (contents, error) {
	if !repositoryName.MatchString(r.GetName()) || !commitHash.MatchString(r.GetCommit()) {
		return contents{}, &work.Failure{
			Reason:      taskv1.Reason_REASON_INVALID_INPUT,
			Explanation: fmt.Sprintf("%q at %q is not a repository at a full commit hash", r.GetName(), r.GetCommit()),
		}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, g.Archives+"/"+r.Name+"/tar.gz/"+r.Commit, nil)
	if err != nil {
		return contents{}, err
	}
	response, err := g.Client.Do(request)
	if err != nil {
		return contents{}, &work.Outage{Of: github.Name, Err: fmt.Errorf("download %s: %w", r.Name, err)}
	}
	defer func() { _ = response.Body.Close() }()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return contents{}, &work.Failure{
			Reason:      taskv1.Reason_REASON_NOT_POSSIBLE,
			Explanation: fmt.Sprintf("GitHub has no public repository %s with commit %s", r.Name, r.Commit),
		}
	default:
		return contents{}, &github.StatusError{Method: request.Method, Path: request.URL.Path, Status: response.StatusCode}
	}
	found, err := g.unpack(response.Body, wanted)
	if errors.Is(err, errTooLarge) {
		return contents{}, &work.Failure{
			Reason:      taskv1.Reason_REASON_NOT_POSSIBLE,
			Explanation: fmt.Sprintf("%s is too large: the limit is %d files and %d bytes", r.Name, g.MaxFiles, g.MaxBytes),
		}
	}
	if err != nil {
		return contents{}, fmt.Errorf("unpack %s: %w", r.Name, err)
	}
	return found, nil
}

var errTooLarge = errors.New("the repository is too large")

// unpack reads an archive. What it keeps in memory does not grow with the
// repository, apart from the few wanted files and a counter for each extension.
func (g GitHub) unpack(archive io.Reader, wanted func(path string) bool) (contents, error) {
	found := contents{documents: map[string]string{}, kinds: map[string]int32{}}
	unzipped, err := gzip.NewReader(archive)
	if err != nil {
		return found, err
	}
	left := &io.LimitedReader{R: unzipped, N: g.MaxBytes}
	files := tar.NewReader(left)
	for {
		header, err := files.Next()
		if left.N <= 0 || found.files > g.MaxFiles {
			return found, errTooLarge
		}
		if errors.Is(err, io.EOF) {
			return found, nil
		}
		if err != nil {
			return found, err
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}
		// GitHub puts everything in one folder, named after the commit, and
		// dates every file with the commit's time.
		_, name, _ := strings.Cut(path.Clean(header.Name), "/")
		found.committedAt = header.ModTime
		found.files++
		if testFile.MatchString(name) {
			found.testFiles++
		}
		if extension := path.Ext(name); extension != "" && len(extension) <= maxExtension && utf8.ValidString(extension) {
			found.kinds[extension]++
		}
		if !wanted(name) {
			continue
		}
		found.shortened = found.shortened || header.Size > maxDocument
		text, err := io.ReadAll(io.LimitReader(files, maxDocument))
		if left.N <= 0 {
			return found, errTooLarge
		}
		if err != nil {
			return found, err
		}
		found.documents[name] = strings.ToValidUTF8(strings.ReplaceAll(string(text), "\x00", ""), "")
	}
}
