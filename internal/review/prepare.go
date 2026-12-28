package review

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"

	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/work"
)

var (
	// Neither part starts with a dash or a dot, so that none can be an option or
	// lead out of a directory.
	repositoryName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*/[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
	commitID       = regexp.MustCompile(`^[0-9a-f]{40}$`)
	// link finds the targets of the links in Markdown.
	link = regexp.MustCompile(`(?m)\]\(\s*<?([^)\s>]+)|^ {0,3}\[[^\]]+\]:\s*<?([^\s>]+)`)
)

// Modes that git gives to the entries of a tree.
const (
	noMode        = "000000"
	linkMode      = "120000"
	submoduleMode = "160000"
)

// Why something is left out.
const (
	binary    = "binary, or not UTF-8"
	submodule = "submodule"
	symlink   = "symbolic link"
	directory = "directory"
	missing   = "not in the base"
	outside   = "outside the repository"
	noRoom    = "no room left for it"
)

// rulesFile is where a project states its rules.
const rulesFile = "AGENTS.md"

var statuses = map[byte]string{'A': "added", 'D': "deleted", 'M': "modified", 'R': "renamed", 'T': "type changed"}

// entry is one line of git's raw comparison of two trees.
type entry struct {
	oldMode, mode, oldID, id string
	status                   byte
	oldPath, path            string // as git holds them; oldPath is set for a rename only
}

func invalid(format string, args ...any) error {
	return &work.Failure{Reason: taskv1.Reason_REASON_INVALID_INPUT, Explanation: fmt.Sprintf(format, args...)}
}

func impossible(format string, args ...any) error {
	return &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: fmt.Sprintf(format, args...)}
}

// preparation is the work of one attempt.
type preparation struct {
	repository
	limits limits
	// noFile and noTree are git's empty file and empty tree.
	noFile, noTree string
	material       *reviewv1.Material
	// taken counts the bytes of messages and patches so far, and changes the
	// changed files, so that a huge change is given up early.
	taken, changes int
}

func (p *preparation) tooLarge() error {
	return impossible("the change is too large to review: its commits, patches, and rules take more than %d bytes",
		p.limits.material)
}

func (p *preparation) take(bytes int) error {
	if p.taken += bytes; p.taken > p.limits.material {
		return p.tooLarge()
	}
	return nil
}

func (from Repositories) prepare(
	ctx context.Context, _ *work.Task, in *reviewv1.PrepareReviewRequest,
) (result work.Result[*reviewv1.Material], err error) {
	_, name, _ := strings.Cut(in.Repository, "/")
	switch {
	case !repositoryName.MatchString(in.Repository) || name == "..":
		return result, invalid("the repository is not given as owner/name")
	case !commitID.MatchString(in.Base) || !commitID.MatchString(in.Head):
		return result, invalid("the base and the head must be full commit IDs")
	}
	ctx, stop := context.WithTimeout(ctx, from.limits.time)
	defer stop()
	root, err := os.MkdirTemp("", "denden-review-")
	if err != nil {
		return result, fmt.Errorf("make a directory: %w", err)
	}
	defer func() {
		if removed := os.RemoveAll(root); removed != nil {
			err = errors.Join(err, fmt.Errorf("remove a directory: %w", removed))
		}
	}()

	p := &preparation{
		repository: repository{root: root, protocol: from.protocol}, limits: from.limits,
		material: &reviewv1.Material{Repository: in.Repository, Base: in.Base, Head: in.Head},
	}
	err = p.fetch(ctx, from.address+"/"+in.Repository, p.limits.repository, p.limits.look, in.Base, in.Head)
	switch {
	case errors.Is(context.Cause(ctx), context.DeadlineExceeded):
		return result, impossible("%s could not be fetched in %s", in.Repository, p.limits.time)
	case errors.Is(err, errRepositoryTooLarge) || size(root) > p.limits.repository:
		return result, impossible("%s is larger than %d bytes", in.Repository, p.limits.repository)
	case isAbsent(err):
		return result, impossible("there is no public repository %s with commits %s and %s", in.Repository, in.Base, in.Head)
	case err != nil:
		return result, fmt.Errorf("fetch %s: %w", in.Repository, err)
	}
	if err := p.gather(ctx); err != nil {
		return result, fmt.Errorf("read %s: %w", in.Repository, err)
	}
	return work.Return(p.material)
}

