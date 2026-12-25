// Package api serves the committed view of a run. The event cursor works the
// same for historical REST reads and for resumable live WebSockets.
package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/Leosly7663/BurtingtonLiftTracker/internal/core"
	"github.com/Leosly7663/BurtingtonLiftTracker/internal/storage"
	"github.com/Leosly7663/BurtingtonLiftTracker/web"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
)

var ValidRun = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,80}$`)

func respond(c *gin.Context, v any, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(404, gin.H{"error": "unknown run"})
		return
	}
	if err != nil {
		slog.Error("read failed", "err", err)
		c.JSON(503, gin.H{"error": "database unavailable"})
		return
	}
	c.JSON(200, v)
}
func values[T any](m map[string]T) []T {
	a := make([]T, 0, len(m))
	for _, k := range core.Keys(m) {
		a = append(a, m[k])
	}
	return a
}

// Reader is the read-only side of the tracker. Demo mode uses the same
// handlers, cursor rules and response types as a persistent deployment.
type Reader interface {
	Ping(context.Context) error
	Runs(context.Context) ([]storage.Run, error)
	Load(context.Context, string) (storage.Checkpoint, error)
	Events(context.Context, string, int64, int) ([]core.Event, error)
	Positions(context.Context, string, string, time.Time, time.Time, int) ([]core.Position, error)
}

func New(d Reader) http.Handler {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	fallback := "live"
	if source, ok := d.(interface{ DefaultRun() string }); ok {
		fallback = source.DefaultRun()
	}
	runID := func(c *gin.Context) string { return c.DefaultQuery("run_id", fallback) }
	site := gin.WrapH(web.Handler())
	for _, path := range []string{"/", "/assets/*file", "/map/*file"} {
		r.GET(path, site)
		r.HEAD(path, site)
	}
	stats := newMetrics()
	r.Use(stats.observe, gin.Recovery(), func(c *gin.Context) {
		if !ValidRun.MatchString(runID(c)) {
			c.AbortWithStatusJSON(400, gin.H{"error": "invalid run_id"})
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Header("X-Tracker-Notice", "Estimates only. Not for navigation.")
	})
	r.GET("/v1/metrics", stats.json)
	r.GET("/metrics", stats.prometheus)
	r.GET("/health", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		defer cancel()
		if err := d.Ping(ctx); err != nil {
			c.JSON(503, gin.H{"database": "offline"})
			return
		}
		run := runID(c)
		cp, err := d.Load(ctx, run)
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(200, gin.H{"database": "ok", "run_id": run, "ingestion": "not started"})
			return
		}
		if err != nil {
			respond(c, nil, err)
			return
		}
		database := "ok"
		if cp.Mode == "demo" {
			database = "in-memory"
		}
		c.JSON(200, gin.H{"database": database, "mode": cp.Mode, "run_id": run, "last_commit": cp.Updated, "as_of": cp.State.Now, "last_success": cp.State.Feeds})
	})
	r.GET("/v1/runs", func(c *gin.Context) { items, err := d.Runs(c.Request.Context()); respond(c, items, err) })
	for _, path := range []string{"/vessels", "/port-calls", "/crossings", "/bridge/predictions", "/roads"} {
		r.GET("/v1"+path, func(c *gin.Context) {
			cp, err := d.Load(c.Request.Context(), runID(c))
			if err != nil {
				respond(c, nil, err)
				return
			}
			s := cp.State
			result := gin.H{"run_id": s.Run, "as_of": s.Now, "cursor": s.Cursor}
			switch path {
			case "/vessels":
				vessels := make([]core.Position, 0, len(s.Tracks))
				for _, k := range core.Keys(s.Tracks) {
					vessels = append(vessels, s.Tracks[k].Latest)
				}
				result["items"] = vessels
			case "/port-calls":
				result["items"] = values(s.Calls)
			case "/crossings":
				result["items"] = values(s.Crossings)
			case "/bridge/predictions":
				result["bridge_position"] = "unknown"
				result["items"] = values(s.Predictions)
			case "/roads":
				result["items"] = values(s.Roads)
			}
			respond(c, result, nil)
		})
	}
	r.GET("/v1/vessels/:mmsi/positions", func(c *gin.Context) {
		mmsi := c.Param("mmsi")
		from, a := time.Parse(time.RFC3339Nano, c.DefaultQuery("from", "0001-01-01T00:00:00Z"))
		to, b := time.Parse(time.RFC3339Nano, c.DefaultQuery("to", "9999-12-31T23:59:59Z"))
		limit, l := strconv.Atoi(c.DefaultQuery("limit", "1000"))
		if !core.ValidID(mmsi) || a != nil || b != nil || !from.Before(to) || l != nil || limit < 1 || limit > 10000 {
			c.JSON(400, gin.H{"error": "expected nine-digit MMSI, RFC3339 interval and limit 1..10000"})
			return
		}
		id := runID(c)
		items, err := d.Positions(c.Request.Context(), id, mmsi, from, to, limit)
		respond(c, gin.H{"run_id": id, "items": items}, err)
	})
	r.GET("/v1/events", func(c *gin.Context) {
		after, ok := cursor(c)
		if !ok {
			return
		}
		limit, err := strconv.Atoi(c.DefaultQuery("limit", "200"))
		if err != nil || limit < 1 || limit > 1000 {
			c.JSON(400, gin.H{"error": "limit must be 1..1000"})
			return
		}
		id := runID(c)
		events, err := d.Events(c.Request.Context(), id, after, limit)
		if len(events) > 0 {
			after = events[len(events)-1].Cursor
		}
		respond(c, gin.H{"run_id": id, "items": events, "cursor": after}, err)
	})
	r.GET("/v1/ws", func(c *gin.Context) {
		after, ok := cursor(c)
		if !ok {
			return
		}
		u := websocket.Upgrader{HandshakeTimeout: 5 * time.Second}
		ws, err := u.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		stats.sockets.Add(1)
		defer stats.sockets.Add(-1)
		stream(c.Request.Context(), ws, d, runID(c), after)
	})
	return r
}
func cursor(c *gin.Context) (int64, bool) {
	n, err := strconv.ParseInt(c.DefaultQuery("after", "0"), 10, 64)
	if err != nil || n < 0 {
		c.JSON(400, gin.H{"error": "invalid after cursor"})
		return 0, false
	}
	return n, true
}
func stream(parent context.Context, ws *websocket.Conn, d Reader, id string, after int64) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	ws.SetReadLimit(1024)
	ws.SetReadDeadline(time.Now().Add(time.Minute))
	ws.SetPongHandler(func(string) error { return ws.SetReadDeadline(time.Now().Add(time.Minute)) })
	go func() {
		defer cancel()
		for {
			if _, _, err := ws.ReadMessage(); err != nil {
				return
			}
		}
	}()
	poll := time.NewTicker(300 * time.Millisecond)
	defer poll.Stop()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		events, err := d.Events(ctx, id, after, 200)
		if err != nil {
			return
		}
		for _, event := range events {
			ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := ws.WriteJSON(event); err != nil {
				return
			}
			after = event.Cursor
		}
		if len(events) == 200 {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
		case <-ping.C:
			if ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(time.Second)) != nil {
				return
			}
		}
	}
}
