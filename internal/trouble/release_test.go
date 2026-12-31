package trouble_test

import (
	"strings"
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/trouble"
)

// broken is a request that failed so long ago in a program of this commit.
func broken(id, commit, why string, when time.Duration) *taskv1.Task {
	t := failed(id, why, when)
	t.Attempts[0].Build, t.Attempts[0].Implementation, t.Attempts[0].StartedAt = commit, "writer", ago(when)
	return t
}

func released(commit string, tasks ...*taskv1.Task) []trouble.Case {
	r := trouble.Release{Commit: commit, Since: now.Add(-2 * time.Hour)}
	return r.Released(find(tasks, false), tasks, now)
}

func title(cases []trouble.Case, key string) string {
	for _, c := range cases {
		if c.Key == key {
			return c.Title
		}
	}
	return ""
}

func TestATroubleThatAReleaseBroughtIsCalledNew(t *testing.T) {
	const key, isNew = "cause|ask-2|no file", "New since the last release"
	one, two := broken("ask-1", "new", "no file", time.Hour), broken("ask-2", "new", "no file", time.Minute)
	if got := title(released("new", one, two), key); !strings.HasPrefix(got, isNew) {
		t.Errorf("got %q", got)
	}
	// Once says too little.
	if got := title(released("new", one), "cause|ask-1|no file"); got == "" || strings.HasPrefix(got, isNew) {
		t.Errorf("got %q", got)
	}
	// It was there before, or nobody knows what the server runs.
	before := broken("ask-0", "old", "no file", 48*time.Hour)
	for _, got := range []string{
		title(released("new", before, one, two), key),
		title(released(build.Unknown, one, two), key),
		title(released("", one, two), key),
	} {
		if got == "" || strings.HasPrefix(got, isNew) {
			t.Errorf("got %q", got)
		}
	}
}

func TestAWorkerThatStaysBehindARelaseIsACase(t *testing.T) {
	const key = "release|old|writer"
	for name, test := range map[string]struct {
		commit string
		when   time.Duration
		want   bool
	}{
		"behind":                {"old", time.Hour, true},
		"current":               {"new", time.Hour, false},
		"during the release":    {"old", 100 * time.Minute, false},
		"before the release":    {"old", 3 * time.Hour, false},
		"a person":              {"", time.Hour, false},
		"a program of nobody's": {build.Unknown, time.Hour, false},
	} {
		t.Run(name, func(t *testing.T) {
			got := title(released("new", broken("ask-1", test.commit, "no", test.when), broken("ask-2", "new", "no", 150*time.Minute)), key)
			if (got != "") != test.want {
				t.Errorf("got %q", got)
			}
		})
	}
	// It has caught up since.
	if got := title(released("new", broken("ask-1", "old", "no", time.Hour), broken("ask-2", "new", "no", time.Minute)), key); got != "" {
		t.Errorf("got %q", got)
	}
}
