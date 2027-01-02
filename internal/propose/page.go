package propose

import (
	"cmp"
	"context"
	"net/url"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/show"
)

const (
	// maxAddress and maxSubject are the most bytes of the address of a page, and of
	// what it names.
	maxAddress, maxSubject = 2000, 500
	// pageNameRunes is how much of a text names a task or decision.
	pageNameRunes = 80
	// pageNameLimit is how long a request waits for that name.
	pageNameLimit = time.Second

	taskTitle, itemTitle, decisionTitle = "Task", "Item", "Decision"
)

// pageTitles are the pages of Den, by their paths, and what Den calls each.
var pageTitles = map[string]string{
	"/": "World", "/world": "World", "/overview": "Overview", "/for-you": "For you",
	"/decision": decisionTitle, "/task": taskTitle, "/item": itemTitle, "/view": "View",
	"/project": "Project", "/bootstrap": "Bootstrap", "/changes": "Changes", "/tasks": "Tasks", "/execution": "Execution",
	"/knowledge": "Knowledge", "/views": "Views", "/trouble": "Trouble", "/passkey": "Passkey",
	"/stop": "Stop", "/acts": "Who did what", "/plan": "The plan",
}

// subjectForm is the form of the name of a task or an item.
var subjectForm = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*(/[a-z0-9][a-z0-9._-]*)*$`)

// PageAt returns the page of Den at an address, which is a path with its query, or
// nil if there is none. Of the address it keeps only the page and the task,
// decision or item that it names. It reads nothing, so the page has no name yet.
//
// The task that the address of the world names is only what is selected there, and
// is left out.
func PageAt(address string) *proposalv1.Page {
	at, err := url.Parse(address)
	if err != nil || len(address) > maxAddress || at.Scheme != "" || at.Host != "" || at.Opaque != "" {
		return nil
	}
	path, title := at.Path, pageTitles[at.Path]
	if title == "" {
		return nil
	}
	var param string
	switch {
	case title == taskTitle || title == decisionTitle:
		param = "id"
	case title == itemTitle:
		param = "name"
	case path == "/for-you" && at.Query().Has("id"): // It shows that one decision.
		param, title = "id", decisionTitle
	}
	page := &proposalv1.Page{Address: path, Title: title}
	if subject := at.Query().Get(param); param != "" && len(subject) <= maxSubject && subjectForm.MatchString(subject) {
		page.Subject = subject
		page.Address += "?" + url.Values{param: {subject}}.Encode()
	}
	return page
}

// NamePage gives a page the short name of a task, if that is what it is about: the
// title of the decision that it asks for, else how the text of its request
// begins, else the short name of its contract.
func NamePage(page *proposalv1.Page, t *taskv1.Task) {
	if page.GetSubject() == "" || page.Subject != t.GetId() {
		return
	}
	asked, ofOwner := &decisionv1.DecideRequest{}, &decisionv1.ApproveRequest{}
	wished, change := &proposalv1.ProposeRequest{}, &changev1.DevelopChangeRequest{}
	input := cmp.Or(t.GetCompleteInput(), t.GetInput())
	var text string
	switch {
	case input.UnmarshalTo(asked) == nil:
		text = asked.Brief.GetTitle()
	case input.UnmarshalTo(ofOwner) == nil:
		text = ofOwner.Brief.GetTitle()
	case input.UnmarshalTo(wished) == nil:
		text = wished.Wish
	case input.UnmarshalTo(change) == nil:
		text = change.Request.GetText()
	}
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if runes := []rune(line); len(runes) > pageNameRunes {
		line = string(runes[:pageNameRunes]) + "…"
	}
	page.Name = cmp.Or(strings.TrimSpace(line), show.ShortName(t.GetContract()))
}

// lookUpName reads the name of the task or decision that a page is about. One that
// is not there, or cannot be read soon, stays without.
func lookUpName(ctx context.Context, tasks taskv1connect.TaskServiceClient, page *proposalv1.Page) {
	if page.GetSubject() == "" || page.Title != taskTitle && page.Title != decisionTitle {
		return
	}
	limited, cancel := context.WithTimeout(ctx, pageNameLimit)
	defer cancel()
	if found, err := tasks.Get(limited, connect.NewRequest(&taskv1.GetRequest{Id: page.Subject})); err == nil {
		NamePage(page, found.Msg.Task)
	}
}
