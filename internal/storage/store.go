// Package storage maintains a transactional event log and a resumable
// checkpoint per run. A stale writer must reload instead of losing a commit.
package storage

import (
	"context"
	_ "embed"
	"errors"
	"time"

	"github.com/Leosly7663/BurtingtonLiftTracker/internal/core"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed 001_initial.sql
var initial string

type DB struct{ pool *pgxpool.Pool }

func Open(ctx context.Context, url string) (*DB, error) {
	p, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	err = pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(7663421)"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "CREATE TABLE IF NOT EXISTS tracker_migrations(version integer PRIMARY KEY)"); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "INSERT INTO tracker_migrations VALUES(1) ON CONFLICT DO NOTHING")
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		_, err = tx.Exec(ctx, initial)
		return err
	})
	if err != nil {
		p.Close()
		return nil, err
	}
	return &DB{p}, nil
}
func (d *DB) Close()                         { d.pool.Close() }
func (d *DB) Ping(ctx context.Context) error { return d.pool.Ping(ctx) }

type Checkpoint struct {
	State    core.State
	Revision int64
	Mode     string
	Updated  time.Time
}

func (d *DB) Load(ctx context.Context, run string) (cp Checkpoint, err error) {
	err = d.pool.QueryRow(ctx, "SELECT state,revision,mode,updated_at FROM tracker_runs WHERE id=$1", run).Scan(&cp.State, &cp.Revision, &cp.Mode, &cp.Updated)
	return
}
func (d *DB) Start(ctx context.Context, run, mode string) (Checkpoint, error) {
	tag, err := d.pool.Exec(ctx, "INSERT INTO tracker_runs(id,mode,state) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING", run, mode, core.NewState(run))
	if err != nil {
		return Checkpoint{}, err
	}
	cp, err := d.Load(ctx, run)
	if err != nil {
		return cp, err
	}
	if tag.RowsAffected() == 0 && (mode != "live" || cp.Mode != mode) {
		return cp, errors.New("run already exists, use a fresh --run ID")
	}
	return cp, nil
}

type Batch struct {
	Fixes  []core.Position
	Events []core.Event
}

func (d *DB) Commit(ctx context.Context, st core.State, revision int64, b Batch) error {
	return pgx.BeginFunc(ctx, d.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE tracker_runs SET state=$1,revision=revision+1,updated_at=now() WHERE id=$2 AND revision=$3", st, st.Run, revision)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errors.New("concurrent run writer, reload checkpoint")
		}
		var q pgx.Batch
		for _, p := range b.Fixes {
			q.Queue(`INSERT INTO positions VALUES($1,$2,$3,ST_SetSRID(ST_MakePoint($4,$5),4326),$6)
    ON CONFLICT DO NOTHING`, st.Run, p.MMSI, p.At, p.Lon, p.Lat, p)
		}
		for _, ev := range b.Events {
			q.Queue("INSERT INTO events VALUES($1,$2,$3,$4,$5)", st.Run, ev.Cursor, ev.At, ev.Type, ev)
		}
		if q.Len() == 0 {
			return nil
		}
		return tx.SendBatch(ctx, &q).Close()
	})
}
func (d *DB) Events(ctx context.Context, id string, after int64, limit int) ([]core.Event, error) {
	rows, err := d.pool.Query(ctx, `SELECT payload FROM events WHERE run_id=$1 AND cursor_id>$2 ORDER BY cursor_id LIMIT $3`, id, after, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[core.Event])
}
func (d *DB) Positions(ctx context.Context, id, mmsi string, from, to time.Time, limit int) ([]core.Position, error) {
	rows, err := d.pool.Query(ctx, `SELECT observation FROM positions WHERE run_id=$1 AND mmsi=$2 AND observed_at>=$3 AND observed_at<$4 ORDER BY observed_at LIMIT $5`, id, mmsi, from, to, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[core.Position])
}

type Run struct {
	ID      string    `json:"run_id"`
	Mode    string    `json:"mode"`
	Updated time.Time `json:"updated"`
}

func (d *DB) Runs(ctx context.Context) ([]Run, error) {
	rows, err := d.pool.Query(ctx, "SELECT id,mode,updated_at FROM tracker_runs ORDER BY updated_at DESC LIMIT 100")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Run])
}
