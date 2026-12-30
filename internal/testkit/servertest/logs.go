package servertest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/davecarr1024/denden/internal/testkit/eventually"
)

const logLimit = 10 * time.Second

// Fields are the attributes of a log record.
type Fields map[string]any

// Logs captures JSON logs. The zero value is ready to use, and it may be
// written and read at the same time.
type Logs struct {
	mu   sync.Mutex
	text bytes.Buffer
}

// Write implements io.Writer.
func (l *Logs) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(p)
}

// String returns everything written so far.
func (l *Logs) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

// Logger returns a logger that writes here in the format Denden uses.
func (l *Logs) Logger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(l, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

// Find returns the records with the given message and at least the given
// fields, oldest first. Values are compared by how they print, so a test may
// write 200 although JSON numbers are floats.
func (l *Logs) Find(message string, want Fields) []Fields {
	var found []Fields
	for line := range bytes.Lines([]byte(l.String())) {
		var record Fields
		// Output that is not a record, such as usage text, never matches.
		if json.Unmarshal(line, &record) == nil && record["msg"] == message && record.has(want) {
			found = append(found, record)
		}
	}
	return found
}

// Wait returns the first record Find would, waiting for it if necessary. Some
// records are written only after the caller has its answer.
func (l *Logs) Wait(t eventually.T, message string, want Fields) Fields {
	t.Helper()
	var found []Fields
	eventually.Within(t, logLimit, fmt.Sprintf("log record %q with %v", message, want), func() error {
		if found = l.Find(message, want); len(found) == 0 {
			return fmt.Errorf("logs:\n%s", l)
		}
		return nil
	})
	return found[0]
}

func (f Fields) has(want Fields) bool {
	for key, value := range want {
		if got, ok := f[key]; !ok || fmt.Sprint(got) != fmt.Sprint(value) {
			return false
		}
	}
	return true
}
