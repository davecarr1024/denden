package workspace

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// author is who makes every commit that is published.
const author = "Denden <denden@users.noreply.github.com>"

// Commit makes one commit of the patch that Apply accepted, on top of the base,
// and returns its ID. It depends only on the base, the patch, and the message:
// its dates are the base's, so asking again gives the same commit.
func (w *Workspace) Commit(ctx context.Context, message string) (string, error) {
	// After Apply, the index holds the tree that it judged.
	tree, treeErr := w.line(ctx, nil, "write-tree")
	base, baseErr := w.git(ctx, nil, 1<<20, "cat-file", "commit", w.base)
	date, dateErr := commitDate(base)
	if err := errors.Join(treeErr, baseErr, dateErr); err != nil {
		return "", err
	}
	commit := fmt.Sprintf("tree %s\nparent %s\nauthor %s %s +0000\ncommitter %s %s +0000\n\n%s\n",
		tree, w.base, author, date, author, date, strings.TrimSpace(message))
	return w.line(ctx, strings.NewReader(commit), "hash-object", "-t", "commit", "-w", "--stdin")
}

// commitDate returns when a commit was made, in seconds, from its raw form.
func commitDate(commit []byte) (string, error) {
	head, _, _ := strings.Cut(string(commit), "\n\n")
	date := committed.FindStringSubmatch(head)
	if date == nil {
		return "", errors.New("the base commit has no date")
	}
	return date[1], nil
}

var committed = regexp.MustCompile(`(?m)^committer .* (\d+) [+-]\d{4}$`)

// basic is how GitHub takes the token of an App over HTTPS.
func basic(token string) string {
	return base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
}

// Push makes a branch at a commit in the source's repository. A branch that is
// already at that commit is accepted, and one at any other is left as it is. The
// token reaches git in a file, never in its arguments or an address.
func (w *Workspace) Push(ctx context.Context, source Source, commit, branch, token string) (err error) {
	url, _, err := source.location()
	if err != nil {
		return err
	}
	settings := filepath.Join(w.root, "push-settings")
	header := "[http]\n\textraHeader = Authorization: Basic " + basic(token) + "\n"
	if err := os.WriteFile(settings, []byte(header), 0o600); err != nil {
		return fmt.Errorf("prepare the push: %w", withoutPath(err))
	}
	defer func() { err = errors.Join(err, withoutPath(os.Remove(settings))) }()
	ref := "refs/heads/" + branch
	// The empty lease says that the branch must not exist.
	if _, err := w.git(ctx, nil, 4096, "-c", "include.path="+settings, "push", "--quiet",
		"--force-with-lease="+ref+":", "--end-of-options", url, commit+":"+ref); err != nil {
		return fmt.Errorf("push %s: %w", branch, err)
	}
	return nil
}