func (p *preparation) gather(ctx context.Context) error {
	m := p.material
	for _, id := range []string{m.Base, m.Head} {
		kind, err := p.git(ctx, 256, "cat-file", "-t", id)
		if err != nil {
			return err
		}
		if strings.TrimSpace(string(kind)) != "commit" {
			return invalid("%s is not a commit", id)
		}
	}
	var err error
	if p.noFile, err = p.empty(ctx, "blob"); err != nil {
		return err
	}
	if p.noTree, err = p.empty(ctx, "tree"); err != nil {
		return err
	}

	bases, err := p.git(ctx, 1<<20, "merge-base", "--all", m.Base, m.Head)
	if exited(err, 1) {
		return impossible("the base and the head share no history")
	}
	if err != nil {
		return err
	}
	if found := strings.Fields(string(bases)); len(found) == 1 {
		m.MergeBase = found[0]
	} else {
		return impossible("the base and the head have %d best common ancestors, so there is no one net difference", len(found))
	}

	listed, err := p.git(ctx, (p.limits.commits+1)*41, "rev-list", "--reverse", "--topo-order", m.Head, "^"+m.Base)
	ids := strings.Fields(string(listed))
	if errors.Is(err, errTooMuch) || len(ids) > p.limits.commits {
		return impossible("the change has more than %d commits", p.limits.commits)
	}
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return impossible("the head adds no commit to the base")
	}
	for _, id := range ids {
		if err := p.commit(ctx, id); err != nil {
			return err
		}
	}

	net, err := p.compare(ctx, m.MergeBase, m.Head)
	if err != nil {
		return err
	}
	if m.Changes, err = p.patches(ctx, net, reviewv1.Part_PART_CHANGE, ""); err != nil {
		return err
	}
	if err := p.rules(ctx); err != nil {
		return err
	}
	return p.files(ctx, net)
}

// commit adds one commit: its message and what it changes.
func (p *preparation) commit(ctx context.Context, id string) error {
	object, err := p.git(ctx, p.limits.material+1<<16, "cat-file", "commit", id)
	if errors.Is(err, errTooMuch) {
		return p.tooLarge()
	}
	if err != nil {
		return err
	}
	header, message, _ := bytes.Cut(object, []byte("\n\n"))
	c := &reviewv1.Commit{Id: id, Message: clean(string(message))}
	for line := range strings.SplitSeq(string(header), "\n") {
		if parent, ok := strings.CutPrefix(line, "parent "); ok {
			c.Parents = append(c.Parents, parent)
		}
	}
	if err := p.take(len(c.Message)); err != nil {
		return err
	}
	from := p.noTree
	switch len(c.Parents) {
	case 0:
	case 1:
		from = c.Parents[0]
	case 2:
		// The difference from the automatic merge is what whoever merged did,
		// such as dropping a change of one side.
		merged, err := p.git(ctx, 1<<20, "merge-tree", "--write-tree", "--no-messages", "--allow-unrelated-histories",
			c.Parents[0], c.Parents[1])
		// Status 1 says that there were conflicts; the tree holds their markers.
		if err != nil && !exited(err, 1) {
			return err
		}
		from, _, _ = strings.Cut(string(merged), "\n")
	default:
		return impossible("commit %s merges more than two commits, which cannot be shown", id)
	}
	entries, err := p.compare(ctx, from, id)
	if err != nil {
		return err
	}
	if c.Changes, err = p.patches(ctx, entries, reviewv1.Part_PART_COMMIT, id); err != nil {
		return err
	}
	p.material.Commits = append(p.material.Commits, c)
	return nil
}

// compare lists the files that differ between two trees.
func (p *preparation) compare(ctx context.Context, from, to string) ([]entry, error) {
	out, err := p.git(ctx, 4<<20, "diff-tree", "-r", "-z", "--raw", "--no-abbrev", "--no-commit-id",
		"--ignore-submodules=none", "--find-renames=50%", "-l1000", from, to)
	tooMany := impossible("the change touches more than %d files, counted in every commit and in all", p.limits.changes)
	if errors.Is(err, errTooMuch) {
		return nil, tooMany
	}
	if err != nil {
		return nil, err
	}
	var entries []entry
	fields := strings.Split(string(out), "\x00")
	// Each record is its modes, IDs, and status, and then one or two paths.
	for i := 0; i+1 < len(fields); i += 2 {
		head := strings.Fields(strings.TrimPrefix(fields[i], ":"))
		e := entry{oldMode: head[0], mode: head[1], oldID: head[2], id: head[3], status: head[4][0], path: fields[i+1]}
		if e.status == 'R' {
			i++
			e.oldPath, e.path = e.path, fields[i+1]
		}
		entries = append(entries, e)
	}
	if p.changes += len(entries); p.changes > p.limits.changes {
		return nil, tooMany
	}
	return entries, nil
}

