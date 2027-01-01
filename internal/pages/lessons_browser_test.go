//go:build integration

package pages_test

import (
	"context"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	"github.com/davecarr1024/denden/internal/testkit/browser"
)

// growingShelf lists its last lesson only once it has grown.
type growingShelf struct {
	knowledgev1connect.KnowledgeServiceClient
	grown *atomic.Bool
}

func (g growingShelf) ListItems(ctx context.Context, r *connect.Request[knowledgev1.ListItemsRequest]) (*connect.Response[knowledgev1.ListItemsResponse], error) {
	response, err := g.KnowledgeServiceClient.ListItems(ctx, r)
	if err == nil && !g.grown.Load() && len(response.Msg.Items) > 0 {
		response.Msg.Items = response.Msg.Items[:len(response.Msg.Items)-1]
	}
	return response, err
}

func TestALessonOpenedByHandStaysOpenOverANewReading(t *testing.T) {
	t.Parallel()
	for _, screen := range []string{"mouse", "finger"} {
		t.Run(screen, func(t *testing.T) {
			t.Parallel()
			lessons := []keptLesson{
				{file: "internal/x/x.go", recorded: []time.Duration{time.Hour}},
				{file: "internal/y/y.go", recorded: []time.Duration{2 * time.Hour}},
			}
			grown := &atomic.Bool{}
			api := lessonAPI(changeBook{}, lessonShelf{lessons: lessons})
			api.Knowledge = growingShelf{api.Knowledge, grown}
			server := httptest.NewServer(lessonPages(api))
			t.Cleanup(server.Close)

			tab := browser.Open(t, server.URL+"/bootstrap")
			press := tab.Click
			if screen == "finger" {
				tab.Phone(390, 844)
				press = tab.Tap
			} else {
				tab.Resize(1280, 800)
			}
			entry := `#lessons li[data-item="` + lessons[0].ref().Item + `"]`
			open := `document.querySelector('` + entry + ` details').open`
			// The rest of the lesson can be seen only if both folds are open.
			seen := `document.querySelector('` + entry + ` details p').checkVisibility()`
			reach(tab, press, `#lessons summary`)
			tab.Wait(`document.querySelector("#lessons details").open && !` + open)
			reach(tab, press, entry+` summary`)
			tab.Wait(open + ` && ` + seen)

			grown.Store(true)
			tab.Wait(`document.querySelectorAll("#lessons li").length === 2 && ` + open + ` && ` + seen)
		})
	}
}

func TestAPhoneOpensTheLessonsWithoutScrollingSideways(t *testing.T) {
	t.Parallel()
	book, lessons := movedWorld(t)
	lessons = append(lessons, keptLesson{
		file:     "internal/a_rather_long_folder_name/and_a_file_whose_name_no_phone_can_show_in_one_line.go",
		recorded: []time.Duration{time.Hour},
	})
	server := httptest.NewServer(lessonPages(lessonAPI(book, lessonShelf{lessons: lessons})))
	t.Cleanup(server.Close)

	tab := browser.Open(t, server.URL+"/bootstrap")
	tab.Phone(390, 844)
	// Folded under its one line.
	tab.Wait(`!!document.querySelector("#lessons details") && !document.querySelector("#lessons details").open`)
	reach(tab, tab.Tap, `#lessons summary`)
	tab.Wait(`(() => {
		const part = document.querySelector("#lessons details");
		return part.open && part.textContent.includes("Too few to say") &&
			part.textContent.includes("no_phone_can_show_in_one_line.go") &&
			document.documentElement.scrollWidth <= innerWidth &&
			[...part.querySelectorAll("*")].every((n) => n.scrollWidth <= n.clientWidth || n.clientWidth === 0);
	})()`)
}
