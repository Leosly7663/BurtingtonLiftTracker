// Package core is the single-writer, event-time domain model. It has no IO.
package core

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"
)

var Toronto = func() *time.Location {
	z, err := time.LoadLocation("America/Toronto")
	if err != nil {
		panic(err)
	}
	return z
}()

type Box struct{ South, West, North, East float64 }

func (b Box) Contains(lat, lon float64) bool {
	return lat >= b.South && lat <= b.North && lon >= b.West && lon <= b.East
}

type Config struct {
	Region                 Box
	Lat, Lon, Bearing      float64
	Horizon, Lead, MaxGap  time.Duration
	SeasonStart, SeasonEnd int // Toronto month * 100 + day
}

func Burlington() Config {
	return Config{Box{43.20, -79.90, 43.40, -79.65}, 43.299167, -79.795283, 55.24, 30 * time.Minute, 10 * time.Minute, 6 * time.Minute, 315, 1231}
}

type Origin struct {
	Source string `json:"source"`
	Credit string `json:"attribution,omitempty"`
}
type Vessel struct {
	MMSI        string `json:"mmsi"`
	Name        string `json:"name,omitempty"`
	Type        int    `json:"vessel_type,omitempty"`
	Destination string `json:"destination,omitempty"`
	PassUnder   bool   `json:"known_pass_under,omitempty"` // Explicit evidence only. Draught is underwater.
}

func (v *Vessel) Merge(info Vessel) {
	if info.Name != "" {
		v.Name = info.Name
	}
	if info.Type != 0 {
		v.Type = info.Type
	}
	if info.Destination != "" {
		v.Destination = info.Destination
	}
	v.PassUnder = v.PassUnder || info.PassUnder
}
func ValidID(id string) bool {
	return len(id) == 9 && id != "000000000" && strings.Trim(id, "0123456789") == ""
}

type Position struct {
	Vessel
	Origin
	At      time.Time `json:"observed_at"`
	Lat     float64   `json:"latitude"`
	Lon     float64   `json:"longitude"`
	SOG     *float64  `json:"speed_knots,omitempty"`
	COG     *float64  `json:"course,omitempty"`
	Heading *float64  `json:"heading,omitempty"`
}

func (p *Position) Normalize() bool {
	if !ValidID(p.MMSI) || p.At.IsZero() || math.IsNaN(p.Lat) || math.IsNaN(p.Lon) || math.Abs(p.Lat) > 90 || math.Abs(p.Lon) > 180 {
		return false
	}
	p.At = p.At.UTC()
	if p.SOG != nil && !(*p.SOG >= 0 && *p.SOG < 102.3) {
		p.SOG = nil
	}
	if p.COG != nil && !(*p.COG >= 0 && *p.COG < 360) {
		p.COG = nil
	}
	if p.Heading != nil && !(*p.Heading >= 0 && *p.Heading < 360) {
		p.Heading = nil
	}
	return true
}

type PortCall struct {
	Origin
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Berth  string    `json:"berth,omitempty"`
	ETA    time.Time `json:"port_time"`
	Status string    `json:"status"`
	MMSI   string    `json:"mmsi,omitempty"`
}
type Road struct {
	Origin
	ID          string          `json:"id"`
	Road        string          `json:"road"`
	Description string          `json:"description"`
	Status      string          `json:"status"`
	FullClosure bool            `json:"full_closure"`
	Start       *time.Time      `json:"start,omitempty"`
	End         *time.Time      `json:"end,omitempty"`
	Geometry    json.RawMessage `json:"geometry,omitempty"`
}

// Input.At is receipt time on the run clock. Position.At is the original fix time.
// A non-nil slice is a complete snapshot, including a successful empty result.
type Input struct {
	At time.Time
	Origin
	Position *Position
	Static   *Vessel
	Calls    []PortCall
	Roads    []Road
}

type Crossing struct {
	Origin
	ID         string     `json:"id"`
	MMSI       string     `json:"mmsi"`
	Direction  string     `json:"direction"`
	Status     string     `json:"status"`
	ETA        time.Time  `json:"eta"`
	InitialETA time.Time  `json:"initial_eta"`
	Started    time.Time  `json:"first_seen"`
	Ended      *time.Time `json:"ended_at,omitempty"`
}
type Prediction struct {
	ID          string    `json:"id"`
	Crossings   []string  `json:"crossing_ids"`
	Start       time.Time `json:"estimated_start"`
	EarliestEnd time.Time `json:"earliest_end"`
	LatestEnd   time.Time `json:"latest_end"`
	Confidence  string    `json:"confidence"`
	Sources     []Origin  `json:"sources"`
}
type Event struct {
	Origin
	ID         string    `json:"id"`
	Cursor     int64     `json:"cursor"`
	Run        string    `json:"run_id"`
	Version    int       `json:"version"`
	Type       string    `json:"type"`
	At         time.Time `json:"at"`
	Entity     string    `json:"entity_id"`
	Confidence string    `json:"confidence"`
	Details    any       `json:"details"`
}
type Track struct {
	Latest   Position   `json:"latest"`
	Recent   []Position `json:"recent,omitempty"`
	Active   string     `json:"active_crossing,omitempty"`
	LastPass time.Time  `json:"last_pass,omitempty"`
}
type State struct {
	Run         string                `json:"run_id"`
	Now         time.Time             `json:"now"`
	Cursor      int64                 `json:"cursor"`
	Tracks      map[string]*Track     `json:"tracks"`
	Static      map[string]Vessel     `json:"static"`
	Calls       map[string]PortCall   `json:"port_calls"`
	Crossings   map[string]Crossing   `json:"crossings"`
	Predictions map[string]Prediction `json:"predictions"`
	Roads       map[string]Road       `json:"roads"`
	Feeds       map[string]time.Time  `json:"feed_updates"`
}

func NewState(run string) State {
	return State{Run: run, Tracks: map[string]*Track{}, Static: map[string]Vessel{}, Calls: map[string]PortCall{}, Crossings: map[string]Crossing{}, Predictions: map[string]Prediction{}, Roads: map[string]Road{}, Feeds: map[string]time.Time{}}
}
func Keys[T any](m map[string]T) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

type Engine struct {
	State
	Config  Config
	pending []Event
}

func (e *Engine) emit(src Origin, kind, id, confidence string, details any) {
	e.Cursor++
	e.pending = append(e.pending, Event{src, fmt.Sprintf("%s:%d", e.Run, e.Cursor), e.Cursor, e.Run, 1, kind, e.Now, id, confidence, details})
}
