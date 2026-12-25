package core

import (
	"encoding/json"
	"testing"
	"time"
)

func TestPortCallsRemainSeparate(t *testing.T) {
	e := Engine{State: NewState("port"), Config: Burlington()}
	now := time.Date(2026, 7, 1, 15, 0, 0, 0, time.UTC)
	in := Input{At: now, Origin: Origin{Source: "hopa"}, Calls: []PortCall{{ID: "MAPLE", Name: "Maple", Status: "expected", ETA: now.Add(time.Hour)}}}
	_, events := e.Apply(in)
	if len(events) != 1 || events[0].Type != "port_call.expected" {
		t.Fatal(events)
	}
	in.Calls[0].ETA = now.Add(2 * time.Hour)
	if _, ev := e.Apply(in); len(ev) != 1 || ev[0].Type != "port_call.updated" {
		t.Fatal(ev)
	}
	for i, id := range []string{"999000001", "999000002"} {
		e.Apply(Input{At: now, Position: &Position{Vessel: Vessel{MMSI: id, Name: " MAPLE "}, Lat: 43.3, Lon: -79.8, At: now}})
		if (e.Calls["MAPLE"].MMSI == id) != (i == 0) {
			t.Fatal("ambiguous vessel match")
		}
	}
	if len(e.Predictions)+len(e.Crossings) != 0 {
		t.Fatal("port ETA alone created a crossing")
	}
}

func TestSeasonAndConfidence(t *testing.T) {
	cfg := Burlington()
	for _, tc := range []struct {
		month time.Month
		kind  int
		pass  bool
		want  string
	}{
		{time.January, 70, false, ""}, {time.July, 0, false, ""}, {time.July, 36, true, ""},
		{time.July, 37, false, "possible"}, {time.July, 81, false, "likely"},
	} {
		e := Engine{State: NewState("test"), Config: cfg}
		eta := time.Date(2026, tc.month, 8, 13, 14, 0, 0, time.UTC)
		e.Now = eta.Add(-time.Minute)
		e.Tracks["1"] = &Track{Latest: Position{Vessel: Vessel{Type: tc.kind, PassUnder: tc.pass}}}
		p, ok := e.window(Crossing{MMSI: "1", ETA: eta})
		if ok != (tc.want != "") || p.Confidence != tc.want {
			t.Errorf("%+v: %+v", tc, p)
		}
		if tc.want == "possible" && p.Start.Minute() != 30 {
			t.Error(p)
		}
	}
}

func TestRoadRestartDoesNotReannounce(t *testing.T) {
	e := Engine{State: NewState("test"), Config: Burlington()}
	in := Input{Origin: Origin{Source: "road"}, Roads: []Road{{ID: "2", Geometry: json.RawMessage(`{"type":"Point","coordinates":[-79.8,43.3]}`)}}}
	e.Apply(in)
	in.Roads[0].Geometry = json.RawMessage(`{"coordinates": [-79.8, 43.3], "type": "Point"}`)
	if _, ev := e.Apply(in); len(ev) != 0 {
		t.Fatal(ev)
	}
}

func TestGapAndGate(t *testing.T) {
	at := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		gap    time.Duration
		offset float64
		want   int
	}{
		{289 * time.Second, 0, 1}, {7 * time.Minute, 0, 0}, {289 * time.Second, 0.005, 0}, {time.Second, 0, 0},
	} {
		e := Engine{State: NewState("gate"), Config: Burlington()}
		for i, p := range []Position{{Lat: 43.30163, Lon: -79.79042}, {Lat: 43.2957, Lon: -79.80213}} {
			p.MMSI = "999000001"
			p.Lat += tc.offset
			p.At = at.Add(time.Duration(i) * tc.gap)
			e.Apply(Input{At: p.At, Position: &p})
		}
		if len(e.Crossings) != tc.want {
			t.Errorf("%+v: %v", tc, e.Crossings)
		}
	}
}
