package ports

// Telemetry is the metrics sink for counters and value observations
// (durations, sizes). Labels are flat key/value pairs; implementations
// decide their own cardinality rules. Call sites treat a nil Telemetry as
// "not instrumented" and skip the call — instrumentation must never be able
// to break a request.
type Telemetry interface {
	// Inc adds one to the counter identified by name + labels.
	Inc(name string, labels ...string)
	// Observe records one value of a distribution identified by name + labels.
	Observe(name string, value float64, labels ...string)
}
