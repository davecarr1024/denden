package pages_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
)

func TestBootstrapListsTheLatestRequestsThatEndedWithoutAPullRequest(t *testing.T) {
	t.Parallel()
	shelf := lessonShelf{lessons: []keptLesson{{file: "internal/x/x.go", recorded: []time.Duration{100 * time.Hour, 100 * time.Hour}}}}
	book := changeBook{}
	book.add(t, pastChange{id: "old", state: taskv1.State_STATE_FAILED, asked: 102 * time.Hour, ended: 101 * time.Hour})
	book.add(t, pastChange{id: "new", state: taskv1.State_STATE_FAILED, asked: 50 * time.Hour, ended: 49 * time.Hour})

	// Too few since the first lesson, so the figures before it are the ones given.
	const before = "Without a pull request: 1 of the last 1 before the first lesson"
	section := lessonsOn(t, lessonPages(lessonAPI(book, shelf)), "")
	shows(t, section, "<summary>"+before+"</summary>", `<li><a href="/task?id=old">Words of old</a>, ended <time`)
	lacks(t, section, `<li><a href="/task?id=new">`)

	api := lessonAPI(book, shelf)
	api.Tasks = authority.ReadTasks{TaskServiceClient: api.Tasks}
	api.Knowledge = authority.ReadKnowledge{KnowledgeServiceClient: api.Knowledge}
	section = lessonsOn(t, authority.Entrance(authority.Only([]string{"ann"}))(lessonPages(api)), "eve")
	shows(t, section, "<p>"+before+"</p>")
	lacks(t, section, "id=old", "Words of")

	// An end without a time is not read, so no request is said to have ended in 1970.
	book.history[0].At = nil
	section = lessonsOn(t, lessonPages(lessonAPI(book, shelf)), "")
	shows(t, section, partly)
	lacks(t, section, "id=old")

	shelf.versionsFail = true
	lacks(t, lessonsOn(t, lessonPages(lessonAPI(book, shelf)), ""), "Without a pull request:")

	for i := range 29 {
		book.add(t, pastChange{
			id: fmt.Sprintf("a-%02d", i), state: taskv1.State_STATE_SUCCEEDED, pull: i >= 11,
			asked: time.Duration(i+3) * time.Hour, ended: time.Duration(i+1) * time.Hour,
		})
	}
	shelf.versionsFail = false
	section = lessonsOn(t, lessonPages(lessonAPI(book, shelf)), "")
	shows(t, section, "<summary>Without a pull request: 12 of the 30 since the first lesson</summary>")
	_, list, _ := strings.Cut(section, `<details data-fold="trouble without">`)
	list, _, _ = strings.Cut(list, "</details>")
	first, last := strings.Index(list, "id=a-00"), strings.Index(list, "id=a-09")
	if strings.Count(list, "<li>") != 10 || first < 0 || last < first {
		t.Errorf("want the ten latest, the latest first:\n%s", list)
	}
}
