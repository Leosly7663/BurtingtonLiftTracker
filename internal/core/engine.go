package core

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"time"
)

// Apply advances a monotonic clock, even on a heartbeat with no observations.
// Returned positions are eligible for history. Only fresh fixes drive movement.
func (e *Engine) Apply(in Input) (*Position, []Event) {
	e.pending = nil
	if in.At.After(e.Now) {
		e.Now = in.At.UTC()
	}
	if in.Source != "" {
		e.Feeds[in.Source] = e.Now
	}
	for _, id := range Keys(e.Tracks) {
		t := e.Tracks[id]
		if t.Active != "" && e.Now.Sub(t.Latest.At) > e.Config.MaxGap {
			e.end(t, "cancelled", e.Now, "signal expired")
		}
	}
	var saved *Position
	if in.Static != nil && ValidID(in.Static.MMSI) {
		v := *in.Static
		old := e.Static[v.MMSI]
		old.MMSI = v.MMSI
		old.Merge(v)
		e.Static[v.MMSI] = old
		if t := e.Tracks[v.MMSI]; t != nil {
			t.Latest.Merge(v)
		}
		e.match()
	}
	if in.Position != nil {
		p := *in.Position
		if p.Source == "" {
			p.Origin = in.Origin
		}
		if p.Normalize() && e.Config.Region.Contains(p.Lat, p.Lon) && !p.At.After(e.Now.Add(30*time.Second)) {
			saved = e.observe(p)
		}
	}
	if in.Calls != nil {
		e.port(in)
	}
	e.roads(in)
	e.predict()
	return saved, e.pending
}

// Project to a local tangent plane in metres, positive toward Lake Ontario.
func (c Config) Project(lat, lon float64) (along, across float64) {
	theta := c.Bearing * math.Pi / 180
	x := (lon - c.Lon) * 111195 * math.Cos(c.Lat*math.Pi/180)
	y := (lat - c.Lat) * 111195
	return x*math.Sin(theta) + y*math.Cos(theta), x*math.Cos(theta) - y*math.Sin(theta)
}
func (e *Engine) observe(p Position) *Position {
	t := e.Tracks[p.MMSI]
	if t == nil {
		t = &Track{}
		e.Tracks[p.MMSI] = t
		v := e.Static[p.MMSI]
		v.MMSI = p.MMSI
		v.Merge(p.Vessel)
		p.Vessel = v
		e.emit(p.Origin, "vessel.discovered", p.MMSI, "observed", p)
	} else {
		if p.At.Equal(t.Latest.At) {
			return nil
		}
		if p.At.Before(t.Latest.At) {
			return &p
		}
		v := t.Latest.Vessel
		v.Merge(p.Vessel)
		p.Vessel = v
	}
	prev := t.Latest
	t.Latest = p
	if p.At.Sub(prev.At) > e.Config.MaxGap || e.Now.Sub(p.At) > e.Config.MaxGap {
		t.Recent = nil
	}
	if e.Now.Sub(p.At) > e.Config.MaxGap {
		if p.Name != prev.Name {
			e.match()
		}
		return &p
	}
	if len(t.Recent) > 0 {
		a, b := e.Config.Project(prev.Lat, prev.Lon)
		x, y := e.Config.Project(p.Lat, p.Lon)
		elapsed := p.At.Sub(prev.At)
		speed := math.Hypot(x-a, y-b) / elapsed.Seconds()
		if speed > 25 {
			// Do not let an implausible jump create a passage or move the live fix.
			t.Latest = prev
			return nil
		}
		if p.Name != prev.Name {
			e.match()
		}
		if (a > 0 && x <= 0 || a < 0 && x >= 0) && math.Abs(b+(y-b)*a/(a-x)) <= 60 &&
			math.Abs(a-x) >= 3 && p.At.Sub(t.LastPass) > e.Config.MaxGap {
			// Use the same resolution as the ETA and slot clock. A fractional
			// projection error at exactly :00 or :30 must not cancel a lift.
			at := prev.At.Add(time.Duration(float64(elapsed) * a / (a - x))).Round(time.Second)
			if t.Active == "" {
				e.begin(t, a, at, false)
			}
			e.end(t, "completed", at, "track intersected canal gate")
			t.LastPass = at
			t.Recent = []Position{p}
			return &p
		}
		if t.Active != "" && (math.Abs(x) > math.Abs(a)+30 || !corridor(x, y)) {
			e.end(t, "cancelled", p.At, "left approach")
		}
	} else if p.Name != prev.Name {
		e.match()
	}
	t.Recent = append(t.Recent, p)
	if len(t.Recent) > 3 {
		t.Recent = t.Recent[1:]
	}
	if len(t.Recent) < 3 || e.Now.Sub(p.At) > e.Config.MaxGap {
		return &p
	}
	first, mid := t.Recent[0], t.Recent[1]
	a, b := e.Config.Project(first.Lat, first.Lon)
	m, n := e.Config.Project(mid.Lat, mid.Lon)
	x, y := e.Config.Project(p.Lat, p.Lon)
	closing := (math.Abs(a) - math.Abs(x)) / p.At.Sub(first.At).Seconds()
	if a*x > 0 && m*x > 0 && math.Abs(a) > math.Abs(m) && math.Abs(m) > math.Abs(x) &&
		closing >= 0.5 && corridor(a, b) && corridor(m, n) && corridor(x, y) {
		eta := p.At.Add(time.Duration(math.Abs(x) / closing * float64(time.Second))).Round(time.Second)
		if eta.After(e.Now) && eta.Sub(e.Now) <= e.Config.Horizon {
			if t.Active == "" {
				e.begin(t, x, eta, true)
			} else {
				c := e.Crossings[t.Active]
				c.ETA = eta
				c.Origin = p.Origin
				e.Crossings[c.ID] = c
			}
			return &p
		}
	}
	if t.Active != "" && p.At.After(e.Crossings[t.Active].ETA.Add(e.Config.MaxGap)) {
		e.end(t, "cancelled", p.At, "no sustained approach")
	}
	return &p
}
func corridor(x, y float64) bool { return math.Abs(y) <= 60+math.Abs(x)*0.25 }

