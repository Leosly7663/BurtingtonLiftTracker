package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Leosly7663/BurtingtonLiftTracker/internal/api"
	"github.com/Leosly7663/BurtingtonLiftTracker/internal/core"
	"github.com/Leosly7663/BurtingtonLiftTracker/internal/feed"
	"github.com/Leosly7663/BurtingtonLiftTracker/internal/replay"
	"github.com/Leosly7663/BurtingtonLiftTracker/internal/storage"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil && !errors.Is(err, flag.ErrHelp) && !errors.Is(err, context.Canceled) {
		slog.Error("tracker stopped", "error", err)
		os.Exit(1)
	}
}
func run(ctx context.Context, args []string) error {
	const usage = "usage: tracker {simulate|replay|live|serve} [flags]"
	if len(args) == 0 {
		return errors.New(usage)
	}
	mode := args[0]
	if mode == "--help" || mode == "-h" {
		fmt.Println(usage)
		return nil
	}
	flags := flag.NewFlagSet(mode, flag.ContinueOnError)
	var addr, id, ais, scenario, file string
	var speed float64
	var seed uint64
	var duration time.Duration
	var quiet bool
	var demo bool
	var vesselType int
	var passUnder bool
	cfg := core.Burlington()
	seasonDate := func(name string, dst *int) {
		flags.Func(name, "Toronto calendar date (MMDD)", func(raw string) error {
			day, err := strconv.Atoi(raw)
			if err != nil {
				return err
			}
			*dst = day
			return nil
		})
	}
	switch mode {
	case "serve":
		flags.StringVar(&addr, "listen", "127.0.0.1:8080", "HTTP listen address")
		flags.BoolVar(&demo, "demo", false, "serve a read-only synthetic harbour run without a database")
	case "simulate", "replay", "live":
		flags.StringVar(&id, "run", "", "run ID (default live or timestamped replay ID)")
		flags.BoolVar(&quiet, "quiet", false, "only print the final summary")
		flags.DurationVar(&cfg.Lead, "lead", cfg.Lead, "commercial opening lead")
		flags.DurationVar(&cfg.Horizon, "horizon", cfg.Horizon, "maximum crossing forecast horizon")
		flags.DurationVar(&cfg.MaxGap, "gap", cfg.MaxGap, "maximum gap between fixes")
		seasonDate("season-start", &cfg.SeasonStart)
		seasonDate("season-end", &cfg.SeasonEnd)
		if mode == "live" {
			flags.StringVar(&ais, "ais", "openwaters", "openwaters or pelyr")
			flags.DurationVar(&duration, "duration", 0, "optional live capture duration")
		} else {
			flags.Float64Var(&speed, "speed", 0, "replay time multiplier, 0 for instant")
		}
		if mode == "simulate" {
			flags.Uint64Var(&seed, "seed", 42, "repeatable voyage seed")
			flags.StringVar(&scenario, "scenario", "harbour-day", "simulation name")
		}
		if mode == "replay" {
			flags.StringVar(&file, "file", "", "Open Waters GeoJSON or MarineCadastre CSV file")
			flags.IntVar(&vesselType, "vessel-type", 0, "fill missing AIS type for a single-vessel file")
			flags.BoolVar(&passUnder, "pass-under", false, "single-vessel file with independently confirmed clearance")
		}
	default:
		return errors.New(usage)
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if speed < 0 || math.IsInf(speed, 0) || math.IsNaN(speed) || cfg.Lead < 0 || cfg.MaxGap <= 0 || cfg.Horizon <= 0 || duration < 0 {
		return errors.New("invalid timing parameter")
	}
	for _, day := range []int{cfg.SeasonStart, cfg.SeasonEnd} {
		if _, err := time.Parse("0102", fmt.Sprintf("%04d", day)); err != nil {
			return errors.New("invalid season date")
		}
	}
	if cfg.SeasonStart > cfg.SeasonEnd {
		return errors.New("season start must precede end")
	}
	var s replay.Scenario
	var err error
	switch mode {
	case "simulate":
		if scenario != "harbour-day" {
			return errors.New("unknown scenario")
		}
		s = replay.HarbourDay(seed, cfg)
	case "replay":
		if file == "" {
			return errors.New("replay requires --file")
		}
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		switch strings.ToLower(filepath.Ext(file)) {
		case ".csv":
			s, err = replay.CSV(f, cfg.Region)
		case ".geojson", ".json":
			s, err = replay.GeoJSON(f, cfg.Region)
		default:
			return errors.New("expected .csv, .json or .geojson")
		}
		if err != nil {
			return err
		}
		if len(s.Inputs) == 0 {
			return errors.New("no observations within Hamilton region")
		}
		if vesselType != 0 || passUnder {
			if vesselType < 0 || vesselType > 99 {
				return errors.New("expected a two-digit AIS type")
			}
			for _, in := range s.Inputs {
				p := in.Position
				if p.MMSI != s.Inputs[0].Position.MMSI {
					return errors.New("vessel metadata requires one MMSI")
				}
				if p.Type == 0 && vesselType != 0 {
					p.Type = vesselType
					p.Credit += " (operator-supplied AIS type)"
				}
				p.PassUnder = passUnder
			}
		}
	case "live":
		if ais != "openwaters" && ais != "pelyr" {
			return errors.New("unknown AIS provider")
		}
		if ais == "pelyr" && os.Getenv("PELYR_KEY") == "" {
			return errors.New("PELYR_KEY is required")
		}
	}
	if demo {
		return serve(ctx, addr, replay.Demo())
	}
	var db *storage.DB
	if url := os.Getenv("DATABASE_URL"); url != "" {
		startup, cancel := context.WithTimeout(ctx, 45*time.Second)
		db, err = storage.Open(startup, url)
		cancel()
		if err != nil {
			return fmt.Errorf("opening PostGIS: %w", err)
		}
		defer db.Close()
	}
	if mode == "serve" {
		if db == nil {
			return errors.New("serve requires DATABASE_URL")
		}
		return serve(ctx, addr, db)
	}
	if id == "" {
		id = mode
		if mode != "live" {
			id += "-" + time.Now().UTC().Format("20060102T150405.000000000Z")
		}
	}
	if !api.ValidRun.MatchString(id) || (id == "live" && mode != "live") {
		return errors.New("invalid or reserved run ID")
	}
	cp := storage.Checkpoint{State: core.NewState(id)}
	if db != nil {
		cp, err = db.Start(ctx, id, mode)
		if err != nil {
			return err
		}
	}
	slog.Info("starting", "run_id", id, "mode", mode, "persistent", db != nil)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ch := make(chan core.Input, 128)
	done := make(chan error, 1)
	go func() {
		defer close(ch)
		if mode == "live" {
			opts := feed.Options{AIS: ais, PelyrKey: os.Getenv("PELYR_KEY"), OntarioKey: os.Getenv("ONTARIO511_KEY"), Region: cfg.Region}
			src := ctx
			if duration > 0 {
				var stop context.CancelFunc
				src, stop = context.WithTimeout(ctx, duration)
				defer stop()
			}
			err := opts.Stream(src, ch)
			if errors.Is(err, context.DeadlineExceeded) && src.Err() != nil {
				err = nil
			}
			done <- err
		} else {
			done <- s.Stream(ctx, speed, ch)
		}
	}()
	engine := core.Engine{State: cp.State, Config: cfg}
	if err := consume(ctx, &engine, db, cp.Revision, ch, quiet); err != nil {
		return err
	}
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"summary": true, "run_id": id, "as_of": engine.Now, "cursor": engine.Cursor, "vessels": len(engine.Tracks), "score": s.Score(engine.State), "feed_updates": engine.Feeds})
}

