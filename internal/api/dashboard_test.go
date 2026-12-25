package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Leosly7663/BurtingtonLiftTracker/internal/core"
	"github.com/Leosly7663/BurtingtonLiftTracker/internal/replay"
	"github.com/gorilla/websocket"
)

func TestDashboardRun(t *testing.T) {
	handler := New(replay.Demo())
	read := func(path string, dest any) {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), dest) != nil {
			t.Fatalf("%s returned %d %s", path, w.Code, w.Body)
		}
	}
	var runs []struct {
		ID   string `json:"run_id"`
		Mode string
	}
	read("/v1/runs", &runs)
	if len(runs) != 1 || runs[0].Mode != "demo" {
		t.Fatalf("expected a single demo run, got %+v", runs)
	}
	query := "?run_id=" + runs[0].ID
	var health struct{ Database string }
	read("/health", &health)
	if health.Database != "in-memory" {
		t.Fatalf("demo should not report database health: %+v", health)
	}
	var positions struct {
		Items  []core.Position
		Cursor int64
	}
	read("/v1/vessels"+query, &positions)
	if len(positions.Items) != 10 || positions.Cursor < 1 {
		t.Fatalf("incomplete demo, %d vessels and cursor %d", len(positions.Items), positions.Cursor)
	}
	var events struct{ Items []core.Event }
	read("/v1/events"+query+fmt.Sprintf("&after=%d", positions.Cursor-1), &events)
	if len(events.Items) != 1 || events.Items[0].Cursor != positions.Cursor {
		t.Fatalf("event cursor mismatch: %+v", events)
	}
	path := "/v1/vessels/" + positions.Items[0].MMSI + "/positions"
	read(path+query+"&limit=2", &positions)
	if len(positions.Items) != 2 || !positions.Items[0].At.Before(positions.Items[1].At) {
		t.Fatalf("invalid history %+v", positions)
	}
	read(path+"?run_id=other", &positions)
	if len(positions.Items) != 0 {
		t.Fatal("positions leaked to another run")
	}
	var forecasts struct {
		Items    []core.Prediction
		Position string `json:"bridge_position"`
	}
	read("/v1/bridge/predictions"+query, &forecasts)
	if len(forecasts.Items) != 1 || forecasts.Position != "unknown" {
		t.Fatalf("invalid demo forecast: %+v", forecasts)
	}
}

func TestHTTPMetrics(t *testing.T) {
	handler := New(replay.Demo())
	get := func(path string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != status {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	get("/v1/vessels/999000001/positions?run_id=harbour-day", 200)
	get("/v1/vessels/not-a-number/positions?run_id=other", 400)
	get("/v1/metrics", 200)
	var body struct {
		Routes  []routeStats
		Minutes []minuteStats
	}
	if err := json.Unmarshal([]byte(get("/v1/metrics", 200)), &body); err != nil {
		t.Fatal(err)
	}
	// Both in-memory requests can finish within one clock tick on Windows.
	if len(body.Routes) != 1 || body.Routes[0].Requests != 2 || body.Routes[0].Errors != 1 || body.Routes[0].Seconds < 0 {
		t.Fatalf("invalid route metrics: %+v", body.Routes)
	}
	requests := int64(0)
	for _, m := range body.Minutes {
		requests += m.Requests
	}
	if requests != 2 || len(body.Minutes) != 30 {
		t.Fatalf("invalid time series: %d requests in %d buckets", requests, len(body.Minutes))
	}
	prom := get("/metrics", 200)
	if !strings.Contains(prom, "tracker_http_errors_total{route=\"/v1/vessels/:mmsi/positions\"} 1") ||
		strings.Contains(prom, "999000001") || strings.Contains(prom, "harbour-day") {
		t.Fatalf("invalid prometheus output: %s", prom)
	}
}

func TestDemoSocketResume(t *testing.T) {
	server := httptest.NewServer(New(replay.Demo()))
	defer server.Close()
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/v1/ws?after=2"
	ws, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	var event core.Event
	if err := ws.ReadJSON(&event); err != nil || event.Cursor != 3 || event.Run != "harbour-day" {
		t.Fatalf("resume: %+v %v", event, err)
	}
	resp, err := http.Get(server.URL + "/v1/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var metrics struct{ WebSockets int }
	if err := json.NewDecoder(resp.Body).Decode(&metrics); err != nil || metrics.WebSockets != 1 {
		t.Fatalf("socket gauge: %+v %v", metrics, err)
	}
}
