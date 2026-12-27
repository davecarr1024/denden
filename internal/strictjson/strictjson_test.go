package strictjson

import (
	"testing"

	"google.golang.org/protobuf/types/known/durationpb"
)

// The app's tests send JSON to a whole server.
func TestOnlyMessagesHaveAnEncoding(t *testing.T) {
	t.Parallel()
	c := codec("json")
	if _, err := c.Marshal("text"); err == nil {
		t.Error("plain text was encoded")
	}
	if err := c.Unmarshal([]byte("{}"), new(string)); err == nil {
		t.Error("plain text was decoded")
	}
	if text, err := c.Marshal(&durationpb.Duration{Seconds: 1}); err != nil || string(text) != `"1s"` {
		t.Errorf("one second = %s, %v", text, err)
	}
}
