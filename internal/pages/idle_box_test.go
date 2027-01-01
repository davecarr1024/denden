//go:build integration

package pages_test

import "testing"

func TestAnIdleWorldPointsAtTheBoxOnlyForWhoCanSend(t *testing.T) {
	builtFrom(t)
	world := &clocked{}
	world.set(noon)
	api := around(idleWorld{recorded: recorded{clocked: world}})
	for _, login := range []string{"", "ann"} {
		says(t, "who may act", idleSays(t, api, login), []string{beginWork}, nil)
	}
	says(t, "a reader", idleSays(t, api, "eve"), []string{nothingOpen}, []string{beginWork})
}
