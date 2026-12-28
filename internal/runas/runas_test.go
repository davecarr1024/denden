package runas_test

import (
	"os"
	"os/user"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/runas"
)

// What it does as root is tested with containers, in test/cluster and test/home.
func TestBecomeRefuses(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"no-such-user": "there is no such user",
		"root":         "must not be root",
	} {
		if err := runas.Become(name); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "no-such-user") {
			t.Errorf("Become(%q) = %v, want %q", name, err, want)
		}
	}
}

func TestOnlyRootBecomesSomebody(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root can, and these tests would go on as somebody else")
	}
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	if err := runas.Become(me.Username); err == nil || !strings.Contains(err.Error(), "which only root can") {
		t.Errorf("Become(%q) = %v, want a refusal", me.Username, err)
	}
}
