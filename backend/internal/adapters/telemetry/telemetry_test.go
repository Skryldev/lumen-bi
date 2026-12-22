package telemetry

import (
	"strings"
	"sync"
	"testing"
)

func TestCounterAggregatesAndRenders(t *testing.T) {
	c := NewCollector()
	c.Inc("hits")
	c.Inc("hits")
	c.Add("hits", 2)
	c.Inc("hits", "status", "cache_hit")
	out := c.RenderPrometheus()
	if !strings.Contains(out, "# TYPE hits counter\nhits 4\n") {
		t.Fatalf("unlabeled counter: %q", out)
	}
	if !strings.Contains(out, `hits{status="cache_hit"} 1`) {
		t.Fatalf("labeled counter: %q", out)
	}
}

func TestHistogramBucketsSumCount(t *testing.T) {
	c := NewCollector()
	for _, v := range []float64{0.001, 0.02, 0.3, 2, 40} {
		c.Observe("query_duration_seconds", v)
	}
	out := c.RenderPrometheus()
	for _, want := range []string{
		`query_duration_seconds_bucket{le="0.005"} 1`,
		`query_duration_seconds_bucket{le="0.05"} 2`,
		`query_duration_seconds_bucket{le="le=+Inf"`, // must NOT appear (guard against the withLE double prefix)
	} {
		present := strings.Contains(out, want)
		if strings.HasPrefix(want, "query_duration_seconds_bucket{le=\"le=") {
			if present {
				t.Fatalf("malformed le label: %q", out)
			}
			continue
		}
		if !present {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if !strings.Contains(out, `query_duration_seconds_count 5`) || !strings.Contains(out, `query_duration_seconds_sum 42.321`) {
		t.Fatalf("sum/count wrong:\n%s", out)
	}
}

func TestLabelValuesAreEscaped(t *testing.T) {
	c := NewCollector()
	c.Inc("events", "reason", `says "hi"\n`)
	out := c.RenderPrometheus()
	if !strings.Contains(out, `reason="says \"hi\"\\n"`) {
		t.Fatalf("escape: %q", out)
	}
}

func TestOutputIsDeterministic(t *testing.T) {
	c := NewCollector()
	for i := 0; i < 5; i++ {
		c.Inc("b", "z", "1", "a", "2")
		c.Inc("a")
		c.Observe("d", 0.5, "m", "x")
	}
	first := c.RenderPrometheus()
	second := c.RenderPrometheus()
	if first != second {
		t.Fatal("rendering must be deterministic")
	}
	// Metric names sort; the a-counter line precedes the b-counter line.
	if strings.Index(first, `a `) > strings.Index(first, `b{`) {
		t.Fatalf("names unsorted:\n%s", first)
	}
}

func TestConcurrentUseIsSafe(t *testing.T) {
	c := NewCollector()
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				c.Inc("c", "worker", strings.Repeat("w", 1))
				c.Observe("h", float64(j%12)/10)
			}
		}(i)
	}
	wg.Wait()
	if !strings.Contains(c.RenderPrometheus(), `c{worker="w"} 1600`) {
		t.Fatalf("lost increments:\n%s", c.RenderPrometheus())
	}
}

func TestOneTypeHeaderPerFamily(t *testing.T) {
	// A Prometheus family is declared once; per-sample TYPE lines are
	// invalid exposition format and broke family grouping (regression).
	c := NewCollector()
	for i := 0; i < 3; i++ {
		c.Inc("http_requests_total", "route", "/a", "status", "200")
		c.Inc("http_requests_total", "route", "/b", "status", "200")
		c.Observe("latency", 0.01, "route", "/a")
	}
	out := c.RenderPrometheus()
	if got := strings.Count(out, "# TYPE http_requests_total counter"); got != 1 {
		t.Fatalf("counter family declared %d times:\n%s", got, out)
	}
	if got := strings.Count(out, "# TYPE latency histogram"); got != 1 {
		t.Fatalf("histogram family declared %d times:\n%s", got, out)
	}
	// Samples of the same family stay adjacent under the single header.
	first := strings.Index(out, `http_requests_total{`)
	last := strings.LastIndex(out, `http_requests_total{`)
	between := out[first:last]
	if strings.Contains(between, "# TYPE") {
		t.Fatalf("a family's samples must not be split by another header:\n%s", out)
	}
}

func TestHistogramSeriesStaySeparate(t *testing.T) {
	// Two label sets of one family are two series: buckets, sum and count
	// are per series. A regression merged them (count 3+1 became 4 under
	// one label set) — that was wrong exposition semantics.
	c := NewCollector()
	for i := 0; i < 3; i++ {
		c.Observe("latency", 0.01, "route", "/a")
	}
	c.Observe("latency", 0.02, "route", "/b")
	out := c.RenderPrometheus()
	if !strings.Contains(out, `latency_count{route="/a"} 3`) {
		t.Fatalf("series /a count:\n%s", out)
	}
	if !strings.Contains(out, `latency_count{route="/b"} 1`) {
		t.Fatalf("series /b count:\n%s", out)
	}
	if !strings.Contains(out, `latency_bucket{le="+Inf",route="/a"} 3`) {
		t.Fatalf("series /a buckets:\n%s", out)
	}
}
