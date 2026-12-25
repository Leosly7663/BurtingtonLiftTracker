package replay

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Leosly7663/BurtingtonLiftTracker/internal/core"
)

func run(t *testing.T, s Scenario) (core.State, []core.Event) {
	t.Helper()
	e := core.Engine{State: core.NewState("test"), Config: core.Burlington()}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ch := make(chan core.Input, 16)
	done := make(chan error, 1)
	go func() { done <- s.Stream(ctx, 0, ch); close(ch) }()
	var events []core.Event
	for in := range ch {
		_, ev := e.Apply(in)
		events = append(events, ev...)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	return e.State, events
}

func TestHarbourDay(t *testing.T) {
	s := HarbourDay(1, core.Burlington())
	st, events := run(t, s)
	other, again := run(t, HarbourDay(1, core.Burlington()))
	if !reflect.DeepEqual(events, again) || !reflect.DeepEqual(st, other) {
		t.Fatal("not deterministic")
	}
	if st.Now.Sub(s.Inputs[0].At) != 12*time.Hour {
		t.Fatal("clock did not advance")
	}
	stats := s.Score(st)
	if stats.Missed != 0 || stats.FalsePositives != 0 || stats.Cancelled != 2 || stats.MeanErrorSeconds != 30 {
		t.Errorf("score: %+v", stats)
	}
	count := map[string]int{}
	merged, outbound, expired := false, false, false
	for i, ev := range events {
		if ev.Cursor != int64(i+1) {
			t.Fatalf("cursor %d", ev.Cursor)
		}
		count[ev.Type]++
		if p, ok := ev.Details.(core.Prediction); ok {
			if len(p.Crossings) == 2 {
				merged = true
			}
			for _, id := range p.Crossings {
				if strings.HasPrefix(id, "999000005") {
					t.Error("pass-under forecast")
				}
			}
			if p.Confidence == "possible" && p.Start.Minute()%30 != 0 {
				t.Error("off-slot forecast")
			}
		}
		if ev.Type == "crossing.completed" && st.Crossings[ev.Entity].Direction == "outbound" {
			outbound = true
		}
		if ev.Type == "crossing.cancelled" && strings.HasPrefix(ev.Entity, "999000007") {
			expired = true
		}
		if strings.HasPrefix(ev.Entity, "999000008") && ev.Type != "vessel.discovered" {
			t.Error("anchored false positive")
		}
	}
	if !merged || !outbound || !expired || count["bridge.prediction.updated"] < 2 || count["bridge.lift.possible"] != 1 || count["road.incident.changed"] != 2 ||
		count["crossing.predicted"] != 7 || count["bridge.lift.predicted"] != 4 || count["bridge.prediction.cancelled"] != 2 ||
		len(st.Predictions) != 0 || st.Calls["maple"].MMSI != "999000001" {
		t.Errorf("events %+v", count)
	}
	for _, c := range st.Crossings {
		if expected, ok := s.Truth[c.MMSI]; ok && (c.Ended == nil || c.Ended.Sub(expected).Abs() > time.Second) {
			t.Errorf("passage time %+v", c)
		}
	}
}

func TestSlotBoundaryAcrossSeeds(t *testing.T) {
	for _, seed := range []uint64{0, 2, 11, 42, 100, 7663} {
		state, events := run(t, HarbourDay(seed, core.Burlington()))
		for _, ev := range events {
			if ev.Type == "bridge.prediction.cancelled" && state.Crossings[ev.Entity].Status == "completed" {
				t.Errorf("seed %d: passage at scheduled slot cancelled forecast %+v", seed, ev)
			}
		}
	}
}

func TestHistory(t *testing.T) {
	for _, header := range []string{"MMSI,BaseDateTime,LAT,LON,VesselName,VesselType", "mmsi,base_date_time,latitude,longitude,vessel_name,vessel_type"} {
		s, err := CSV(strings.NewReader(header+"\n999999999,2026-07-04T01:00:03,43.3,-79.8,Foo,70\n999999999,2026-07-04T01:00:01,43.3,-79.7,Foo,70\n999999999,2026-07-04T01:00:02,40,-78,Foo,70"), core.Burlington().Region)
		if err != nil || len(s.Inputs) != 2 || s.Inputs[0].At.Second() != 1 || s.Inputs[0].Position.Type != 70 {
			t.Fatalf("CSV %+v, %v", s, err)
		}
	}
	track := `{"type":"Feature","properties":{"mmsi":999000123,"times":["2026-07-04T01:00:01Z","2026-07-04T01:01:00Z"],"sog":[1.0,null]},"geometry":{"type":"LineString","coordinates":[[-79.8,43.3],[-79.799,43.301]]}}`
	s, err := GeoJSON(strings.NewReader(track), core.Burlington().Region)
	if err != nil || len(s.Inputs) != 2 || s.Inputs[1].Position.SOG != nil || s.Inputs[0].Position.Lat != 43.3 {
		t.Fatalf("track %+v, %v", s, err)
	}
	if _, err = GeoJSON(strings.NewReader(strings.Replace(track, ",[-79.799,43.301]", "", 1)), core.Burlington().Region); err == nil {
		t.Error("accepted mismatched track")
	}
}

func TestLateAndRestart(t *testing.T) {
	e := core.Engine{State: core.NewState("early"), Config: core.Burlington()}
	at := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	p := core.Position{Vessel: core.Vessel{MMSI: "999000010"}, Lat: 43.304, Lon: -79.787, At: at}
	in := core.Input{Position: &p, At: at}
	if _, ev := e.Apply(in); len(ev) != 1 {
		t.Fatal(ev)
	}
	raw, err := json.Marshal(e.State)
	if err != nil {
		t.Fatal(err)
	}
	e.State = core.State{}
	if err := json.Unmarshal(raw, &e.State); err != nil {
		t.Fatal(err)
	}
	if fix, ev := e.Apply(in); fix != nil || len(ev) > 0 {
		t.Fatal("duplicate")
	}
	p.At = at.Add(-time.Minute)
	if fix, ev := e.Apply(in); fix == nil || len(ev) > 0 || !e.Tracks[p.MMSI].Latest.At.Equal(at) {
		t.Fatal("late fix")
	}
	p.Lat = 91
	if fix, _ := e.Apply(in); fix != nil {
		t.Fatal("bad latitude")
	}
}
