package replay

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/Leosly7663/BurtingtonLiftTracker/internal/core"
)

func (s *Scenario) appendFix(p core.Position, b core.Box) error {
	if !p.Normalize() {
		return errors.New("invalid MMSI, position or observation time")
	}
	if b.Contains(p.Lat, p.Lon) {
		s.Inputs = append(s.Inputs, core.Input{At: p.At, Origin: p.Origin, Position: &p})
	}
	return nil
}

// MarineCadastre changed to snake_case and expanded several field names in 2025.
// Filter while reading so only the requested region is retained for sorting.
func CSV(r io.Reader, b core.Box) (Scenario, error) {
	var s Scenario
	rd := csv.NewReader(r)
	header, err := rd.Read()
	if err != nil {
		return s, err
	}
	fields := map[string]int{}
	for i, k := range header {
		k = strings.TrimPrefix(k, "\ufeff")
		k = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(k)), "_", "")
		switch k {
		case "longitude":
			k = "lon"
		case "latitude":
			k = "lat"
		}
		fields[k] = i
	}
	for _, k := range []string{"mmsi", "basedatetime", "lat", "lon"} {
		if _, ok := fields[k]; !ok {
			return s, fmt.Errorf("missing CSV column %q", k)
		}
	}
	rd.ReuseRecord = true
	for i := 2; ; i++ {
		row, err := rd.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return s, err
		}
		get := func(k string) string {
			if j, ok := fields[k]; ok {
				return strings.TrimSpace(row[j])
			}
			return ""
		}
		lat, err1 := strconv.ParseFloat(get("lat"), 64)
		lon, err2 := strconv.ParseFloat(get("lon"), 64)
		if err1 != nil || err2 != nil {
			return s, fmt.Errorf("line %d: invalid position", i)
		}
		if !b.Contains(lat, lon) {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, get("basedatetime"))
		if err != nil {
			t, err = time.Parse("2006-01-02T15:04:05", strings.Replace(get("basedatetime"), " ", "T", 1))
		}
		if err != nil {
			return s, fmt.Errorf("line %d: %w", i, err)
		}
		kind, _ := strconv.Atoi(get("vesseltype"))
		number := func(k string) *float64 {
			v, err := strconv.ParseFloat(get(k), 64)
			if err != nil {
				return nil
			}
			return &v
		}
		p := core.Position{Vessel: core.Vessel{MMSI: get("mmsi"), Name: get("vesselname"), Type: kind},
			Origin: core.Origin{Source: "marinecadastre", Credit: "MarineCadastre.gov / NOAA / USCG"}, At: t, Lat: lat, Lon: lon, SOG: number("sog"), COG: number("cog"), Heading: number("heading")}
		if err := s.appendFix(p, b); err != nil {
			return s, fmt.Errorf("line %d: %w", i, err)
		}
	}
	s.Sort()
	return s, nil
}

// GeoJSON accepts Open Waters track features, optionally in a FeatureCollection.
func GeoJSON(r io.Reader, b core.Box) (Scenario, error) {
	type feature struct {
		Type     string
		Geometry struct {
			Type        string
			Coordinates json.RawMessage
		}
		Properties struct {
			MMSI              json.Number
			Name              string
			Type              int
			Times             []time.Time
			SOG, COG, Heading []*float64
			Attribution       json.RawMessage
			Truncated         bool
		}
	}
	var doc struct {
		feature
		Features []feature
	}
	var s Scenario
	if err := json.NewDecoder(r).Decode(&doc); err != nil {
		return s, err
	}
	switch doc.Type {
	case "Feature":
		doc.Features = []feature{doc.feature}
	case "FeatureCollection":
	default:
		return s, errors.New("expected an Open Waters track feature or feature collection")
	}
	for _, f := range doc.Features {
		props := f.Properties
		if props.Truncated {
			return s, errors.New("track truncated: request a shorter date range")
		}
		var pts [][]float64
		switch f.Geometry.Type {
		case "LineString":
			if err := json.Unmarshal(f.Geometry.Coordinates, &pts); err != nil {
				return s, err
			}
		case "Point":
			var pt []float64
			if err := json.Unmarshal(f.Geometry.Coordinates, &pt); err != nil {
				return s, err
			}
			pts = [][]float64{pt}
		default:
			return s, errors.New("expected Point or LineString geometry")
		}
		if len(pts) != len(props.Times) {
			return s, errors.New("times must align with coordinates")
		}
		for i, pt := range pts {
			if len(pt) < 2 {
				return s, errors.New("missing longitude or latitude")
			}
			value := func(arr []*float64) *float64 {
				if i < len(arr) {
					return arr[i]
				}
				return nil
			}
			p := core.Position{Vessel: core.Vessel{MMSI: props.MMSI.String(), Name: props.Name, Type: props.Type},
				Origin: core.Origin{Source: "openwaters/track", Credit: "Open Waters AIS " + string(props.Attribution)}, At: props.Times[i], Lat: pt[1], Lon: pt[0], SOG: value(props.SOG), COG: value(props.COG), Heading: value(props.Heading)}
			if err := s.appendFix(p, b); err != nil {
				return s, err
			}
		}
	}
	s.Sort()
	return s, nil
}
