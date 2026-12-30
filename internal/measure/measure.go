// Package measure tells a collector, in the form of Prometheus, how a server does. No label
// holds a name, an address, or anything that somebody wrote: whoever reaches the server may
// read them, and each value of a label is a series that is kept for a year.
package measure

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/scheduler"
)

// Path is where the measurements are read.
const Path = "/metrics"

// readLimit is how long a reading may ask the database. It is less than the time that a
// collector waits, so that the rest is still told.
const readLimit = 5 * time.Second

// Sources are what a reading asks.
type Sources struct {
	Counts   func(context.Context) ([]scheduler.Count, error)
	Seen     func(context.Context) ([]scheduler.Seen, error)
	Readings func(context.Context) ([]*planv1.Reading, error)
	Size     func(context.Context) (int64, error)
	Pools    map[string]*pgxpool.Pool
}

// Measures counts what a server does, and answers a collector.
type Measures struct {
	all      *prometheus.Registry
	requests *prometheus.HistogramVec
	calls    *prometheus.HistogramVec
	claims   *prometheus.CounterVec
	kind     func(*taskv1.ClaimRequest) string
}

// A page or a call is quick, or it is slow enough to be noticed.
var durations = []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2, 4, 8, 30}

// New returns the measures of a server that was built from a commit. Kind names the kind of
// worker that sent a claim, of which there are few.
func New(commit string, kind func(*taskv1.ClaimRequest) string, sources Sources, log *slog.Logger) *Measures {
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
			if claim, ok := request.Any().(*taskv1.ClaimRequest); ok && err == nil {
				got := response.Any().(*taskv1.ClaimResponse).Task != nil
				m.claims.WithLabelValues(m.kind(claim), strconv.FormatBool(got)).Inc()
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
	seen      = describe("implementation_seen_timestamp_seconds", "When a worker last offered an implementation.", "contract", "plan", "implementation")
	used      = describe("plan_used_ratio", "How full a window of a plan is.", "plan", "window")
	resets    = describe("plan_resets_timestamp_seconds", "When a window of a plan starts anew.", "plan", "window")
	stops     = describe("plan_stop_ratio", "How full a plan may get before Denden stops asking.", "plan")
	readAt    = describe("plan_read_timestamp_seconds", "When a plan was last read.", "plan")
	size      = describe("database_size_bytes", "What the database takes on the disk.")
	inUse     = describe("database_connections_in_use", "Connections of a pool that are in use.", "pool")
	most      = describe("database_connections_max", "How many connections a pool may have.", "pool")
	waited    = describe("database_connection_wait_seconds_total", "How long callers waited because no connection of a pool was free.", "pool")
	allStored = []*prometheus.Desc{read, tasks, seen, used, resets, stops, readAt, size, inUse, most, waited}
)

// Describe is part of prometheus.Collector.
func (s stored) Describe(to chan<- *prometheus.Desc) {
	for _, d := range allStored {
		to <- d
	}
}

// Collect is part of prometheus.Collector. A source that fails leaves the others.
func (s stored) Collect(to chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), readLimit)
	defer cancel()
	gauge := func(d *prometheus.Desc, value float64, labels ...string) {
		to <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, value, labels...)
	}
	told := func(source string, err error) {
		if err != nil {
			s.log.WarnContext(ctx, "measures: a source could not be read", "source", source, "error", err)
			gauge(read, 0, source)
			return
		}
		gauge(read, 1, source)
	}

	counts, err := s.Counts(ctx)
	told("tasks", err)
	for _, c := range counts {
		gauge(tasks, float64(c.Tasks), c.Contract, c.Doing)
	}
	offers, err := s.Seen(ctx)
	told("offers", err)
	for _, o := range offers {
		gauge(seen, seconds(o.At), o.Contract, o.Plan, o.Implementation)
	}
	readings, err := s.Readings(ctx)
	told("plans", err)
	for _, r := range readings {
		gauge(stops, float64(r.StopPercent)/100, r.Plan)
		gauge(readAt, seconds(r.ReadAt.AsTime()), r.Plan)
		for _, w := range r.Windows {
			gauge(used, float64(w.UsedPercent)/100, r.Plan, w.Name)
			if w.ResetsAt != nil {
				gauge(resets, seconds(w.ResetsAt.AsTime()), r.Plan, w.Name)
			}
		}
	}
	bytes, err := s.Size(ctx)
	told("database", err)
	if err == nil {
		gauge(size, float64(bytes))
	}
	for name, pool := range s.Pools {
		now := pool.Stat()
		gauge(inUse, float64(now.AcquiredConns()), name)
		gauge(most, float64(now.MaxConns()), name)
		to <- prometheus.MustNewConstMetric(waited, prometheus.CounterValue, now.EmptyAcquireWaitTime().Seconds(), name)
	}
}

func seconds(at time.Time) float64 { return float64(at.UnixMilli()) / 1000 }
