// Package github is the part of GitHub's REST API that publishing a change
// needs: branches, pull requests with their comments, and the runs of the check. Its errors never
// hold a token.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	contractv1 "github.com/davecarr1024/denden/gen/denden/contract/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	// maxAnswer is the most that is read of an answer in JSON. A page of the
	// longest comments must fit.
	maxAnswer = 16 << 20 // bytes
	// commentPage and commentPages bound how many comments are read.
	commentPage, commentPages = 50, 6
	pullPage                  = 100
)

// Client talks about one repository.
type Client struct {
	HTTP *http.Client
	// API is the address of GitHub's API.
	API string
	// Repository is given as owner/name.
	Repository string
	Tokens     TokenSource
}

// TokenSource gives the token that requests are made with.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// Run is one run of a workflow.
type Run struct {
	ID int64 `json:"id"`
	// Path names the workflow's file.
	Path   string `json:"path"`
	Branch string `json:"head_branch"`
	Status string `json:"status"`
	// Conclusion is empty until Status is completed.
	Conclusion string `json:"conclusion"`
	URL        string `json:"html_url"`
}

// Job is one job of a run.
type Job struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
	Steps      []Step `json:"steps"`
}

// Step is one step of a job.
type Step struct {
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
}

// Pull is a pull request.
type Pull struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"html_url"`
	State  string `json:"state"`
	Draft  bool   `json:"draft"`
	Head   struct {
		SHA string `json:"sha"`
		// Repo is where its commits are. That is another one if somebody without rights
		// here proposes it, and none if that was deleted.
		Repo struct {
			Name string `json:"full_name"`
		} `json:"repo"`
	} `json:"head"`
	// Base is the branch that it proposes to change, and where that was when the pull
	// request was last open.
	Base struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"base"`
	// Merged is when it was merged, zero if it was not.
	Merged time.Time `json:"merged_at"`
	// MergeCommit is the commit that GitHub says merged it.
	MergeCommit string `json:"merge_commit_sha"`
}

// Commit is a commit as GitHub shows it.
type Commit struct {
	SHA    string `json:"sha"`
	Commit struct {
		Message string `json:"message"`
		Author  struct {
			Email string `json:"email"`
		} `json:"author"`
	} `json:"commit"`
	Parents []struct {
		SHA string `json:"sha"`
	} `json:"parents"`
}

// Comment is a comment on a pull request or an issue.
type Comment struct {
	ID      int64     `json:"id"`
	Body    string    `json:"body"`
	URL     string    `json:"html_url"`
	Created time.Time `json:"created_at"`
	Updated time.Time `json:"updated_at"`
	// Association is what GitHub says its author is to the repository.
	Association string `json:"author_association"`
	User        struct {
		Login string `json:"login"`
		// Type is Bot for an App that comments for itself.
		Type string `json:"type"`
	} `json:"user"`
}

// StatusError is an answer that is not a success.
type StatusError struct {
	Method, Path string
	Status       int
	// Message is what GitHub said, cut short.
	Message string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("GitHub answered %d to %s %s: %s", e.Status, e.Method, e.Path, e.Message)
}

// noAnswerError is a request that GitHub did not answer, or not to its end.
type noAnswerError struct{ err error }

func (e *noAnswerError) Error() string { return e.err.Error() }

func (e *noAnswerError) Unwrap() error { return e.err }

// Name is who is away in an outage of GitHub.
const Name = "GitHub"

// Away has a task wait for GitHub.
func (e *noAnswerError) Away() string { return Name }

// Away has a task wait for GitHub if it cannot answer now, so that the same request
// may succeed later. Everything else that it says is an answer, and returns nothing.
func (e *StatusError) Away() string {
	switch {
	case e.Status == http.StatusRequestTimeout, e.Status == http.StatusTooManyRequests, e.Status >= 500 && e.Status <= 599,
		e.Status == http.StatusForbidden && strings.Contains(strings.ToLower(e.Message), "rate limit"):
		return Name
	}
	return ""
}

// Away reports whether an error means that GitHub cannot answer now.
func Away(err error) bool {
	return work.Away(err) == Name
}

// answerBody marks an answer that is cut off while it is read.
type answerBody struct{ io.ReadCloser }

func (b answerBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = &noAnswerError{err}
	}
	return n, err
}

// Branch returns the commit that a branch is at, and whether it exists.
func (c Client) Branch(ctx context.Context, name string) (string, bool, error) {
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	err := c.call(ctx, http.MethodGet, "/git/ref/heads/"+name, nil, &ref)
	var status *StatusError
	if errors.As(err, &status) && status.Status == http.StatusNotFound {
		return "", false, nil
	}
	return ref.Object.SHA, err == nil, err
}

