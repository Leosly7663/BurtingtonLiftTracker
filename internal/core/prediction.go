package core

import (
	"cmp"
	"slices"
	"time"
)

func (e *Engine) window(c Crossing) (Prediction, bool) {
	v := e.Tracks[c.MMSI].Latest
	local := c.ETA.In(Toronto)
	date := int(local.Month())*100 + local.Day()
	if date < e.Config.SeasonStart || date > e.Config.SeasonEnd || v.PassUnder || c.Status == "cancelled" {
		return Prediction{}, false
	}
	p := Prediction{ID: c.ID, Crossings: []string{c.ID}, Sources: []Origin{c.Origin}}
	switch {
	case v.Type >= 60 && v.Type <= 89:
		p.Confidence = "likely"
		p.Start = c.ETA.Add(-e.Config.Lead)
		p.EarliestEnd = p.Start.Add(30 * time.Minute)
		p.LatestEnd = p.Start.Add(time.Hour)
	case v.Type == 36 || v.Type == 37:
		p.Confidence = "possible"
		slot := local.Truncate(30 * time.Minute)
		if slot.Before(local) {
			slot = slot.Add(30 * time.Minute)
		}
		p.Start = slot.UTC()
		p.EarliestEnd = p.Start.Add(5 * time.Minute)
		p.LatestEnd = p.Start.Add(10 * time.Minute)
	default:
		return Prediction{}, false
	}
	return p, p.LatestEnd.After(e.Now)
}

// Reconcile by crossing membership. A second ship joining an existing window
// revises that forecast without issuing a second alert for the same lift.
func (e *Engine) predict() {
	var windows []Prediction
	for _, id := range Keys(e.Tracks) {
		t := e.Tracks[id]
		if t.Active != "" {
			if w, ok := e.window(e.Crossings[t.Active]); ok {
				windows = append(windows, w)
			}
		}
	}
	// A commercial ship passing the gate does not mean the bridge has lowered.
	for _, key := range Keys(e.Predictions) {
		old := e.Predictions[key]
		for _, id := range old.Crossings {
			c := e.Crossings[id]
			if c.Status == "completed" && !c.Ended.Before(old.Start) {
				if w, ok := e.window(c); ok {
					windows = append(windows, w)
				}
			}
		}
	}
	// A possible recreational slot between two commercial estimates must
	// not prevent their overlapping disruption windows from merging.
	slices.SortStableFunc(windows, func(a, b Prediction) int {
		if k := cmp.Compare(a.Confidence, b.Confidence); k != 0 {
			return k
		}
		return a.Start.Compare(b.Start)
	})
	var groups []Prediction
	for _, w := range windows {
		i := len(groups) - 1
		if i < 0 || w.Start.After(groups[i].LatestEnd) || w.Confidence != groups[i].Confidence {
			groups = append(groups, w)
			continue
		}
		p := &groups[i]
		p.Crossings = append(p.Crossings, w.ID)
		if w.EarliestEnd.After(p.EarliestEnd) {
			p.EarliestEnd = w.EarliestEnd
		}
		if w.LatestEnd.After(p.LatestEnd) {
			p.LatestEnd = w.LatestEnd
		}
		if !slices.Contains(p.Sources, w.Sources[0]) {
			p.Sources = append(p.Sources, w.Sources[0])
		}
	}
	next := map[string]Prediction{}
	for _, p := range groups {
		slices.Sort(p.Crossings)
		var prior Prediction
		for _, key := range Keys(e.Predictions) {
			old := e.Predictions[key]
			if _, used := next[key]; used {
				continue
			}
			// If a convoy splits, reserve its original ID for the group
			// still containing that crossing.
			if slices.Contains(old.Crossings, key) && !slices.Contains(p.Crossings, key) && slices.ContainsFunc(windows, func(w Prediction) bool { return w.ID == key }) {
				continue
			}
			if slices.ContainsFunc(old.Crossings, func(id string) bool { return slices.Contains(p.Crossings, id) }) {
				prior = old
				p.ID = key
				break
			}
		}
		kind := "bridge.lift.predicted"
		if p.Confidence == "possible" {
			kind = "bridge.lift.possible"
		}
		if prior.ID != "" {
			if slices.Equal(prior.Crossings, p.Crossings) && prior.Confidence == p.Confidence &&
				prior.Start.Sub(p.Start).Abs() < 2*time.Minute && prior.LatestEnd.Sub(p.LatestEnd).Abs() < 2*time.Minute {
				next[p.ID] = prior
				continue
			}
			kind = "bridge.prediction.updated"
		}
		next[p.ID] = p
		e.emit(p.Sources[0], kind, p.ID, p.Confidence, p)
	}
	for _, id := range Keys(e.Predictions) {
		p := e.Predictions[id]
		if _, ok := next[id]; !ok && p.LatestEnd.After(e.Now) {
			e.emit(p.Sources[0], "bridge.prediction.cancelled", id, "inferred", p)
		}
	}
	e.Predictions = next
}
