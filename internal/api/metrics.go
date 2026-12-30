package api

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// metrics holds what GET /metrics reports. The labels are the route pattern, not the path, so
// their number is fixed by the code and cannot grow with what clients send.
type metrics struct {
	mu   sync.Mutex
	reqs map[metricKey]metricVal
}

type metricKey struct {
	route  string
	status int
}

type metricVal struct {
	n    int64
	secs float64
}

func (m *metrics) observe(route string, status int, d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.reqs == nil {
		m.reqs = map[metricKey]metricVal{}
	}
	k := metricKey{route, status}
	v := m.reqs[k]
	m.reqs[k] = metricVal{v.n + 1, v.secs + d.Seconds()}
}

// measure counts every request that reaches a route, whatever the guard answers.
func (s *Server) measure(route string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := s.now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		h(sw, r)
		s.metrics.observe(route, sw.status, s.now().Sub(start))
	}
}

var metricJobStates = []string{"created", "pending", "running", "success", "failed", "canceled", "skipped", "manual"}

// scrape writes the Prometheus text format. Admin only in service mode, like any unlisted route.
func (s *Server) scrape(w http.ResponseWriter, _ *http.Request) {
	var b strings.Builder
	s.metrics.mu.Lock()
	keys := make([]metricKey, 0, len(s.metrics.reqs))
	for k := range s.metrics.reqs {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b metricKey) int {
		return strings.Compare(fmt.Sprint(a.route, a.status), fmt.Sprint(b.route, b.status))
	})
	b.WriteString("# TYPE gitlabanak_http_requests_total counter\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "gitlabanak_http_requests_total{route=%q,status=\"%d\"} %d\n", k.route, k.status, s.metrics.reqs[k].n)
	}
	b.WriteString("# TYPE gitlabanak_http_request_seconds summary\n")
	for _, k := range keys {
		v := s.metrics.reqs[k]
		fmt.Fprintf(&b, "gitlabanak_http_request_seconds_sum{route=%q,status=\"%d\"} %g\n", k.route, k.status, v.secs)
		fmt.Fprintf(&b, "gitlabanak_http_request_seconds_count{route=%q,status=\"%d\"} %d\n", k.route, k.status, v.n)
	}
	s.metrics.mu.Unlock()

	fmt.Fprintf(&b, "# TYPE gitlabanak_rate_limited_total counter\ngitlabanak_rate_limited_total %d\n", s.limited.Load())

	count := map[string]int{}
	s.runMu.Lock()
	for _, ref := range s.jobIndex {
		count[ref.job.Status]++
	}
	s.runMu.Unlock()
	b.WriteString("# TYPE gitlabanak_jobs gauge\n")
	for _, st := range metricJobStates {
		fmt.Fprintf(&b, "gitlabanak_jobs{status=%q} %d\n", st, count[st])
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	_, _ = w.Write([]byte(b.String()))
}
