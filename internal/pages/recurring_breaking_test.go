package pages_test

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	"github.com/davecarr1024/denden/internal/authority"
)

// countedTexts counts the versions that are read.
type countedTexts struct {
	knowledgev1connect.KnowledgeServiceClient
	reads *atomic.Int32
}

func (c countedTexts) GetVersion(ctx context.Context, r *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	c.reads.Add(1)
	return c.KnowledgeServiceClient.GetVersion(ctx, r)
}

// learnedTimes is a lesson learned so often, the last time so long before noon.
func learnedTimes(file string, times int, last time.Duration) keptLesson {
	k := keptLesson{file: file}
	for i := range times {
		k.recorded = append(k.recorded, last+time.Duration(i)*time.Hour)
	}
	return k
}

// wrongPart is what Knowledge says of what keeps going wrong.
func wrongPart(t *testing.T, body string) string {
	t.Helper()
	_, after, found := strings.Cut(body, `<section id="recurring">`)
	section, _, _ := strings.Cut(after, "</section>")
	if !found {
		t.Fatalf("no part of what keeps going wrong:\n%s", body)
	}
	return section
}

const (
	breaksHeading = "<h3>What breaks most often</h3>"
	toldHeading   = "<h3>What the latest choice was told</h3>"
	rarer         = `<a href="/bootstrap#lessons">Bootstrap says whether repairs became rarer`
)

func TestKnowledgeSaysThatNoLessonWasLearnedTwice(t *testing.T) {
	t.Parallel()
	old := 91 * 24 * time.Hour
	for name, test := range map[string]struct {
		lessons []keptLesson
		says    string
	}{
		"none": {nil, "0 were learned once."},
		"one":  {[]keptLesson{learnedTimes("a.go", 1, time.Hour)}, "1 was learned once."},
		"two":  {[]keptLesson{learnedTimes("a.go", 1, time.Hour), learnedTimes("b.go", 1, time.Hour)}, "2 were learned once."},
		"old ones": {[]keptLesson{
			learnedTimes("a.go", 3, old), learnedTimes("b.go", 1, old), learnedTimes("c.go", 1, time.Hour),
		}, "1 was learned once."},
	} {
		handler := lessonPages(lessonAPI(changeBook{}, lessonShelf{lessons: test.lessons}))
		section := wrongPart(t, knowledgeRead(t.Context(), t, handler, ""))
		shows(t, section, breaksHeading, "No lesson learned in the last 90 days was learned twice; "+test.says, rarer, toldHeading)
		if strings.Contains(section, "<li>") {
			t.Errorf("%s: a lesson is named:\n%s", name, section)
		}
	}
}

func TestKnowledgeBeginsWithTheFiveLessonsLearnedMostOften(t *testing.T) {
	t.Parallel()
	lessons := []keptLesson{learnedTimes("once.go", 1, time.Hour), learnedTimes("old.go", 20, 91*24*time.Hour)}
	for times := 2; times <= 7; times++ {
		lessons = append(lessons, learnedTimes(fmt.Sprintf("f%d.go", times), times, time.Hour))
	}
	// As often as another, but learned longer ago.
	lessons = append(lessons, learnedTimes("earlier.go", 7, 2*time.Hour))
	reads := &atomic.Int32{}
	api := lessonAPI(changeBook{}, lessonShelf{lessons: lessons})
	api.Knowledge = countedTexts{api.Knowledge, reads}
	handler := lessonPages(api)

	section := wrongPart(t, knowledgeRead(t.Context(), t, handler, ""))
	shows(t, section,
		`>f7.go</a> broke TestFirst, TestSecond: learned 7 times, last <time datetime="2026-12-27T11:00:00Z">`,
		`href="/item?name=lessons%2F`, "version=7")
	lacks(t, section, "once.go", "old.go", "f3.go", "f2.go", "were learned once")
	at := 0
	for _, file := range []string{"f7.go", "earlier.go", "f6.go", "f5.go", "f4.go"} {
		next := strings.Index(section, ">"+file+"</a>")
		if next < at {
			t.Errorf("%s is not in its place:\n%s", file, section)
		}
		at = next
	}
	knowledgeRead(t.Context(), t, handler, "")
	if got := reads.Load(); got != 5 {
		t.Errorf("%d texts were read, want 5, once", got)
	}
}

func TestKnowledgeSaysThatItCannotReadWhatBreaks(t *testing.T) {
	t.Parallel()
	twice := []keptLesson{learnedTimes("a.go", 2, time.Hour)}
	for _, test := range []struct {
		shelf lessonShelf
		says  string
	}{
		{lessonShelf{lessons: twice, listFails: true}, "Denden cannot read its lessons now."},
		{lessonShelf{lessons: twice, getsFail: true}, "A lesson that cannot be read now</a>: learned 2 times"},
	} {
		handler := lessonPages(lessonAPI(changeBook{}, test.shelf))
		section := wrongPart(t, knowledgeRead(t.Context(), t, handler, ""))
		shows(t, section, test.says, rarer, toldHeading, "No choice of next work among the latest has such a record yet.")
	}
}

func TestAReaderIsNotToldWhatBreaksMostOften(t *testing.T) {
	t.Parallel()
	reads := &atomic.Int32{}
	api := lessonAPI(changeBook{}, lessonShelf{lessons: []keptLesson{learnedTimes("kept-back.go", 3, time.Hour)}})
	api.Knowledge = countedTexts{api.Knowledge, reads}
	handler := authority.Entrance(authority.Only([]string{"ann"}))(lessonPages(api))

	section := wrongPart(t, knowledgeRead(t.Context(), t, handler, "eve"))
	shows(t, section, "Only who may act here sees what keeps going wrong.")
	lacks(t, section, breaksHeading, toldHeading, rarer, "kept-back.go", "TestFirst")
	if reads.Load() != 0 {
		t.Error("the text of a lesson is read for a reader")
	}
	shows(t, wrongPart(t, knowledgeRead(t.Context(), t, handler, "ann")), "kept-back.go")
}
