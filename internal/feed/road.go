package feed

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Leosly7663/BurtingtonLiftTracker/internal/core"
)

const (
	burlington = "https://services1.arcgis.com/xbWF6o8qyXoMFa8L/arcgis/rest/services/RoadClosures_public/FeatureServer/1"
	hamilton   = "https://services1.arcgis.com/DkpbFZAaJs7sZX2x/arcgis/rest/services/Active_Temporary_Full_Road_Closure_Permit/FeatureServer/0"
	ontario    = "https://511on.ca/api/v2/get/event"
)

func arcURL(base string, b core.Box) string {
	fields := "OBJECTID,blocknm,locdesc,blocktype,fullclose,active,startdate,enddate,permitid,incidentid"
	if base == hamilton {
		fields = "objectid,globalid,Type_of_Use,Close_Both_Traffic_Directions,Start_Date_of_Closure,End_Date_of_Closure,closure_to_what_street_name,Status,Permit_Number"
	}
	q := url.Values{"where": {"1=1"}, "geometry": {fmt.Sprintf("%f,%f,%f,%f", b.West, b.South, b.East, b.North)},
		"geometryType": {"esriGeometryEnvelope"}, "inSR": {"4326"}, "outSR": {"4326"}, "spatialRel": {"esriSpatialRelIntersects"},
		"outFields": {fields}, "f": {"geojson"}}
	return base + "/query?" + q.Encode()
}

func epoch(n int64, ms bool) *time.Time {
	if n <= 0 {
		return nil
	}
	t := time.Unix(n, 0).UTC()
	if ms {
		t = time.UnixMilli(n).UTC()
	}
	return &t
}

func parseCity(r io.Reader, city string) (core.Input, error) {
	var doc struct {
		Type                  string
		ExceededTransferLimit bool
		Properties            struct{ ExceededTransferLimit bool }
		Features              []struct {
			Properties map[string]any
			Geometry   json.RawMessage
		}
	}
	d := json.NewDecoder(r)
	d.UseNumber()
	if err := d.Decode(&doc); err != nil {
		return core.Input{}, err
	}
	if doc.Type != "FeatureCollection" || doc.Features == nil || doc.ExceededTransferLimit || doc.Properties.ExceededTransferLimit {
		return core.Input{}, errors.New("incomplete ArcGIS result")
	}
	in := core.Input{Origin: core.Origin{Source: city, Credit: "City of " + city + " open data"}, Roads: []core.Road{}}
	for _, f := range doc.Features {
		attrs := map[string]string{}
		for k, v := range f.Properties {
			if v != nil {
				attrs[strings.ToLower(k)] = fmt.Sprint(v)
			}
		}
		dt := func(k string) *time.Time { n, _ := strconv.ParseInt(attrs[k], 10, 64); return epoch(n, true) }
		yes := func(k string) bool {
			s := strings.ToLower(attrs[k])
			return s == "yes" || s == "true" || s == "1" || s == "y"
		}
		rd := core.Road{ID: attrs["objectid"], Geometry: f.Geometry, Status: "reported"}
		if city == "Hamilton" {
			if attrs["globalid"] != "" {
				rd.ID = attrs["globalid"]
			}
			rd.Road = attrs["closure_to_what_street_name"]
			rd.Description = attrs["type_of_use"]
			rd.Start = dt("start_date_of_closure")
			rd.End = dt("end_date_of_closure")
			rd.Status = attrs["status"]
			rd.FullClosure = yes("close_both_traffic_directions")
		} else {
			rd.Road = attrs["blocknm"]
			rd.Description = strings.TrimSpace(attrs["blocktype"] + " " + attrs["locdesc"])
			rd.Start = dt("startdate")
			rd.End = dt("enddate")
			rd.FullClosure = yes("fullclose")
			if yes("active") {
				rd.Status = "active"
			}
		}
		if rd.ID == "" {
			return in, errors.New("missing ArcGIS object ID")
		}
		in.Roads = append(in.Roads, rd)
	}
	return in, nil
}

func parse511(r io.Reader, b core.Box) (core.Input, error) {
	var rows []struct {
		ID                                    int64
		RoadwayName, Description, EventType   string
		Latitude, Longitude                   float64
		LatitudeSecondary, LongitudeSecondary *float64
		StartDate, PlannedEndDate             int64
		IsFullClosure                         bool
	}
	if err := json.NewDecoder(r).Decode(&rows); err != nil {
		return core.Input{}, err
	}
	if rows == nil {
		return core.Input{}, errors.New("invalid 511 snapshot")
	}
	in := core.Input{Origin: core.Origin{Source: "ontario511", Credit: "Ontario 511 / Ontario Ministry of Transportation"}, Roads: []core.Road{}}
	for _, v := range rows {
		if !b.Contains(v.Latitude, v.Longitude) && !(v.LatitudeSecondary != nil && v.LongitudeSecondary != nil && b.Contains(*v.LatitudeSecondary, *v.LongitudeSecondary)) {
			continue
		}
		geom, _ := json.Marshal(map[string]any{"type": "Point", "coordinates": []float64{v.Longitude, v.Latitude}})
		in.Roads = append(in.Roads, core.Road{ID: strconv.FormatInt(v.ID, 10), Road: v.RoadwayName, Description: v.Description, Status: v.EventType, FullClosure: v.IsFullClosure, Start: epoch(v.StartDate, false), End: epoch(v.PlannedEndDate, false), Geometry: geom})
	}
	return in, nil
}