// The writer owns all mutable domain state. A failed commit stops ingestion.
// A restart reads only the last successful checkpoint, never speculative changes.
func consume(ctx context.Context, e *core.Engine, db *storage.DB, revision int64, ch <-chan core.Input, quiet bool) error {
	var batch storage.Batch
	var count int
	enc := json.NewEncoder(os.Stdout)
	flush := func() error {
		if count == 0 {
			return nil
		}
		if db != nil {
			write, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			defer cancel()
			if err := db.Commit(write, e.State, revision, batch); err != nil {
				return err
			}
			revision++
		}
		if !quiet {
			for _, ev := range batch.Events {
				if err := enc.Encode(ev); err != nil {
					return err
				}
			}
		}
		count = 0
		batch = storage.Batch{}
		return nil
	}
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if err := flush(); err != nil {
				return err
			}
		case in, ok := <-ch:
			if !ok {
				return flush()
			}
			fix, events := e.Apply(in)
			if fix != nil {
				batch.Fixes = append(batch.Fixes, *fix)
			}
			batch.Events = append(batch.Events, events...)
			count++
			if count >= 128 {
				if err := flush(); err != nil {
					return err
				}
			}
		}
	}
}

func serve(ctx context.Context, addr string, d api.Reader) error {
	srv := &http.Server{Addr: addr, Handler: api.New(d), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute}
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	slog.Info("serving", "address", addr)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(stop)
	}
}
