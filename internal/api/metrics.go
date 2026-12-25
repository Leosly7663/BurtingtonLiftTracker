package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
)

type counter struct {
	Requests int64   `json:"requests"`
	Errors   int64   `json:"errors"`
	Seconds  float64 `json:"duration_seconds"`
}

type routeStats struct {
	Route string `json:"route"`
	counter
}

type minuteStats struct {
	Minute int64 `json:"minute"`
	counter
}

type metrics struct {
	started time.Time
	sockets atomic.Int64
	mu      sync.Mutex
	routes  map[string]counter
	minutes [30]minuteStats
}

func newMetrics() *metrics {
	return &metrics{started: time.Now(), routes: make(map[string]counter)}
}

func (s *counter) add(seconds float64, status int) {
	s.Requests++
	s.Seconds += seconds
	if status >= http.StatusBadRequest {
		s.Errors++
	}
}

func (m *metrics) observe(c *gin.Context) {
	// Use registered patterns only. Never put run IDs, MMSIs or query
	// parameters in metrics. A WebSocket lifetime isn't an HTTP latency.
	route := c.FullPath()
	if route == "" || route == "/metrics" || route == "/v1/metrics" || route == "/v1/ws" {
		c.Next()
		return
	}
	start := time.Now()
	c.Next()
	now := time.Now()
	duration, status := now.Sub(start), c.Writer.Status()
	if status >= 500 || duration >= time.Second {
		slog.Warn("API request", "route", route, "status", status, "duration_ms", duration.Milliseconds())
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.routes[route]
	r.add(duration.Seconds(), status)
	m.routes[route] = r
	minute := now.Unix() / 60
	b := &m.minutes[minute%int64(len(m.minutes))]
	if b.Minute != minute {
		*b = minuteStats{Minute: minute}
	}
	b.add(duration.Seconds(), status)
}

func (m *metrics) snapshot() ([]routeStats, []minuteStats) {
	m.mu.Lock()
	defer m.mu.Unlock()
	routes := make([]routeStats, 0, len(m.routes))
	for path, c := range m.routes {
		routes = append(routes, routeStats{path, c})
	}
	sort.Slice(routes, func(i, j int) bool { return routes[i].Route < routes[j].Route })
	now := time.Now().Unix() / 60
	recent := make([]minuteStats, len(m.minutes))
	for i := range recent {
		n := now - int64(len(recent)-1-i)
		bucket := m.minutes[n%int64(len(recent))]
		if bucket.Minute != n {
			bucket = minuteStats{Minute: n}
		}
		recent[i] = bucket
	}
	return routes, recent
}

func (m *metrics) json(c *gin.Context) {
	routes, minutes := m.snapshot()
	c.JSON(http.StatusOK, gin.H{
		"uptime_seconds": int64(time.Since(m.started).Seconds()),
		"websockets":     m.sockets.Load(),
		"routes":         routes,
		"minutes":        minutes,
	})
}

func (m *metrics) prometheus(c *gin.Context) {
	routes, _ := m.snapshot()
	c.Header("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w := c.Writer
	fmt.Fprintln(w, "# HELP tracker_websockets Currently open event streams.")
	fmt.Fprintf(w, "# TYPE tracker_websockets gauge\ntracker_websockets %d\n", m.sockets.Load())
	fmt.Fprintln(w, "# HELP tracker_start_time_seconds API start time in seconds since the Unix epoch.")
	fmt.Fprintf(w, "# TYPE tracker_start_time_seconds gauge\ntracker_start_time_seconds %d\n", m.started.Unix())
	for _, metric := range []struct {
		name, help string
		value      func(counter) any
	}{
		{"requests_total", "Completed REST requests by route.", func(c counter) any { return c.Requests }},
		{"errors_total", "REST requests returning HTTP 4xx or 5xx by route.", func(c counter) any { return c.Errors }},
		{"duration_seconds_total", "Total REST request duration in seconds by route.", func(c counter) any { return c.Seconds }},
	} {
		fmt.Fprintf(w, "# HELP tracker_http_%s %s\n", metric.name, metric.help)
		fmt.Fprintf(w, "# TYPE tracker_http_%s counter\n", metric.name)
		for _, r := range routes {
			fmt.Fprintf(w, "tracker_http_%s{route=%q} %v\n", metric.name, r.Route, metric.value(r.counter))
		}
	}
}
