package pages

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/internal/propose"
)

// beyond is what is recorded about something outside Denden.
type beyond struct {
	// Key tells it apart from every other thing of its sort.
	Key string
	// Sign, Name and What say what kind of thing it is, State what became of it,
	// and Text is its title or how its text begins. Address is where it is.
	Sign, Name, What, State, Text, Address string
}

// services says which values hold a thing outside Denden, and what is recorded
// about it. Another service is one more entry. The input is that of the task
// whose value or input holds it.
var services = map[protoreflect.FullName]func(value, input proto.Message) (beyond, bool){
	(&changev1.Checked{}).ProtoReflect().Descriptor().FullName():     checkRun,
	(&changev1.PullRequest{}).ProtoReflect().Descriptor().FullName(): pullRequest,
	(&changev1.Landing{}).ProtoReflect().Descriptor().FullName():     landedCommit,
}

// origins says by the name of a request where its text came from.
var origins = []struct {
	named func(string) bool
	name  string
	// linked says that the address that the request records leads there.
	linked bool
}{
	{propose.FromBox, "Request from the box", false},
	{regexp.MustCompile(`^ask-[0-9]+$`).MatchString, "Comment on GitHub", true},
}

func checkRun(value, _ proto.Message) (beyond, bool) {
	c, ok := value.(*changev1.Checked)
	commit := c.GetHead().GetRepository().GetCommit()
	if !ok || commit == "" && c.RunUrl == "" && c.Result == 0 {
		return beyond{}, false
	}
	found := beyond{
		Key:     fmt.Sprintf("%d|%s|%s", c.Result, commit, c.RunUrl),
		Sign:    "⚑",
		Name:    "GitHub's check",
		What:    "A run of GitHub's check",
		State:   "Its verdict is not recorded.",
		Text:    excerpt(c.Log),
		Address: c.RunUrl,
	}
	switch c.Result {
	case changev1.Checked_RESULT_PASSED:
		found.Name, found.State = found.Name+": passed", "It passed."
	case changev1.Checked_RESULT_FAILED:
		found.Name, found.State = found.Name+": failed", "It failed."
	}
	return found, true
}

func pullRequest(value, input proto.Message) (beyond, bool) {
	p, ok := value.(*changev1.PullRequest)
	if !ok || p.Number == 0 {
		return beyond{}, false
	}
	opened, _ := input.(*changev1.OpenChangeRequest)
	return beyond{
		Key:     fmt.Sprintf("%d|%s", p.Number, p.Url),
		Sign:    "⇄",
		Name:    fmt.Sprintf("Pull request %d", p.Number),
		What:    "A pull request",
		State:   "It was opened.",
		Text:    excerpt(opened.GetPatch().GetTitle()),
		Address: p.Url,
	}, true
}

func landedCommit(value, _ proto.Message) (beyond, bool) {
	l, ok := value.(*changev1.Landing)
	if !ok || l.Commit == "" {
		return beyond{}, false
	}
	short := []rune(l.Commit)
	return beyond{
		Key:   l.Commit,
		Sign:  "●",
		Name:  "Commit " + string(short[:min(len(short), 7)]) + " on main",
		What:  "A commit on main",
		State: "It is on main.",
	}, true
}

// thing is something outside Denden that tasks of a request name.
type thing struct {
	beyond
	// ID is not that of any task, because no task has a colon in its own.
	ID string
	// Beside is the task that it stands by: the one that made it, or else the
	// first that the map shows to name it.
	Beside *node
	// Maker is the task whose value first names it, if any does, and Users are
	// those whose input does.
	Maker *node
	Users []*node
}

// Link is the address of the thing if it may be a link.
func (t *thing) Link() string {
	if strings.HasPrefix(t.Address, "https://") {
		return t.Address
	}
	return ""
}

func thingID(request, sort, key string) string {
	sum := sha256.Sum256([]byte(sort + "|" + key))
	return fmt.Sprintf("thing:%s:%x", request, sum[:8])
}

// excerpt is as much of a text as a page shows of one.
func excerpt(text string) string {
	if start := []rune(text); len(start) > wishStart {
		return string(start[:wishStart]) + "…"
	}
	return text
}

// textThing is the text that a request began with, or false if it has none.
func textThing(root *node) (beyond, bool) {
	text := startOf(root.Task)
	if text == "" {
		return beyond{}, false
	}
	found := beyond{
		Key:   "text",
		Sign:  "¶",
		Name:  "Request, source unknown",
		What:  "The text that the request began with",
		State: "Where it came from is not known.",
		Text:  text,
	}
	for _, origin := range origins {
		if !origin.named(root.Id) {
			continue
		}
		found.Name, found.State = origin.name, "It came from the box."
		if origin.linked {
			found.State, found.Address = "It came from a comment on GitHub.", root.GetOrigin().GetLink()
		}
	}
	return found, true
}
