package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Leosly7663/BurtingtonLiftTracker/internal/core"
	"github.com/Leosly7663/BurtingtonLiftTracker/internal/storage"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
)

func TestPostGISAndAPI(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to exercise PostGIS")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := storage.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sql, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer sql.Close(ctx)
	run := fmt.Sprintf("test-%d", time.Now().UnixNano())
	cp, err := db.Start(ctx, run, "live")
	if err != nil {
		t.Fatal(err)
	}
	defer sql.Exec(ctx, "DELETE FROM tracker_runs WHERE id=$1", run)
	e := core.Engine{State: cp.State, Config: core.Burlington()}
	server := httptest.NewServer(New(db))
	defer server.Close()
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/v1/ws?run_id="+run, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	now := time.Now().Truncate(time.Second).UTC()
	p := core.Position{Vessel: core.Vessel{MMSI: "999999991"}, Origin: core.Origin{Source: "fixture"}, Lat: 43.301, Lon: -79.795, At: now}
	_, events := e.Apply(core.Input{At: now, Position: &p})
	batch := storage.Batch{Fixes: []core.Position{p, p}, Events: events}
	if err := db.Commit(ctx, e.State, 0, batch); err != nil {
		t.Fatal(err)
	}
	ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	var pushed core.Event
	if err := ws.ReadJSON(&pushed); err != nil || pushed.Cursor != 1 || pushed.ID != run+":1" {
		t.Fatalf("websocket: %+v %v", pushed, err)
	}
	var x float64
	if err := sql.QueryRow(ctx, "SELECT ST_X(point) FROM positions WHERE run_id=$1", run).Scan(&x); err != nil || x != p.Lon {
		t.Fatalf("longitude %v %v", x, err)
	}
	if err := db.Commit(ctx, e.State, 0, batch); err == nil {
		t.Fatal("accepted stale writer")
	}
	// The duplicate event must roll back the entire transaction, including a new fix.
	p.At = now.Add(time.Minute)
	batch.Fixes = []core.Position{p}
	if err := db.Commit(ctx, e.State, 1, batch); err == nil {
		t.Fatal("expected duplicate event error")
	}
	cp, err = db.Start(ctx, run, "live")
	if err != nil || cp.Revision != 1 || cp.State.Cursor != 1 || len(cp.State.Tracks) != 1 {
		t.Fatalf("bad resume: %+v %v", cp, err)
	}
	get := func(path string, status int) map[string]any {
		t.Helper()
		res, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var body map[string]any
		if err := json.NewDecoder(res.Body).Decode(&body); err != nil || res.StatusCode != status {
			t.Fatalf("%s: %v %+v %v", path, res.StatusCode, body, err)
		}
		return body
	}
	for _, path := range []string{"vessels", "vessels/999999991/positions", "events"} {
		body := get("/v1/"+path+"?run_id="+run, 200)
		if len(body["items"].([]any)) != 1 {
			t.Errorf("%s: %v", path, body)
		}
	}
	for _, path := range []string{"crossings", "port-calls", "bridge/predictions", "roads"} {
		get("/v1/"+path+"?run_id="+run, 200)
	}
	get("/health?run_id="+run, 200)
	get("/v1/events?after=-1", 400)
	get("/v1/vessels/bad/positions", 400)
	get("/v1/vessels?run_id="+run+"-absent", 404)
	for _, path := range []string{"/v1/events?run_id=" + run + "&after=1", "/v1/events?run_id=" + run + "-other"} {
		if len(get(path, 200)["items"].([]any)) != 0 {
			t.Errorf("unexpected events %s", path)
		}
	}
}
