package feed

import (
	"encoding/json"
	"github.com/Leosly7663/BurtingtonLiftTracker/internal/core"
	"strings"
	"testing"
	"time"
)

func TestOpenWaters(t *testing.T) {
	pos := `{"type":"event","source":"station:test","attribution":"receiver","time":"2026-07-14T12:00:00Z","msg_type":"PositionReport","mmsi":999000111,"lat":43.33,"lon":-79.7,"message":{"Sog":7.5,"Cog":219,"TrueHeading":511}}`
	in, err := openWaterFrame([]byte(pos))
	if err != nil || in.Position == nil || !in.Position.Normalize() || *in.Position.SOG != 7.5 || in.Position.Heading != nil || in.Position.Credit != "receiver" {
		t.Fatalf("position: %+v %v", in, err)
	}
	static := `{"type":"event","msg_type":"ShipStaticData","mmsi":999000111,"lat":43.33,"lon":-79.7,"message":{"Name":"MAPLE@@@","Type":70,"Destination":"HAMILTON"}}`
	in, err = openWaterFrame([]byte(static))
	if err != nil || in.Position != nil || in.Static == nil || in.Static.Name != "MAPLE" || in.Static.Type != 70 {
		t.Fatalf("static: %+v %v", in, err)
	}
	if _, err = openWaterFrame([]byte(`{"type":"error"}`)); err == nil {
		t.Error("unhandled stream error")
	}
}
func TestPelyr(t *testing.T) {
	var f pelyrMessage
	err := json.Unmarshal([]byte(`{"type":"position","data":{"ts":"2026-07-14T10:00:00Z","lat":43.3,"lon":-79.8,"mmsi":999000111,"sog":3,"cog":216,"msg_type":1}}`), &f)
	in := f.input("Pelyr")
	if err != nil || in.Position == nil || in.Position.At.Hour() != 10 || in.Position.MMSI != "999000111" {
		t.Fatal(in, err)
	}
	f.Data.MsgType = 5
	f.Data.Name = "Maple"
	f.Data.Type = 70
	if v := f.input("Pelyr").Static; v == nil || v.Type != 70 || v.Name != "Maple" {
		t.Fatal(v)
	}
}
func TestHOPA(t *testing.T) {
	var tables string
	for _, id := range []string{"expected-vessels", "vessels-in-port", "departed-vessels"} {
		tables += `<div id="` + id + `"><table><tr><th>Vessel Name</th><th>Arrival Date</th><th>Berth</th></tr><tr><td>Maple &amp; Pine</td><td>Jul 14 2026  7:15AM</td><td>1</td></tr></table></div>`
	}
	in, err := parseHOPA(strings.NewReader(tables))
	if err != nil || len(in.Calls) != 3 || in.Calls[0].Name != "Maple & Pine" || in.Calls[0].ETA.Hour() != 11 || in.Calls[2].Status != "departed" {
		t.Fatal(in, err)
	}
	if _, err = parseHOPA(strings.NewReader("<div>temporarily unavailable</div>")); err == nil {
		t.Fatal("missing tables must fail closed")
	}
}
func TestRoads(t *testing.T) {
	city := `{"type":"FeatureCollection","features":[{"geometry":{"type":"LineString","coordinates":[[-79.79,43.29],[-79.78,43.28]]},"properties":{"OBJECTID":2,"fullclose":"Yes","blocknm":"Eastport","startdate":1784021400000,"enddate":1784025000000,"pocemail":"private"}}]}`
	in, err := parseCity(strings.NewReader(city), "Burlington")
	if err != nil || len(in.Roads) != 1 || in.Roads[0].Road != "Eastport" || !in.Roads[0].FullClosure || in.Roads[0].End.Unix() != 1784025000 {
		t.Fatal(in, err)
	}
	input := `[{"ID":42,"RoadwayName":"QEW","Latitude":43.3,"Longitude":-79.795,"EventType":"closures","StartDate":1784021400},{"ID":43,"Latitude":45,"Longitude":-77}]`
	report, err := parse511(strings.NewReader(input), core.Burlington().Region)
	if err != nil || len(report.Roads) != 1 || report.Roads[0].Start.Unix() != 1784021400 {
		t.Fatal(report, err)
	}
	e := core.Engine{State: core.NewState("roads"), Config: core.Burlington()}
	in.At = time.Unix(1784021400, 0)
	_, events := e.Apply(in)
	if len(events) != 1 || events[0].Type != "road.incident.changed" {
		t.Fatal(events)
	}
	if _, ev := e.Apply(in); len(ev) != 0 {
		t.Fatal("duplicate poll", ev)
	}
	report.At = in.At
	e.Apply(report)
	in.Roads = []core.Road{}
	if _, ev := e.Apply(in); len(ev) != 1 || len(e.Roads) != 1 || len(e.Predictions) != 0 {
		t.Fatal("source isolation", ev)
	}
	if _, err := parseCity(strings.NewReader(`{"error":{"code":500}}`), "Hamilton"); err == nil {
		t.Error("failed snapshot accepted")
	}
}
