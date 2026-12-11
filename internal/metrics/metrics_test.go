package metrics

import (
	"bytes"
	"strings"
	"testing"
)

func TestWritePrometheusCountersAndHistogram(t *testing.T) {
	r := New()
	r.Inc("tool_calls_total", map[string]string{"tool": "bash.run", "status": "succeeded"})
	r.Inc("tool_calls_total", map[string]string{"tool": "bash.run", "status": "succeeded"})
	r.ObserveSeconds("agent_run_seconds", 3.5, map[string]string{"role": "worker", "status": "done"})
	var buf bytes.Buffer
	r.WritePrometheus(&buf)
	out := buf.String()
	for _, want := range []string{
		`tool_calls_total{status="succeeded",tool="bash.run"} 2`,
		`agent_run_seconds_bucket{le="5",role="worker",status="done"} 1`,
		`agent_run_seconds_count{role="worker",status="done"} 1`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in\n%s", want, out)
		}
	}
}