func (e *Engine) begin(t *Track, x float64, eta time.Time, announce bool) {
	p := t.Latest
	dir := "inbound"
	if x < 0 {
		dir = "outbound"
	}
	id := fmt.Sprintf("%s-%d", p.MMSI, p.At.UnixNano())
	c := Crossing{Origin: p.Origin, ID: id, MMSI: p.MMSI, Direction: dir, Status: "predicted", ETA: eta, InitialETA: eta, Started: p.At}
	t.Active = id
	e.Crossings[id] = c
	if announce {
		e.emit(c.Origin, "crossing.predicted", id, "likely", c)
	}
}
func (e *Engine) end(t *Track, status string, at time.Time, reason string) {
	c := e.Crossings[t.Active]
	c.Status = status
	c.Ended = &at
	e.Crossings[c.ID] = c
	e.emit(c.Origin, "crossing."+status, c.ID, "inferred", struct {
		Crossing
		Reason string `json:"reason"`
	}{c, reason})
	t.Active = ""
}

func normalized(s string) string { return strings.ToUpper(strings.Join(strings.Fields(s), " ")) }

func (e *Engine) match() {
	names := map[string]string{}
	for id, t := range e.Tracks {
		k := normalized(t.Latest.Name)
		if k == "" {
			continue
		}
		if _, ok := names[k]; ok {
			names[k] = ""
		} else {
			names[k] = id
		}
	}
	for id, c := range e.Calls {
		c.MMSI = names[normalized(c.Name)]
		e.Calls[id] = c
	}
}
func (e *Engine) port(in Input) {
	next := map[string]PortCall{}
	for _, c := range in.Calls {
		c.Origin = in.Origin
		next[c.ID] = c
	}
	previous := e.Calls
	e.Calls = next
	e.match()
	for _, id := range Keys(e.Calls) {
		c := e.Calls[id]
		old, ok := previous[id]
		if !ok && c.Status == "expected" {
			e.emit(c.Origin, "port_call.expected", id, "scheduled", c)
		} else if ok && old != c {
			e.emit(c.Origin, "port_call.updated", id, "scheduled", c)
		}
	}
	for _, id := range Keys(previous) {
		if _, ok := next[id]; !ok && previous[id].Status == "expected" {
			c := previous[id]
			c.Status = "no_longer_listed"
			e.emit(c.Origin, "port_call.updated", id, "scheduled", c)
		}
	}
}
func (e *Engine) roads(in Input) {
	seen := map[string]bool{}
	for _, r := range in.Roads {
		if r.End != nil && !r.End.After(e.Now) {
			continue
		}
		r.Origin = in.Origin
		k := r.Source + ":" + r.ID
		seen[k] = true
		if !sameRoad(e.Roads[k], r) {
			e.Roads[k] = r
			e.emit(r.Origin, "road.incident.changed", k, "reported", r)
		}
	}
	for _, k := range Keys(e.Roads) {
		r := e.Roads[k]
		if (r.End != nil && !r.End.After(e.Now)) || (in.Roads != nil && r.Source == in.Source && !seen[k]) {
			delete(e.Roads, k)
			r.Status = "cleared"
			e.emit(r.Origin, "road.incident.changed", k, "reported", r)
		}
	}
}

func sameRoad(a, b Road) bool {
	// Postgres JSONB may change key order and whitespace on checkpoint restore.
	left, right := a.Geometry, b.Geometry
	a.Geometry, b.Geometry = nil, nil
	if !reflect.DeepEqual(a, b) {
		return false
	}
	if string(left) == string(right) {
		return true
	}
	var av, bv any
	return json.Unmarshal(left, &av) == nil && json.Unmarshal(right, &bv) == nil && reflect.DeepEqual(av, bv)
}
