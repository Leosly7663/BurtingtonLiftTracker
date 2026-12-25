package feed

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Leosly7663/BurtingtonLiftTracker/internal/core"
	"github.com/gorilla/websocket"
)

func clean(s string) string { return strings.Trim(s, " @\x00") }

// Static messages carry cached coordinates on Open Waters. Never feed those
// coordinates into the motion model or refresh a stale position with them.
func openWaterFrame(line []byte) (core.Input, error) {
	var f struct {
		Type, Source, Attribution string
		MsgType                   string `json:"msg_type"`
		Time                      time.Time
		MMSI                      json.Number
		Lat, Lon                  *float64
		Message                   struct {
			Name, Destination     string
			Type                  int
			Sog, Cog, TrueHeading *float64
			ReportA               struct{ Name string }
			ReportB               struct{ ShipType int }
		}
	}
	if err := json.Unmarshal(line, &f); err != nil {
		return core.Input{}, err
	}
	in := core.Input{Origin: core.Origin{Source: "openwaters", Credit: f.Attribution}}
	if f.Type == "error" {
		return in, errors.New("Open Waters stream error")
	}
	if f.Type != "event" {
		return in, nil
	}
	m := f.Message
	v := core.Vessel{MMSI: f.MMSI.String(), Name: clean(m.Name), Type: m.Type, Destination: clean(m.Destination)}
	switch f.MsgType {
	case "ShipStaticData", "StaticDataReport":
		if v.Name == "" {
			v.Name = clean(m.ReportA.Name)
		}
		if v.Type == 0 {
			v.Type = m.ReportB.ShipType
		}
		in.Static = &v
	case "PositionReport", "StandardClassBPositionReport", "ExtendedClassBPositionReport":
		if f.Lat != nil && f.Lon != nil {
			in.Position = &core.Position{Origin: core.Origin{Source: "openwaters/" + f.Source, Credit: f.Attribution}, Vessel: v, At: f.Time, Lat: *f.Lat, Lon: *f.Lon, SOG: m.Sog, COG: m.Cog, Heading: m.TrueHeading}
		}
	}
	return in, nil
}

func openWaters(ctx context.Context, b core.Box, out chan<- core.Input) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	endpoint := fmt.Sprintf("https://ais.openwaters.io/v1/stream?bbox=%f,%f,%f,%f&snapshot=1", b.South, b.West, b.North, b.East)
	res, err := fetch(ctx, endpoint)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	watchdog := time.AfterFunc(90*time.Second, cancel)
	defer watchdog.Stop()
	scanner := bufio.NewScanner(res.Body)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		watchdog.Reset(90 * time.Second)
		line := scanner.Text()
		if strings.HasPrefix(line, ":") {
			if !send(ctx, out, core.Input{Origin: core.Origin{Source: "openwaters"}}) {
				return ctx.Err()
			}
			continue
		}
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		in, err := openWaterFrame([]byte(data))
		if err != nil {
			return err
		}
		if !send(ctx, out, in) {
			return ctx.Err()
		}
	}
	if scanner.Err() != nil {
		return scanner.Err()
	}
	return io.EOF
}

type pelyrMessage struct {
	Type    string
	Sources []struct{ Attribution string }
	Data    struct {
		MMSI                        json.Number
		Lat, Lon, Sog, Cog, Heading *float64
		TS                          time.Time
		Name, Destination           string
		Type                        int
		ShipType                    int `json:"ship_type"`
		MsgType                     int `json:"msg_type"`
	}
}

func (f pelyrMessage) input(credit string) core.Input {
	in := core.Input{Origin: core.Origin{Source: "pelyr", Credit: credit}}
	d := f.Data
	if f.Type != "position" {
		return in
	}
	v := core.Vessel{MMSI: d.MMSI.String(), Name: clean(d.Name), Type: d.ShipType, Destination: clean(d.Destination)}
	if v.Type == 0 {
		v.Type = d.Type
	}
	if d.MsgType == 5 || d.MsgType == 24 || d.Lat == nil || d.Lon == nil {
		in.Static = &v
		return in
	}
	switch d.MsgType {
	case 0, 1, 2, 3, 18, 19, 27:
		in.Position = &core.Position{At: d.TS, Vessel: v, Lat: *d.Lat, Lon: *d.Lon, SOG: d.Sog, COG: d.Cog, Heading: d.Heading}
	}
	return in
}
func pelyr(ctx context.Context, b core.Box, key string, out chan<- core.Input) error {
	h := http.Header{"Authorization": {"Bearer " + key}, "User-Agent": {agent}}
	ws, res, err := websocket.DefaultDialer.DialContext(ctx, "wss://stream.pelyr.com/v1/stream", h)
	if err != nil {
		if res != nil {
			res.Body.Close()
			return statusErr(res)
		}
		return errors.New("Pelyr connection failed")
	}
	defer ws.Close()
	stop := context.AfterFunc(ctx, func() { ws.Close() })
	defer stop()
	ws.SetReadLimit(1 << 20)
	credit := "Pelyr"
	known := map[string]bool{}
	var ids []json.Number
	write := func(sub any) error {
		ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return ws.WriteJSON(sub)
	}
	for {
		ws.SetReadDeadline(time.Now().Add(65 * time.Second))
		var f pelyrMessage
		if err := ws.ReadJSON(&f); err != nil {
			return fmt.Errorf("Pelyr read: %w", err)
		}
		switch f.Type {
		case "error":
			return errors.New("Pelyr subscription rejected")
		case "welcome":
			for _, src := range f.Sources {
				if src.Attribution != "" {
					credit += " | " + src.Attribution
				}
			}
			err := write(map[string]any{"type": "subscribe", "id": "hamilton", "fields": "full", "bbox": []map[string]float64{{"south": b.South, "west": b.West, "north": b.North, "east": b.East}}})
			if err != nil {
				return err
			}
		}
		in := f.input(credit)
		// Static AIS reports without coordinates require an MMSI subscription.
		if p := in.Position; p != nil && core.ValidID(p.MMSI) && !known[p.MMSI] && len(ids) < 20 {
			known[p.MMSI] = true
			ids = append(ids, f.Data.MMSI)
			err := write(map[string]any{"type": "subscribe", "id": "identity", "mmsi": ids, "msg_types": []int{5, 24}, "include_positionless": true})
			if err != nil {
				return err
			}
		}
		if !send(ctx, out, in) {
			return ctx.Err()
		}
	}
}
