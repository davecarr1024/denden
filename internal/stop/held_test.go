package stop_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/davecarr1024/denden/internal/stop"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// holdingDen stands in for a scheduler that holds the request "a&b".
type holdingDen struct {
	den
	heldErr error
}

func (d *holdingDen) Held(_ context.Context, root string) (bool, error) {
	return root == "a&b", d.heldErr
}

func asking(t *testing.T, control stop.Control) func(context.Context, string) (bool, error) {
	t.Helper()
	logs := &servertest.Logs{}
	server := httptest.NewServer(stop.Handler(control, stop.Owner{}, "den start", nil, logs.Logger()))
	t.Cleanup(server.Close)
	return stop.AskHeld(http.DefaultClient, server.URL+"/")
}

func TestAProgramAsksWhetherARequestIsHeld(t *testing.T) {
	t.Parallel()
	ask := asking(t, &holdingDen{})
	for root, want := range map[string]bool{"a&b": true, "a": false} {
		if held, err := ask(t.Context(), root); err != nil || held != want {
			t.Errorf("%q: held is %v, %v, want %v", root, held, err, want)
		}
	}
}

func TestWhetherARequestIsHeldIsNotGuessed(t *testing.T) {
	t.Parallel()
	if held, err := asking(t, &holdingDen{heldErr: errors.New("broken")})(t.Context(), "a"); err == nil {
		t.Errorf("held is %v although it could not be read", held)
	}
}

// A server from before holds cannot say, so whoever asks waits.
func TestARequestCountsAsHeldWhereTheServerKnowsNoHolds(t *testing.T) {
	t.Parallel()
	if held, err := asking(t, &den{})(t.Context(), "a"); err != nil || !held {
		t.Errorf("held is %v, %v", held, err)
	}
}
