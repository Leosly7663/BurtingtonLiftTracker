// Package replay produces exactly the same inputs as the network adapters.
package replay

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/Leosly7663/BurtingtonLiftTracker/internal/core"
)

type Scenario struct {
	Inputs []core.Input
	Truth  map[string]time.Time
}

func (s *Scenario) Sort() {
	slices.SortStableFunc(s.Inputs, func(a, b core.Input) int { return a.At.Compare(b.At) })
}

// Stream emits intermediate heartbeats during quiet periods. The simulated
// timeline is independent of how long decoding or writing a batch takes.
func (s Scenario) Stream(ctx context.Context, speed float64, out chan<- core.Input) error {
	if len(s.Inputs) == 0 {
		return fmt.Errorf("no observations in region")
	}
	if speed < 0 || math.IsNaN(speed) || math.IsInf(speed, 0) {
		return fmt.Errorf("invalid speed")
	}
	start := time.Now()
	first := s.Inputs[0].At
	send := func(in core.Input) error {
		if speed != 0 {
			delay := time.Until(start.Add(time.Duration(float64(in.At.Sub(first)) / speed)))
			if delay > 0 {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(delay):
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case out <- in:
			return nil
		}
	}
	prev := first
	for _, in := range s.Inputs {
		for prev.Add(time.Minute).Before(in.At) {
			prev = prev.Add(time.Minute)
			if err := send(core.Input{At: prev}); err != nil {
				return err
			}
		}
		if err := send(in); err != nil {
			return err
		}
		prev = in.At
	}
	return nil
}

// HarbourDay covers 12 hours, including quiet periods, a convoy, an
// incomplete approach, a small craft, a stale transmitter and a 289 s gap.
func HarbourDay(seed uint64, c core.Config) Scenario {
	s := Scenario{Truth: map[string]time.Time{}}
	base := time.Date(2026, 7, 14, 6, 0, 0, 0, core.Toronto).UTC()
	rng := rand.New(rand.NewPCG(seed, 17))
	src := core.Origin{Source: "simulation", Credit: "Synthetic Burlington scenario"}
	add := func(i core.Input) { i.Origin = src; s.Inputs = append(s.Inputs, i) }
	add(core.Input{At: base, Calls: []core.PortCall{{ID: "maple", Name: "Maple", ETA: base.Add(90 * time.Minute), Status: "expected"}}})
	makeFix := func(v core.Vessel, at time.Time, d, offset float64) {
		a := c.Bearing * math.Pi / 180
		lat := c.Lat + (d*math.Cos(a)-offset*math.Sin(a))/111195
		lon := c.Lon + (d*math.Sin(a)+offset*math.Cos(a))/(111195*math.Cos(c.Lat*math.Pi/180))
		add(core.Input{At: at, Position: &core.Position{Vessel: v, At: at, Lat: lat, Lon: lon}})
	}
	voyage := func(id, name string, kind, minutes, side int, behavior string) {
		v := core.Vessel{MMSI: id, Name: name, Type: kind, PassUnder: behavior == "small"}
		eta := base.Add(time.Duration(minutes) * time.Minute)
		if behavior != "turn" && behavior != "lost" {
			s.Truth[id] = eta
		}
		fix := func(t int) {
			d := float64(-4 * t * side)
			// The outbound ship slows from 4 m/s to 3 m/s ten minutes
			// before passing. Its first ETA should be 150 seconds early.
			if behavior == "slow" {
				d = float64(-3 * t * side)
				if t < -600 {
					d += float64((-600 - t) * side)
				}
			}
			if behavior == "turn" && t > -600 {
				d = float64(2400 + 4*(t+600))
			}
			makeFix(v, eta.Add(time.Duration(t)*time.Second), d, rng.Float64()*12-6)
		}
		for t := -1200; t <= 480; t += 60 {
			if behavior == "gap" && t > -120 && t < 180 {
				continue
			}
			if (behavior == "lost" && t > -600) || (behavior == "turn" && t > 0) {
				break
			}
			fix(t)
		}
		if behavior == "gap" {
			fix(169)
		}
	}
	voyage("999000001", "Maple", 70, 60, 1, "gap")
	voyage("999000002", "Pine", 81, 65, 1, "")
	voyage("999000003", "Cedar", 70, 205, -1, "slow")
	voyage("999000004", "Finch", 36, 270, 1, "")
	voyage("999000005", "Lark", 37, 370, -1, "small")
	voyage("999000006", "Aspen", 75, 430, 1, "turn")
	voyage("999000007", "Oak", 71, 540, 1, "lost")
	for j := 0; j < 12*60; j += 5 {
		makeFix(core.Vessel{MMSI: "999000008", Name: "Anchored", Type: 70}, base.Add(time.Duration(j)*time.Minute), -1300, 50)
	}
	end := base.Add(9 * time.Hour)
	add(core.Input{At: base.Add(8 * time.Hour), Roads: []core.Road{{ID: "detour", Road: "QEW Skyway", Status: "reported", Description: "Synthetic lane closure", End: &end}}})
	add(core.Input{At: base.Add(12 * time.Hour)})
	s.Sort()
	return s
}

type Score struct {
	Expected         int     `json:"expected"`
	Detected         int     `json:"detected"`
	Missed           int     `json:"missed"`
	FalsePositives   int     `json:"false_passages"`
	Cancelled        int     `json:"cancelled_approaches"`
	MeanLeadSeconds  float64 `json:"mean_forecast_lead_seconds"`
	MeanErrorSeconds float64 `json:"mean_absolute_eta_error_seconds"`
}

func (s Scenario) Score(st core.State) *Score {
	if s.Truth == nil {
		return nil
	}
	result := Score{Expected: len(s.Truth)}
	seen := map[string]bool{}
	for _, id := range core.Keys(st.Crossings) {
		c := st.Crossings[id]
		if c.Status == "cancelled" {
			result.Cancelled++
			continue
		}
		if c.Status != "completed" {
			continue
		}
		eta, ok := s.Truth[c.MMSI]
		if !ok || seen[c.MMSI] {
			result.FalsePositives++
			continue
		}
		seen[c.MMSI] = true
		result.Detected++
		result.MeanLeadSeconds += eta.Sub(c.Started).Seconds()
		result.MeanErrorSeconds += eta.Sub(c.InitialETA).Abs().Seconds()
	}
	result.Missed = result.Expected - result.Detected
	if result.Detected > 0 {
		result.MeanLeadSeconds /= float64(result.Detected)
		result.MeanErrorSeconds /= float64(result.Detected)
	}
	return &result
}
