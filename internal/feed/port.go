package feed

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Leosly7663/BurtingtonLiftTracker/internal/core"
	"golang.org/x/net/html"
)

const hopaURL = "https://www.hopaports.ca/locations/port-of-hamilton/vessel-tracking/"

func textOf(n *html.Node) string {
	var b strings.Builder
	for v := range n.Descendants() {
		if v.Type == html.TextNode {
			b.WriteString(v.Data)
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
func parseHOPA(r io.Reader) (core.Input, error) {
	doc, err := html.Parse(r)
	if err != nil {
		return core.Input{}, err
	}
	in := core.Input{Origin: core.Origin{Source: "hopa", Credit: "HOPA Ports " + hopaURL}, Calls: []core.PortCall{}}
	// Only complete tables are snapshots. A layout change must never withdraw
	// the previous scheduled calls as if they had all disappeared.
	sections := map[string]string{"expected-vessels": "expected", "vessels-in-port": "in_port", "departed-vessels": "departed"}
	found := map[string]bool{}
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		var status string
		for _, a := range n.Attr {
			if a.Key == "id" {
				status = sections[a.Val]
			}
		}
		if status == "" {
			continue
		}
		for tr := range n.Descendants() {
			if tr.Data != "tr" {
				continue
			}
			var cells []string
			for td := range tr.ChildNodes() {
				if td.Data == "td" || td.Data == "th" {
					cells = append(cells, textOf(td))
				}
			}
			if len(cells) == 0 {
				continue
			}
			if cells[0] == "Vessel Name" && len(cells) >= 3 && strings.Contains(cells[1], "Date") && cells[2] == "Berth" {
				found[status] = true
				continue
			}
			if len(cells) < 3 || !found[status] {
				return in, errors.New("unrecognized HOPA table")
			}
			dt, err := time.ParseInLocation("Jan 2 2006 3:04PM", cells[1], core.Toronto)
			if err != nil {
				return in, fmt.Errorf("invalid HOPA date: %w", err)
			}
			id := strings.ToUpper(cells[0])
			// A past visit may still be on the departure board alongside a new call.
			if status == "departed" {
				id += "/" + dt.UTC().Format(time.RFC3339)
			}
			in.Calls = append(in.Calls, core.PortCall{ID: id, Name: cells[0], Berth: cells[2], ETA: dt.UTC(), Status: status})
		}
	}
	if len(found) != 3 {
		return in, errors.New("missing HOPA tables")
	}
	return in, nil
}
