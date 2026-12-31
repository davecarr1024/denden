//go:build integration

package pages_test

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/testkit/browser"
)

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
