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
