// Package measure tells a collector, in the form of Prometheus, how a server does. No label
// holds a name, an address, or anything that somebody wrote: whoever reaches the server may
// read them, and each value of a label is a series that is kept for a year.
package measure

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/scheduler"
)

// Path is where the measurements are read.
const Path = "/metrics"

// readLimit is how long each source may take. All of them together stay below the 10 seconds
// that a collector waits, so one that hangs leaves the others.
const readLimit = 2 * time.Second

// windows are the names of a plan's windows that are told. A provider makes up others, and
// they are told as one.
var windows = []string{"5-hour", "weekly", "limit reached"}

// Sources are what a reading asks.
type Sources struct {
	// Plans are the names of plans that are told. Others are left out, as are contracts that
	// this server doesn't know, so that no worker can make up a series.
	Plans    []string
	Counts   func(context.Context) ([]scheduler.Count, error)
	Seen     func(context.Context) ([]scheduler.Seen, error)
	Readings func(context.Context) ([]*planv1.Reading, error)
	Size     func(context.Context) (int64, error)
	// Held says what holds Denden back from choosing, or "" if nothing does.
	Held  func(context.Context) (plans.Held, error)
	Pools map[string]*pgxpool.Pool
}

// Measures counts what a server does, and answers a collector.
type Measures struct {
	all      *prometheus.Registry
	requests *prometheus.HistogramVec
	calls    *prometheus.HistogramVec
	claims   *prometheus.CounterVec
	kind     func(http.Header) string
}

// A page or a call is quick, or it is slow enough to be noticed.
var durations = []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2, 4, 8, 30}

// New returns the measures of a server that was built from a commit. Kind names the kind of
// worker that sent a call, of which there are few.
func New(commit string, kind func(http.Header) string, sources Sources, log *slog.Logger) *Measures {
	m := &Measures{
		all: prometheus.NewRegistry(), kind: kind,
		requests: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "den_http_request_duration_seconds", Help: "How long pages and their forms took.", Buckets: durations,
		}, []string{"route", "code"}),
		calls: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "den_call_duration_seconds", Help: "How long calls of the API took.", Buckets: durations,
		}, []string{"call", "code"}),
		claims: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "den_worker_claims_total", Help: "How often a kind of worker asked for work, and whether it got some. One that got none was free.",
		}, []string{"kind", "got"}),
	}
	built := prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "den_build_info", Help: "The commit that the server was built from."}, []string{"commit"})
	built.WithLabelValues(commit).Set(1)
	m.all.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.requests, m.calls, m.claims, built, stored{sources, log})
	return m
}

// Handler answers a collector.
func (m *Measures) Handler() http.Handler {
	return promhttp.HandlerFor(m.all, promhttp.HandlerOpts{})
}

// Request takes note of an answered request. The route is the pattern that it matched.
func (m *Measures) Request(route string, code int, took time.Duration) {
	m.requests.WithLabelValues(route, strconv.Itoa(code)).Observe(took.Seconds())
}

// Calls measures every call that a server answers.
func (m *Measures) Calls() connect.HandlerOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			began := time.Now()
			response, err := next(ctx, request)
			code := "ok"
			if err != nil {
				code = connect.CodeOf(err).String()
			}
			m.calls.WithLabelValues(request.Spec().Procedure, code).Observe(time.Since(began).Seconds())
			if _, ok := request.Any().(*taskv1.ClaimRequest); ok && err == nil {
				got := response.Any().(*taskv1.ClaimResponse).Task != nil
				m.claims.WithLabelValues(m.kind(request.Header()), strconv.FormatBool(got)).Inc()
			}
			return response, err
		}
	}))
}

// stored tells what is read anew for each reading.
type stored struct {
	Sources
	log *slog.Logger
}

func describe(name, help string, labels ...string) *prometheus.Desc {
	return prometheus.NewDesc("den_"+name, help, labels, nil)
}

