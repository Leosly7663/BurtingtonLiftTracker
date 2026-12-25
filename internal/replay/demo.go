package replay

import (
	"context"
	"math"
	"time"

	"github.com/Leosly7663/BurtingtonLiftTracker/internal/core"
	"github.com/Leosly7663/BurtingtonLiftTracker/internal/storage"
	"github.com/jackc/pgx/v5"
)

// DemoRun is immutable once built. No database, credentials or external
// traffic are involved, even when the environment has a DATABASE_URL.
type DemoRun struct {
	checkpoint storage.Checkpoint
	positions  []core.Position
	events     []core.Event
}

const demoID = "harbour-day"

// Demo stops HarbourDay during Oak's approach and adds a fresh set of
// synthetic AIS reports around the harbour so the map shows varied motion.
func Demo() *DemoRun {
	cfg := core.Burlington()
	s := HarbourDay(42, cfg)
	at := s.Inputs[0].At.Add(8*time.Hour + 46*time.Minute)
	src := core.Origin{Source: "simulation", Credit: "Synthetic Burlington scenario"}
	for _, v := range []struct {
		id, name                string
		kind                    int
		lat, lon, speed, course float64
	}{
		{"999000001", "Maple", 70, 43.285, -79.851, 6.4, 72},
		{"999000002", "Pine", 81, 43.285, -79.820, 0, 0},
		{"999000003", "Cedar", 70, 43.294, -79.820, 5.1, 111},
		{"999000004", "Finch", 36, 43.292, -79.769, 4.2, 35},
		{"999000005", "Lark", 37, 43.302, -79.747, 9.8, 143},
		{"999000006", "Aspen", 75, 43.278, -79.773, 8.6, 304},
		{"999000009", "Kingfisher", 52, 43.277, -79.838, 0, 0},
		{"999000010", "North Star", 70, 43.305, -79.781, 7.2, 54},
	} {
		for _, minutes := range []int{4, 0} {
			t := at.Add(-time.Duration(minutes) * time.Minute)
			d := v.speed * 0.514444 * float64(minutes*60)
			a := v.course * math.Pi / 180
			p := &core.Position{
				Vessel: core.Vessel{MMSI: v.id, Name: v.name, Type: v.kind},
				Lat:    v.lat - d*math.Cos(a)/111195, Lon: v.lon - d*math.Sin(a)/(111195*math.Cos(v.lat*math.Pi/180)),
				At: t, SOG: &v.speed, COG: &v.course,
			}
			s.Inputs = append(s.Inputs, core.Input{At: t, Origin: src, Position: p})
		}
	}
	s.Sort()
	demo := &DemoRun{}
	e := core.Engine{State: core.NewState(demoID), Config: cfg}
	for _, in := range s.Inputs {
		if in.At.After(at) {
			break
		}
		if p := in.Position; p != nil {
			switch p.MMSI {
			case "999000007":
				speed, course := 7.8, cfg.Bearing+180
				p.SOG, p.COG = &speed, &course
			case "999000008":
				speed := 0.0
				p.Name, p.SOG = "Willow", &speed
			}
		}
		fix, events := e.Apply(in)
		if fix != nil {
			demo.positions = append(demo.positions, *fix)
		}
		demo.events = append(demo.events, events...)
	}
	demo.checkpoint = storage.Checkpoint{Mode: "demo", State: e.State, Updated: at}
	return demo
}

func (d *DemoRun) Ping(context.Context) error { return nil }

func (d *DemoRun) DefaultRun() string { return demoID }

func (d *DemoRun) Runs(context.Context) ([]storage.Run, error) {
	return []storage.Run{{ID: demoID, Mode: "demo", Updated: d.checkpoint.Updated}}, nil
}

func (d *DemoRun) Load(_ context.Context, run string) (storage.Checkpoint, error) {
	if run != demoID {
		return storage.Checkpoint{}, pgx.ErrNoRows
	}
	return d.checkpoint, nil
}

func (d *DemoRun) Events(_ context.Context, run string, after int64, limit int) ([]core.Event, error) {
	if run != demoID || after >= int64(len(d.events)) {
		return []core.Event{}, nil
	}
	return d.events[after:min(len(d.events), int(after)+limit)], nil
}

func (d *DemoRun) Positions(_ context.Context, run, mmsi string, from, to time.Time, limit int) ([]core.Position, error) {
	items := []core.Position{}
	for _, p := range d.positions {
		if run == demoID && p.MMSI == mmsi && !p.At.Before(from) && p.At.Before(to) {
			items = append(items, p)
			if len(items) == limit {
				break
			}
		}
	}
	return items, nil
}