// CreateBranch makes a branch at a commit that GitHub already has. A branch
// that is already there, at that commit, is accepted.
func (c Client) CreateBranch(ctx context.Context, name, commit string) error {
	var made struct{}
	err := c.call(ctx, http.MethodPost, "/git/refs", map[string]string{"ref": "refs/heads/" + name, "sha": commit}, &made)
	if err == nil {
		return nil
	}
	// The answer to an earlier try may have been lost.
	at, found, lookErr := c.Branch(ctx, name)
	if lookErr == nil && found && at == commit {
		return nil
	}
	return errors.Join(err, lookErr)
}

// Advance moves a branch forward to a commit. GitHub refuses it if the branch is
// not at an ancestor of the commit, or if a rule forbids it. To GitHub this is the same
// permission as making a branch, so whether the contract permits it is asked here.
func (c Client) Advance(ctx context.Context, name, commit string) error {
	if permitted, _ := work.Permits(ctx, contractv1.Effect_EFFECT_LAND_CHANGE); !permitted {
		return &work.Failure{Reason: taskv1.Reason_REASON_NOT_PERMITTED, Explanation: "only a task whose contract permits landing may move " + name}
	}
	var moved struct{}
	return c.call(ctx, http.MethodPatch, "/git/refs/heads/"+name, map[string]any{"sha": commit, "force": false}, &moved)
}

// Rules returns the kinds of the rules that GitHub applies to a branch. It does
// not say who may bypass them.
func (c Client) Rules(ctx context.Context, branch string) ([]string, error) {
	var rules []struct {
		Type string `json:"type"`
	}
	err := c.call(ctx, http.MethodGet, "/rules/branches/"+branch+"?per_page=100", nil, &rules)
	var kinds []string
	for _, rule := range rules {
		kinds = append(kinds, rule.Type)
	}
	return kinds, err
}

// BranchMade returns when a branch was last made or pushed to, and whether
// GitHub says.
func (c Client) BranchMade(ctx context.Context, name string) (time.Time, bool, error) {
	var activity []struct {
		Time time.Time `json:"timestamp"`
	}
	query := url.Values{"ref": {"refs/heads/" + name}, "per_page": {"1"}}
	if err := c.call(ctx, http.MethodGet, "/activity?"+query.Encode(), nil, &activity); err != nil || len(activity) == 0 {
		return time.Time{}, false, err
	}
	return activity[0].Time, true, nil
}

// Runs lists the runs of workflows for a commit.
func (c Client) Runs(ctx context.Context, commit string) ([]Run, error) {
	var answer struct {
		Total int   `json:"total_count"`
		Runs  []Run `json:"workflow_runs"`
	}
	err := c.call(ctx, http.MethodGet, "/actions/runs?per_page=100&head_sha="+url.QueryEscape(commit), nil, &answer)
	if answer.Total > len(answer.Runs) {
		err = fmt.Errorf("GitHub has %d runs for %s and showed only %d", answer.Total, commit, len(answer.Runs))
	}
	return answer.Runs, err
}

// Jobs lists the jobs of a run's newest attempt.
func (c Client) Jobs(ctx context.Context, run int64) ([]Job, error) {
	var answer struct {
		Jobs []Job `json:"jobs"`
	}
	err := c.call(ctx, http.MethodGet, "/actions/runs/"+strconv.FormatInt(run, 10)+"/jobs?per_page=100", nil, &answer)
	return answer.Jobs, err
}

