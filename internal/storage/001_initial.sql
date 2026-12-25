CREATE EXTENSION IF NOT EXISTS postgis;

-- The JSON checkpoint includes recent motion samples and all current projections.
-- It is advanced atomically with the corresponding events and position history.
CREATE TABLE IF NOT EXISTS tracker_runs (
  id text PRIMARY KEY,
  mode text NOT NULL CHECK (mode IN ('live','replay','simulate')),
  revision bigint NOT NULL DEFAULT 0,
  state jsonb NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS positions (
  run_id text NOT NULL REFERENCES tracker_runs(id) ON DELETE CASCADE,
  mmsi text NOT NULL,
  observed_at timestamptz NOT NULL,
  point geometry(Point,4326) NOT NULL,
  observation jsonb NOT NULL,
  PRIMARY KEY(run_id,mmsi,observed_at)
);
CREATE INDEX IF NOT EXISTS positions_spatial ON positions USING gist(point);
CREATE INDEX IF NOT EXISTS positions_by_time ON positions(run_id,observed_at);

CREATE TABLE IF NOT EXISTS events (
  run_id text NOT NULL REFERENCES tracker_runs(id) ON DELETE CASCADE,
  cursor_id bigint NOT NULL,
  event_time timestamptz NOT NULL,
  kind text NOT NULL,
  payload jsonb NOT NULL,
  PRIMARY KEY(run_id,cursor_id)
);
CREATE INDEX IF NOT EXISTS events_by_kind ON events(run_id,kind,event_time);

CREATE OR REPLACE VIEW latest_vessels AS
 SELECT r.id AS run_id,v.key AS mmsi,v.value->'latest' AS vessel
 FROM tracker_runs r CROSS JOIN LATERAL jsonb_each(r.state->'tracks') v;

CREATE OR REPLACE VIEW current_road_incidents AS
 SELECT r.id AS run_id,i.key AS incident_id,i.value AS incident,
  ST_SetSRID(ST_GeomFromGeoJSON(i.value->'geometry'),4326) AS geom
 FROM tracker_runs r CROSS JOIN LATERAL jsonb_each(r.state->'roads') i;
