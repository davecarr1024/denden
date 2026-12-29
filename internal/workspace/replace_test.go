package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplaceStartsFromTheHeadAndUsesTheSameRulesAsEdit(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit(map[string]string{"docs/first": "old\n", "docs/next": "before\n"})
	head := o.commit(map[string]string{"docs/first": "new\n", "docs/next": "before\n"})
	rules := Rules{Allow: Allowed(nil)}
	w := o.open(base, head)
	_, err := w.Replace(t.Context(), nil, nil, Rules{})
	failed(t, err, "what is allowed")
	diff, err := w.Replace(t.Context(), map[string]string{"docs/next": ""}, nil, rules)
	if err != nil || !strings.Contains(string(diff), "+new\n") || !strings.Contains(string(diff), "-before\n") || strings.Contains(string(diff), "deleted file") {
		t.Fatalf("diff %s, error %v", diff, err)
	}
	_, err = w.Replace(t.Context(), nil, nil, rules)
	failed(t, err, "used before")
	_, err = o.open(base, head).Replace(t.Context(), map[string]string{"docs/first": "private-value"}, nil, Rules{Allow: anything, Secret: "private-value"})
	if err == nil || strings.Contains(err.Error(), "private-value") {
		t.Fatalf("secret should be refused without echoing it: %v", err)
	}
}

func TestReplaceRefusesOtherNamesBeforeOpeningThem(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit(map[string]string{"docs/x": "safe", linkMode + " docs/link": "x"})
	for _, name := range []string{"docs/link", "docs/link/below", "docs/x/below", "Docs/X", "docs/.git/config", "docs/../docs/x", "../outside", "/absolute", ".", "docs/a\x00b"} {
		_, err := o.open(base, base).Replace(t.Context(), map[string]string{name: "bad"}, nil, Rules{Allow: anything})
		if refusal := (*Refusal)(nil); !errors.As(err, &refusal) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestReplaceAddsFiles(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit(map[string]string{"docs/x": "safe\n"})
	diff, err := o.open(base, base).Replace(t.Context(), map[string]string{"docs/new/page": "added\n"}, nil, Rules{Allow: anything})
	if err != nil || !strings.Contains(string(diff), "new file mode 100644") || !strings.Contains(string(diff), "+added\n") {
		t.Fatalf("diff %s, error %v", diff, err)
	}
}

func TestReplaceCountsNewFilesBeforeWritingThem(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit(map[string]string{"docs/x": "safe\n"})
	w := o.open(base, base)
	w.limits.files = 2
	_, err := w.Replace(t.Context(), map[string]string{"docs/a": "", "docs/b": ""}, nil, Rules{Allow: anything})
	refused(t, err, "", "too many")
	if _, err := os.Stat(filepath.Join(w.files(), "docs")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("it wrote files: %v", err)
	}
}
