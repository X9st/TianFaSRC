package metrics

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// Registry is a deliberately small metrics sink: counters and fixed-bucket
// histograms written in Prometheus text format. It exists so operators can see
// sandbox start cost, run outcomes, tool failure rates and drain activity
// without shipping a full client library into a single-binary service.
type Registry struct {
	mu       sync.RWMutex
	counters map[string]*counter
	histos   map[string]*histogram
}

type counter struct {
	labels map[string]string
	value  atomic.Int64
}

type histogram struct {
	labels  map[string]string
	buckets []float64
	counts  []atomic.Int64
	sum     atomic.Int64 // microseconds
	total   atomic.Int64
}

var Default = New()

func New() *Registry {
	return &Registry{counters: map[string]*counter{}, histos: map[string]*histogram{}}
}

func labelKey(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := ""
	for _, k := range keys {
		out += k + "=" + labels[k] + ";"
	}
	return out
}

func (r *Registry) Inc(name string, labels map[string]string) {
	r.mu.RLock()
	c, ok := r.counters[name+"/"+labelKey(labels)]
	r.mu.RUnlock()
	if !ok {
		r.mu.Lock()
		if c, ok = r.counters[name+"/"+labelKey(labels)]; !ok {
			c = &counter{labels: clone(labels)}
			r.counters[name+"/"+labelKey(labels)] = c
		}
		r.mu.Unlock()
	}
	c.value.Add(1)
}

var defaultBuckets = []float64{0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300, 600}

// ObserveSeconds records a duration histogram sample.
func (r *Registry) ObserveSeconds(name string, seconds float64, labels map[string]string) {
	key := name + "/" + labelKey(labels)
	r.mu.RLock()
	h, ok := r.histos[key]
	r.mu.RUnlock()
	if !ok {
		r.mu.Lock()
		if h, ok = r.histos[key]; !ok {
			h = &histogram{labels: clone(labels), buckets: defaultBuckets, counts: make([]atomic.Int64, len(defaultBuckets))}
			r.histos[key] = h
		}
		r.mu.Unlock()
	}
	for i, bound := range h.buckets {
		if seconds <= bound {
			h.counts[i].Add(1)
		}
	}
	h.sum.Add(int64(seconds * 1e6))
	h.total.Add(1)
}

func clone(labels map[string]string) map[string]string {
	out := make(map[string]string, len(labels))
	for k, v := range labels {
		out[k] = v
	}
	return out
}

func renderLabels(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := "{"
	for i, k := range keys {
		if i > 0 {
			out += ","
		}
		out += k + "=\"" + labelEscape(labels[k]) + "\""
	}
	return out + "}"
}

func labelEscape(value string) string {
	out := make([]rune, 0, len(value))
	for _, r := range value {
		switch r {
		case '\\', '"':
			out = append(out, '\\', r)
		case '\n':
			out = append(out, '\\', 'n')
		default:
			out = append(out, r)
		}
	}
	return string(out)
}

// WritePrometheus emits the current snapshot. It groups series by metric name so
// the output stays scrape-compatible.
func (r *Registry) WritePrometheus(w io.Writer) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	byName := map[string][]string{}
	for key, c := range r.counters {
		name := metricName(key)
		line := fmt.Sprintf("%s%s %d", name, renderLabels(c.labels), c.value.Load())
		byName[name] = append(byName[name], line)
	}
	for name, lines := range byName {
		fmt.Fprintf(w, "# TYPE %s counter\n", name)
		sort.Strings(lines)
		for _, line := range lines {
			fmt.Fprintln(w, line)
		}
	}
	hists := map[string][]*histogram{}
	for key, h := range r.histos {
		name := metricName(key)
		hists[name] = append(hists[name], h)
	}
	for name, items := range hists {
		fmt.Fprintf(w, "# TYPE %s histogram\n", name)
		for _, h := range items {
			cumulative := int64(0)
			for i, bound := range h.buckets {
				cumulative += h.counts[i].Load()
				fmt.Fprintf(w, "%s_bucket%s %d\n", name, renderLabels(withLabel(h.labels, "le", strconv.FormatFloat(bound, 'f', -1, 64))), cumulative)
			}
			fmt.Fprintf(w, "%s_bucket%s %d\n", name, renderLabels(withLabel(h.labels, "le", "+Inf")), h.total.Load())
			if h.total.Load() > 0 {
				fmt.Fprintf(w, "%s_sum%s %s\n", name, renderLabels(h.labels), strconv.FormatFloat(float64(h.sum.Load())/1e6, 'f', 6, 64))
			} else {
				fmt.Fprintf(w, "%s_sum%s 0\n", name, renderLabels(h.labels))
			}
			fmt.Fprintf(w, "%s_count%s %d\n", name, renderLabels(h.labels), h.total.Load())
		}
	}
	fmt.Fprintf(w, "# HELP tianfa_build_info Build marker.\n# TYPE tianfa_build_info gauge\ntianfa_build_info 1\n")
}

func metricName(key string) string {
	for i := len(key) - 1; i >= 0; i-- {
		if key[i] == '/' {
			return key[:i]
		}
	}
	return key
}

func withLabel(labels map[string]string, k, v string) map[string]string {
	out := clone(labels)
	out[k] = v
	return out
}

// Timing is a convenience for the common "observe on return" pattern.
func (r *Registry) Timing(name string, labels map[string]string) func() {
	start := time.Now()
	return func() { r.ObserveSeconds(name, time.Since(start).Seconds(), labels) }
}
