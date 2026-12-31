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
	switch n := len(w.Asks); {
	case n == 1:
		said = append(said, "1 waits for you")
	case n > 1:
		said = append(said, fmt.Sprintf("%d wait for you", n))
	}
	return strings.Join(said, ", ")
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