var (
	read      = describe("read_success", "Whether a source could be read, 1 or 0.", "source")
	tasks     = describe("tasks", "Unfinished tasks by what they do.", "contract", "doing")
	seen      = describe("offer_seen_timestamp_seconds", "When a worker last offered to fulfil a contract.", "contract", "plan")
	used      = describe("plan_used_ratio", "How full a window of a plan is. Of windows with one name, the fullest.", "plan", "window")
	resets    = describe("plan_resets_timestamp_seconds", "When a window of a plan starts anew.", "plan", "window")
	stops     = describe("plan_stop_ratio", "How full a plan may get before Denden stops asking.", "plan")
	readAt    = describe("plan_read_timestamp_seconds", "When a plan was last read.", "plan")
	size      = describe("database_size_bytes", "What the database takes on the disk.")
	inUse     = describe("database_connections_in_use", "Connections of a pool that are in use.", "pool")
	most      = describe("database_connections_max", "How many connections a pool may have.", "pool")
	waited    = describe("database_connection_wait_seconds_total", "How long callers waited because no connection of a pool was free.", "pool")
	heldBack  = describe("planning_held", "Whether this holds Denden back from choosing work, 1 or 0.", "by")
	allStored = []*prometheus.Desc{read, tasks, seen, used, resets, stops, readAt, size, inUse, most, waited, heldBack}
)

// Describe is part of prometheus.Collector.
func (s stored) Describe(to chan<- *prometheus.Desc) {
	for _, d := range allStored {
		to <- d
	}
}

// Collect is part of prometheus.Collector. A source that fails leaves the others.
func (s stored) Collect(to chan<- prometheus.Metric) {
	gauge := func(d *prometheus.Desc, value float64, labels ...string) {
		to <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, value, labels...)
	}
	told := func(source string, err error) {
		if err != nil {
			s.log.Warn("measures: a source could not be read", "source", source, "error", err)
			gauge(read, 0, source)
			return
		}
		gauge(read, 1, source)
	}

	// What holds planning back is read beside the other sources, so that a database that
	// stalls does not use up all the time that a collector waits.
	var why plans.Held
	var whyErr error
	heldRead := make(chan struct{})
	go func() {
		defer close(heldRead)
		why, whyErr = within(s.Held)
	}()

	counts, err := within(s.Counts)
	told("tasks", err)
	for _, c := range counts {
		gauge(tasks, float64(c.Tasks), c.Contract, c.Doing)
	}
	offers, err := within(s.Seen)
	told("offers", err)
	for _, o := range offers {
		if _, err := contract.Find(o.Contract); err == nil && (o.Plan == "" || slices.Contains(s.Plans, o.Plan)) {
			gauge(seen, seconds(o.At), o.Contract, o.Plan)
		}
	}
	readings, err := within(s.Readings)
	told("plans", err)
	for _, r := range readings {
		if !slices.Contains(s.Plans, r.Plan) {
			continue
		}
		gauge(stops, float64(r.StopPercent)/100, r.Plan)
		gauge(readAt, seconds(r.ReadAt.AsTime()), r.Plan)
		for name, w := range fullest(r.Windows) {
			gauge(used, float64(w.UsedPercent)/100, r.Plan, name)
			if w.ResetsAt != nil {
				gauge(resets, seconds(w.ResetsAt.AsTime()), r.Plan, name)
			}
		}
	}
	bytes, err := within(s.Size)
	told("database", err)
	if err == nil {
		gauge(size, float64(bytes))
	}
	<-heldRead
	// Its error joins those of several records, so only the code is logged.
	if whyErr != nil {
		s.log.Warn("measures: what holds planning back could not be read", "code", connect.CodeOf(whyErr))
		gauge(read, 0, "planning")
	} else {
		gauge(read, 1, "planning")
		for _, by := range plans.EveryHeld {
			gauge(heldBack, map[bool]float64{true: 1}[by == why], string(by))
		}
	}
	for name, pool := range s.Pools {
		now := pool.Stat()
		gauge(inUse, float64(now.AcquiredConns()), name)
		gauge(most, float64(now.MaxConns()), name)
		to <- prometheus.MustNewConstMetric(waited, prometheus.CounterValue, now.EmptyAcquireWaitTime().Seconds(), name)
	}
}

// within reads a source, which has its own time for it.
func within[T any](source func(context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(context.Background(), readLimit)
	defer cancel()
	return source(ctx)
}

// fullest returns one window for each name. A collector refuses a whole reading in which one
// series stands twice.
func fullest(of []*planv1.Window) map[string]*planv1.Window {
	named := map[string]*planv1.Window{}
	for _, w := range of {
		name := w.Name
		if !slices.Contains(windows, name) {
			name = "other"
		}
		if named[name] == nil || named[name].UsedPercent < w.UsedPercent {
			named[name] = w
		}
	}
	return named
}

func seconds(at time.Time) float64 { return float64(at.UnixMilli()) / 1000 }
