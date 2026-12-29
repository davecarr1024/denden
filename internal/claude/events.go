package claude

import (
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/program"
)

// events reads what the program prints, one JSON object on each line. It keeps
// the answer and what was last said about the plan, and drops the rest, so that
// a long edit takes no more memory than a short answer.
type events struct {
	line     program.Output
	result   []byte
	windows  []model.Window
	rejected bool // The last plan event reported a rejected subscription window.
}

// Write never fails, so the program is not disturbed.
func (e *events) Write(p []byte) (int, error) {
	written := len(p)
	for {
		end := bytes.IndexByte(p, '\n')
		if end < 0 {
			_, _ = e.line.Write(p)
			return written, nil
		}
		_, _ = e.line.Write(p[:end])
		e.end()
		p = p[end+1:]
	}
}

// windowNames are how the program's names for the windows of a plan are shown.
var windowNames = map[string]string{"five_hour": "5-hour", "seven_day": "weekly"}

// end takes the line that has been read.
func (e *events) end() {
	line := e.line.Bytes()
	e.line = program.Output{}
	var event struct {
		Type string `json:"type"`
		Plan struct {
			Status  string `json:"status"`
			Kind    string `json:"rateLimitType"`
			Windows map[string]struct {
				Utilization *float64 `json:"utilization"`
				ResetsAt    int64    `json:"resetsAt"`
			} `json:"unifiedWindows"`
		} `json:"rate_limit_info"`
	}
	// A line that is not an event, such as one cut at the limit, is passed over.
	if json.Unmarshal(line, &event) != nil {
		return
	}
	switch event.Type {
	case "result", "":
		e.result = line
	case "rate_limit_event":
		// A transient HTTP 429 or text that mentions quota is insufficient
		// evidence for switching the write to another subscription.
		_, known := windowNames[event.Plan.Kind]
		e.rejected = known && event.Plan.Status == "rejected"
		var windows []model.Window
		for _, name := range slices.Sorted(maps.Keys(event.Plan.Windows)) {
			w := event.Plan.Windows[name]
			if w.Utilization == nil {
				continue
			}
			window := model.Window{
				Name:        cmp.Or(windowNames[name], name),
				UsedPercent: int(math.Round(100 * min(max(*w.Utilization, 0), 1))),
			}
			if w.ResetsAt > 0 {
				window.Resets = time.Unix(w.ResetsAt, 0)
			}
			windows = append(windows, window)
		}
		if len(windows) > 0 {
			e.windows = windows
		}
	}
}