// blob returns the contents of a file, or why they are left out.
func (p *preparation) blob(ctx context.Context, id string, limit int64) (string, string, error) {
	out, err := p.git(ctx, int(limit), "cat-file", "blob", id)
	switch {
	case errors.Is(err, errTooMuch):
		return "", fmt.Sprintf("larger than %d bytes", limit), nil
	case err != nil:
		return "", "", err
	case bytes.IndexByte(out, 0) >= 0 || !utf8.Valid(out):
		return "", binary, nil
	}
	return string(out), "", nil
}

// patches returns the changes with their patches, and lists those that have
// none although their contents differ.
func (p *preparation) patches(
	ctx context.Context, entries []entry, part reviewv1.Part, commit string,
) ([]*reviewv1.FileChange, error) {
	changes := make([]*reviewv1.FileChange, 0, len(entries))
	for _, e := range entries {
		c := &reviewv1.FileChange{Status: statuses[e.status], Path: named(e.path), OldMode: e.oldMode, Mode: e.mode}
		if e.oldPath != "" {
			c.OldPath = named(e.oldPath)
		}
		var reason string
		var err error
		if c.Patch, reason, err = p.patch(ctx, e); err != nil {
			return nil, err
		}
		size := len(c.Patch) + len(c.Path) + len(c.OldPath)
		if reason != "" {
			p.omit(part, commit, c.Path, reason)
			size += len(c.Path) + len(reason)
		}
		if err := p.take(size); err != nil {
			return nil, err
		}
		changes = append(changes, c)
	}
	return changes, nil
}

func (p *preparation) patch(ctx context.Context, e entry) (patch, omitted string, err error) {
	if e.oldMode == submoduleMode || e.mode == submoduleMode {
		return "", submodule, nil
	}
	if e.oldID == e.id {
		return "", "", nil // Only its name or mode changed.
	}
	ids := []string{e.oldID, e.id}
	for i, mode := range []string{e.oldMode, e.mode} {
		if mode == noMode {
			ids[i] = p.noFile
			continue
		}
		if _, reason, err := p.blob(ctx, ids[i], p.limits.file); err != nil || reason != "" {
			return "", reason, err
		}
	}
	// A file of short lines grows by a sign on each, and by its headers.
	out, err := p.git(ctx, int(p.limits.file)*5+4096, "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--text",
		"--unified=3", "--diff-algorithm=myers", ids[0], ids[1])
	if err != nil {
		return "", "", err
	}
	// An empty file that appears or disappears has no hunk.
	_, hunks, found := strings.Cut(string(out), "\n@@ ")
	if !found {
		return "", "", nil
	}
	return "@@ " + hunks, "", nil
}

func (p *preparation) omit(part reviewv1.Part, commit, name, reason string) {
	p.material.Omitted = append(p.material.Omitted,
		&reviewv1.Omission{Part: part, Commit: commit, Path: name, Reason: reason})
}

// rules adds the rules as they are at the base: AGENTS.md and the files of the
// repository that it links to.
func (p *preparation) rules(ctx context.Context) error {
	text, err := p.rule(ctx, rulesFile)
	if err != nil {
		return err
	}
	seen := map[string]bool{rulesFile: true}
	for _, found := range link.FindAllStringSubmatch(text, -1) {
		name, ok := target(found[1] + found[2])
		if !ok || seen[name] {
			continue
		}
		seen[name] = true
		if _, err := p.rule(ctx, name); err != nil {
			return err
		}
	}
	return nil
}

// target returns the path that a link in AGENTS.md leads to, if it is a file of
// the repository and not an address or a place in the same page.
func target(link string) (string, bool) {
	link, _, _ = strings.Cut(link, "#")
	address, err := url.Parse(link)
	if err != nil || address.Scheme != "" || address.Host != "" || address.Path == "" ||
		strings.HasPrefix(address.Path, "~") || strings.ContainsRune(address.Path, 0) {
		return "", false
	}
	// A leading slash means the root of the repository.
	return path.Clean(strings.TrimLeft(address.Path, "/")), true
}

