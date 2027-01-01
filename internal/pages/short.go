package pages

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// Short says in a few words how things are, for the bar above the map.
func (w world) Short() string {
	said := []string{fmt.Sprintf("%d running", w.Running)}
	if w.Failed > 0 {
		said = append(said, fmt.Sprintf("%d failed", w.Failed))
	}
	if n := len(w.Asks); n > 0 {
		said = append(said, waitForYou(n))
	}
	return strings.Join(said, ", ")
}

// counted says how many there are of something, in its words for one or more.
func counted(n int, one, more string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, more)
}

// waitForYou is how both Short and Line say what waits for the owner.
func waitForYou(n int) string { return counted(n, "waits for you", "wait for you") }

// Line says how things are with the project, under its name on the map seen from
// far out. A part of which there is none is left out.
func (w world) Line() string {
	var said []string
	if w.Working > 0 {
		said = append(said, counted(w.Working, "request at work", "requests at work"))
	}
	if n := len(w.Asks); n > 0 {
		said = append(said, waitForYou(n))
	}
	troubled := 0
	for _, region := range w.Regions {
		if region.Live && region.Mark != nil && len(region.Mark.Cases) > 0 {
			troubled++
		}
	}
	if troubled > 0 {
		said = append(said, counted(troubled, "in trouble", "in trouble"))
	}
	return strings.Join(said, " · ")
}

// Lead is where Short leads: to the first task that failed, or else to what
// waits, or else to the overview.
func (w world) Lead() string {
	for _, region := range w.Regions {
		i := slices.IndexFunc(region.All, func(n *node) bool { return n.Sign.Look == "failed" })
		if region.Live && i >= 0 {
			return "/task?id=" + url.QueryEscape(region.All[i].Id)
		}
	}
	if len(w.Asks) > 0 {
		return "/for-you"
	}
	return "/overview"
}