// JobLog returns the last bytes of a job's log, at most keep of them.
func (c Client) JobLog(ctx context.Context, job int64, keep int) ([]byte, error) {
	response, err := c.send(ctx, http.MethodGet, "/actions/jobs/"+strconv.FormatInt(job, 10)+"/logs", nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	return tail(response.Body, keep)
}

// tail reads all of a stream and returns its end, without holding more than
// twice that in memory.
func tail(r io.Reader, keep int) ([]byte, error) {
	var kept []byte
	chunk := make([]byte, 32<<10)
	for {
		n, err := r.Read(chunk)
		kept = append(kept, chunk[:n]...)
		if len(kept) > 2*keep {
			kept = append(kept[:0], kept[len(kept)-keep:]...)
		}
		if errors.Is(err, io.EOF) {
			return kept[max(0, len(kept)-keep):], nil
		}
		if err != nil {
			return nil, fmt.Errorf("read a log: %w", err)
		}
	}
}

// OpenPull returns the open pull request from a branch of the repository, and
// whether there is one.
func (c Client) OpenPull(ctx context.Context, branch, base string) (Pull, bool, error) {
	owner, _, _ := strings.Cut(c.Repository, "/")
	query := url.Values{"state": {"open"}, "head": {owner + ":" + branch}, "base": {base}}
	var pulls []Pull
	if err := c.call(ctx, http.MethodGet, "/pulls?"+query.Encode(), nil, &pulls); err != nil || len(pulls) == 0 {
		return Pull{}, false, err
	}
	return pulls[0], true, nil
}

// OpenPulls returns the open pull requests, whoever made them, the latest first.
func (c Client) OpenPulls(ctx context.Context) ([]Pull, error) {
	var all []Pull
	for page := 1; ; page++ {
		var some []Pull
		if err := c.call(ctx, http.MethodGet, fmt.Sprintf("/pulls?state=open&per_page=%d&page=%d", pullPage, page), nil, &some); err != nil {
			return nil, err
		}
		all = append(all, some...)
		if len(some) < pullPage {
			return all, nil
		}
	}
}

// CreatePull opens a pull request.
func (c Client) CreatePull(ctx context.Context, branch, base, title, body string) (Pull, error) {
	var pull Pull
	err := c.call(ctx, http.MethodPost, "/pulls", map[string]string{
		"head": branch, "base": base, "title": title, "body": body,
	}, &pull)
	return pull, err
}

// Pull returns a pull request.
func (c Client) Pull(ctx context.Context, number int) (Pull, error) {
	var pull Pull
	err := c.call(ctx, http.MethodGet, "/pulls/"+strconv.Itoa(number), nil, &pull)
	return pull, err
}

// MergeBase returns the newest commit that two commits have in common.
func (c Client) MergeBase(ctx context.Context, one, other string) (string, error) {
	var answer struct {
		Base struct {
			SHA string `json:"sha"`
		} `json:"merge_base_commit"`
	}
	err := c.call(ctx, http.MethodGet, "/compare/"+one+"..."+other+"?per_page=1", nil, &answer)
	return answer.Base.SHA, err
}

// Range returns the commits that head has and base does not. A range that
// cannot be read whole is an error. There is no limit of its own on their
// number, so that a long range is not refused for good. The context bounds how
// long it reads.
func (c Client) Range(ctx context.Context, base, head string) ([]Commit, error) {
	var all []Commit
	for page := 1; ; page++ {
		var answer struct {
			Total   int      `json:"total_commits"`
			Commits []Commit `json:"commits"`
		}
		path := "/compare/" + base + "..." + head + "?per_page=100&page=" + strconv.Itoa(page)
		if err := c.call(ctx, http.MethodGet, path, nil, &answer); err != nil {
			return nil, err
		}
		all = append(all, answer.Commits...)
		if len(all) >= answer.Total {
			return all, nil
		}
		if len(answer.Commits) == 0 {
			return nil, fmt.Errorf("GitHub did not show all commits from %s to %s", base, head)
		}
	}
}

// GetCommit returns a commit.
func (c Client) GetCommit(ctx context.Context, sha string) (Commit, error) {
	var found Commit
	err := c.call(ctx, http.MethodGet, "/commits/"+sha, nil, &found)
	return found, err
}

// PullsOf returns the pull requests that hold a commit.
func (c Client) PullsOf(ctx context.Context, sha string) ([]Pull, error) {
	var all []Pull
	for page := 1; ; page++ {
		var some []Pull
		path := "/commits/" + sha + "/pulls?per_page=100&page=" + strconv.Itoa(page)
		if err := c.call(ctx, http.MethodGet, path, nil, &some); err != nil {
			return nil, err
		}
		all = append(all, some...)
		if len(some) < 100 {
			return all, nil
		}
	}
}

// pullCommitsShown is the most commits of a pull request that GitHub lists.
const pullCommitsShown = 250

// PullCommits returns the commits of a pull request. A list as long as GitHub
// shows may be cut short, so the commits from its base to its head are added.
func (c Client) PullCommits(ctx context.Context, pull Pull) ([]Commit, error) {
	var all []Commit
	for page := range 3 {
		var some []Commit
		path := "/pulls/" + strconv.Itoa(pull.Number) + "/commits?per_page=100&page=" + strconv.Itoa(page+1)
		if err := c.call(ctx, http.MethodGet, path, nil, &some); err != nil {
			return nil, err
		}
		all = append(all, some...)
		if len(some) < 100 {
			break
		}
	}
	if len(all) < pullCommitsShown {
		return all, nil
	}
	between, err := c.Range(ctx, pull.Base.SHA, pull.Head.SHA)
	if err != nil {
		return nil, err
	}
	listed := map[string]bool{}
	for _, one := range all {
		listed[one.SHA] = true
	}
	for _, one := range between {
		if !listed[one.SHA] {
			all = append(all, one)
		}
	}
	return all, nil
}

// GetComment returns a comment on a pull request or an issue, and whether it is
// still there.
func (c Client) GetComment(ctx context.Context, id int64) (Comment, bool, error) {
	var found Comment
	err := c.call(ctx, http.MethodGet, "/issues/comments/"+strconv.FormatInt(id, 10), nil, &found)
	var status *StatusError
	if errors.As(err, &status) && status.Status == http.StatusNotFound {
		return Comment{}, false, nil
	}
	return found, err == nil, err
}

// Comments returns the newest comments of all pull requests and issues that were
// made or changed since a time, oldest first.
func (c Client) Comments(ctx context.Context, since time.Time) ([]Comment, error) {
	query := url.Values{"sort": {"created"}, "direction": {"desc"}, "since": {since.UTC().Format(time.RFC3339)},
		"per_page": {strconv.Itoa(commentPage)}}
	var all []Comment
	for page := range commentPages {
		query.Set("page", strconv.Itoa(page+1))
		var some []Comment
		if err := c.call(ctx, http.MethodGet, "/issues/comments?"+query.Encode(), nil, &some); err != nil {
			return nil, err
		}
		all = append(all, some...)
		if len(some) < commentPage {
			break
		}
	}
	slices.Reverse(all)
	return all, nil
}

// Say comments on a pull request, and returns the comment as GitHub shows it.
func (c Client) Say(ctx context.Context, pull int, body string) (Comment, error) {
	var made Comment
	err := c.call(ctx, http.MethodPost, "/issues/"+strconv.Itoa(pull)+"/comments", map[string]string{"body": body}, &made)
	return made, err
}

// call sends a request about the repository and decodes the answer.
func (c Client) call(ctx context.Context, method, path string, body, answer any) error {
	response, err := c.send(ctx, method, path, body)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	if err := json.NewDecoder(io.LimitReader(response.Body, maxAnswer)).Decode(answer); err != nil {
		return fmt.Errorf("read GitHub's answer to %s %s: %w", method, path, err)
	}
	return nil
}

// send returns the answer only if it is a success.
func (c Client) send(ctx context.Context, method, path string, body any) (*http.Response, error) {
	token, err := c.Tokens.Token(ctx)
	if err != nil {
		return nil, err
	}
	return send(ctx, c.HTTP, method, c.API, "/repos/"+c.Repository+path, token, body)
}

func send(ctx context.Context, client *http.Client, method, api, path, token string, body any) (*http.Response, error) {
	var content io.Reader
	var failed error
	if body != nil {
		encoded, encodeErr := json.Marshal(body)
		content, failed = bytes.NewReader(encoded), encodeErr
	}
	request, err := http.NewRequestWithContext(ctx, method, api+path, content)
	if err = errors.Join(failed, err); err != nil {
		return nil, fmt.Errorf("ask GitHub %s %s: %w", method, path, err)
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	// The client drops it when a log redirects to another host.
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := client.Do(request)
	if err != nil {
		// The error of a redirect holds its address, which is signed.
		var address *url.Error
		if errors.As(err, &address) {
			err = address.Err
		}
		return nil, &noAnswerError{fmt.Errorf("ask GitHub %s %s: %w", method, path, err)}
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		defer func() { _ = response.Body.Close() }()
		var said struct {
			Message string `json:"message"`
		}
		_ = json.NewDecoder(io.LimitReader(response.Body, maxAnswer)).Decode(&said)
		return nil, &StatusError{method, path, response.StatusCode, said.Message[:min(len(said.Message), 200)]}
	}
	response.Body = answerBody{response.Body}
	// App.Token does not pass on why it could not read an answer, so a token that
	// is cut off is told here.
	if strings.HasSuffix(path, "/access_tokens") {
		whole, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
		_ = response.Body.Close()
		if err != nil {
			return nil, &noAnswerError{errors.New("GitHub gave no token for the App")}
		}
		response.Body = io.NopCloser(bytes.NewReader(whole))
	}
	return response, nil
}
