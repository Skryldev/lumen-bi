// Package telemetry is the in-process metrics collector behind the
// ports.Telemetry interface: counters and value distributions rendered in
// the Prometheus text exposition format. It is deliberately dependency-free
// — the deployment does not require a Prometheus server, but the endpoint
// speaks its format so one can scrape it.
package telemetry

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// DefaultBuckets are the observation buckets for duration histograms
// (seconds). They cover sub-millisecond cache hits to worst-case 30 s
// statement timeouts.
var DefaultBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30}

// Collector is a concurrency-safe in-process metrics store. Label sets are
// flat key/value pairs; a metric is identified by its name plus its exact
// label set. Cardinality is bounded by the call sites — route templates and
// small enums, never request identifiers.
type Collector struct {
	mu       sync.Mutex
	counters map[string]*counter
	hists    map[string]*histogram
}

type counter struct {
	name   string // metric name, without labels
	value  float64
	labels string // canonical "k=v,k=v" or "" for no labels
}

type histogram struct {
	name    string // metric name, without labels
	buckets []float64
	counts  []uint64
	sum     float64
	count   uint64
	labels  string
}

// NewCollector creates an empty collector with the default buckets.
func NewCollector() *Collector {
	return &Collector{
		counters: map[string]*counter{},
		hists:    map[string]*histogram{},
	}
}

// Inc adds one to the named counter.
func (c *Collector) Inc(name string, labels ...string) {
	c.Add(name, 1, labels...)
}

// Add adds n to the named counter.
func (c *Collector) Add(name string, n float64, labels ...string) {
	key, canonical := metricKey(name, labels)
	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.counters[key]; ok {
		existing.value += n
		return
	}
	c.counters[key] = &counter{name: name, value: n, labels: canonical}
}

// Observe records one value of the named distribution.
func (c *Collector) Observe(name string, value float64, labels ...string) {
	key, canonical := metricKey(name, labels)
	c.mu.Lock()
	defer c.mu.Unlock()
	h, ok := c.hists[key]
	if !ok {
		h = &histogram{name: name, buckets: DefaultBuckets, counts: make([]uint64, len(DefaultBuckets)+1), labels: canonical}
		c.hists[key] = h
	}
	h.sum += value
	h.count++
	for i, bound := range h.buckets {
		if value <= bound {
			h.counts[i]++
		}
	}
	h.counts[len(h.counts)-1]++ // +Inf bucket
}

// metricKey builds the map key and the canonical label string. Labels are
// flat k/v pairs; a trailing key without a value is dropped, values are
// escaped immediately so free-form text can never corrupt the identity or
// the exposition format. Call sites must still keep label values bounded —
// an unbounded value is unbounded cardinality.
func metricKey(name string, labels []string) (string, string) {
	if len(labels) == 0 {
		return name, ""
	}
	pairs := make([]string, 0, len(labels)/2)
	for i := 0; i+1 < len(labels); i += 2 {
		pairs = append(pairs, labels[i]+`="`+escapeLabelValue(labels[i+1])+`"`)
	}
	sort.Strings(pairs)
	canonical := strings.Join(pairs, ",")
	return name + "{" + canonical + "}", canonical
}

// RenderPrometheus produces the text exposition format: every counter as a
// *_total sample, every histogram as buckets + sum + count, deterministically
// ordered by metric name then labels.
func (c *Collector) RenderPrometheus() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var b strings.Builder

	names := make([]string, 0, len(c.counters))
	for name := range c.counters {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, key := range names {
		entry := c.counters[key]
		fmt.Fprintf(&b, "# TYPE %s counter\n", entry.name)
		writeSample(&b, entry.name, entry.labels, entry.value)
	}

	hnames := make([]string, 0, len(c.hists))
	for name := range c.hists {
		hnames = append(hnames, name)
	}
	sort.Strings(hnames)
	for _, key := range hnames {
		h := c.hists[key]
		fmt.Fprintf(&b, "# TYPE %s histogram\n", h.name)
		// counts[i] is already the cumulative number of observations
		// <= buckets[i] (Observe increments every bucket the value fits).
		for i, bound := range h.buckets {
			le := fmt.Sprintf("%g", bound)
			writeSample(&b, h.name+"_bucket", withLE(h.labels, le), float64(h.counts[i]))
		}
		writeSample(&b, h.name+"_bucket", withLE(h.labels, "+Inf"), float64(h.count))
		writeSample(&b, h.name+"_sum", h.labels, h.sum)
		writeSample(&b, h.name+"_count", h.labels, float64(h.count))
	}
	return b.String()
}

func writeSample(b *strings.Builder, name, labels string, value float64) {
	if labels == "" {
		fmt.Fprintf(b, "%s %g\n", name, value)
		return
	}
	fmt.Fprintf(b, "%s{%s} %g\n", name, labels, value)
}

func withLE(labels, le string) string {
	if labels == "" {
		return `le="` + le + `"`
	}
	// le first, then the rest — deterministic and matches Prometheus order
	// expectations for display purposes.
	return `le="` + le + `",` + labels
}

// escapeLabelValue escapes backslash, quote and newline per the exposition
// format. Applied when rendering label values from untrusted-ish sources
// (paths, status texts).
func escapeLabelValue(v string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return r.Replace(v)
}