// rule adds one document of the rules, or lists why it is left out.
func (p *preparation) rule(ctx context.Context, name string) (string, error) {
	leftOut := func(reason string) (string, error) {
		p.omit(reviewv1.Part_PART_RULE, "", named(name), reason)
		return "", p.take(len(name) + len(reason))
	}
	if name == ".." || strings.HasPrefix(name, "../") {
		return leftOut(outside)
	}
	if name == "." {
		return leftOut(directory)
	}
	out, err := p.git(ctx, 1<<16, "ls-tree", "-z", "--full-tree", p.material.Base, "--", name)
	if err != nil {
		return "", err
	}
	record, _, found := strings.Cut(string(out), "\x00")
	head, listed, _ := strings.Cut(record, "\t")
	if !found || listed != name {
		return leftOut(missing)
	}
	fields := strings.Fields(head)
	switch {
	case fields[1] == "tree":
		return leftOut(directory)
	case fields[0] == submoduleMode:
		return leftOut(submodule)
	case fields[0] == linkMode:
		return leftOut(symlink)
	}
	text, reason, err := p.blob(ctx, fields[2], int64(p.limits.material))
	switch {
	case err != nil:
		return "", err
	case reason == binary:
		return leftOut(reason)
	case reason != "":
		return "", p.tooLarge()
	}
	p.material.Rules = append(p.material.Rules, &reviewv1.Document{Path: named(name), Text: text})
	return text, p.take(len(text))
}

// files adds the full text of the changed files, in git's order of their paths,
// as far as there is room. First every file is listed as left out for want of
// room, so that the material has room for that list whatever else fits.
func (p *preparation) files(ctx context.Context, net []entry) error {
	type candidate struct {
		id     string
		listed *reviewv1.Omission
	}
	var candidates []candidate
	for _, e := range net {
		switch e.mode {
		case noMode:
		case submoduleMode:
			p.omit(reviewv1.Part_PART_FILE, "", named(e.path), submodule)
		case linkMode:
			p.omit(reviewv1.Part_PART_FILE, "", named(e.path), symlink)
		default:
			p.omit(reviewv1.Part_PART_FILE, "", named(e.path), noRoom)
			candidates = append(candidates, candidate{id: e.id, listed: p.material.Omitted[len(p.material.Omitted)-1]})
		}
	}
	m := p.material
	total := proto.Size(m)
	if total > p.limits.material {
		return p.tooLarge()
	}
	for _, c := range candidates {
		text, reason, err := p.blob(ctx, c.id, p.limits.file)
		if err != nil {
			return err
		}
		// What an element of a list adds to a message is what it takes alone.
		without := total - proto.Size(&reviewv1.Material{Omitted: []*reviewv1.Omission{c.listed}})
		if reason != "" {
			was := c.listed.Reason
			c.listed.Reason = reason
			if with := without + proto.Size(&reviewv1.Material{Omitted: []*reviewv1.Omission{c.listed}}); with <= p.limits.material {
				total = with
			} else {
				c.listed.Reason = was
			}
			continue
		}
		document := &reviewv1.Document{Path: c.listed.Path, Text: text}
		if with := without + proto.Size(&reviewv1.Material{Files: []*reviewv1.Document{document}}); with <= p.limits.material {
			total = with
			m.Files = append(m.Files, document)
			m.Omitted = slices.DeleteFunc(m.Omitted, func(o *reviewv1.Omission) bool { return o == c.listed })
		}
	}
	return nil
}

// clean makes a message fit for a value, without hiding any of it: bytes that
// are not UTF-8, and zero bytes, become visible marks.
func clean(message string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(message, "\uFFFD"), "\x00", "\uFFFD")
}

// named writes a path of the repository. One that is not UTF-8, or that holds
// anything that could mislead, is quoted, with its bytes escaped.
func named(path string) string {
	odd := func(r rune) bool { return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) }
	if !utf8.ValidString(path) || strings.HasPrefix(path, `"`) || strings.ContainsFunc(path, odd) {
		return strconv.Quote(path)
	}
	return path
}
