# HarbourWatch

![Harbour overview showing ten synthetic vessels and Oak's estimated 14:50 lift](overview.png)

## Local demo

The Go server embeds the React and TypeScript dashboard at build time. With Go 1.26+, Node 24 and pnpm 11, run these commands from the repository root.

```powershell
pnpm --dir web install --frozen-lockfile
pnpm --dir web build
go build -o tracker.exe ./cmd/tracker
.\tracker.exe serve --demo
```

Open [the dashboard](http://127.0.0.1:8080/). The server reads a fixed synthetic snapshot from July 14, 2026 at 14:46 Toronto time. It uses the crossing engine and a variation on the seeded harbour day with extra AIS reports. No live feeds or database connections are opened. The demo run stays paused while HTTP and WebSocket metrics reflect real activity. Stop with Ctrl+C.

To use Docker without installing Go or Node, build the same application with the multi-stage Dockerfile.

```powershell
docker build -t harbourwatch .
docker run --rm -p 127.0.0.1:8080:8080 harbourwatch serve --demo --listen :8080
```

## Saved and live runs

Use [the backend guide](backend.md) for database configuration, capturing live reports and importing historical data. For a local persisted simulation, stop any other server on port 8080 and run the following.

```powershell
docker compose up -d --build
docker compose run --rm api simulate --quiet
```

The dashboard selects the run named `live` when available, then the most recently updated run. Pick another run in the header or open `/?run_id=RUN_ID#events`. The selector shows the 100 most recently updated runs. An empty database shows a waiting screen. Use [Monitoring](http://127.0.0.1:8080/#monitoring) to inspect the API before ingestion starts.

- **Overview** shows latest reports, counts for the selected run and the next estimated lift. Select a marker, table row or count to inspect details. Use Layers to see vessel names and filter stationary vessels. A speed below 0.5 knots counts as stationary. A fix older than six minutes on the run clock is marked stale. Missing speed stays unknown.
- **Vessels** searches by vessel name, MMSI, type and destination. Select a vessel to inspect its position, attribution and history. The player steps through the first 10,000 recorded fixes, one every half second. The track breaks at gaps over six minutes. The track is a snapshot taken when the panel opens.
- **Event log** starts at the latest 200 events. Expand an entry to see its complete payload. Filters search loaded events. Load older pages as needed.
- **Monitoring** shows process uptime, HTTP volume, mean response time, errors, open WebSockets, storage and source status. The time series shows the last 30 one-minute buckets. API counters span all runs and reset on restart.

All run times display in Toronto time. Live ingestion is flagged when more than a minute passes without a commit. Source status uses the last successful contact. An AIS contact over two minutes old is marked delayed. The thresholds for HOPA, Hamilton or Burlington, and Ontario 511 are 30, 10 and 4 minutes respectively. Only sources with a recorded success appear. Check vessel timestamps separately. Replay, simulation and demo ages use the run clock. These display thresholds are independent of engine flags.

**The bridge position is unknown.** Vessel passages, road reports and forecast windows cannot establish whether the bridge is raised. Do not use the dashboard for navigation or safety decisions.

## Observability

The browser polls vessel projections and health every 15 seconds, metrics every 10 seconds and the run list every 30 seconds. It also refreshes on event notifications, reconnecting with the last cursor. A failed refresh keeps the last good reading visible with a warning. Changing runs resets the displayed data.

The API exposes [JSON metrics](http://127.0.0.1:8080/v1/metrics) and [Prometheus metrics](http://127.0.0.1:8080/metrics). Each registered REST route reports requests, HTTP 4xx and 5xx responses combined, and total response time in seconds. Route templates keep run IDs, MMSIs and query strings out of metric labels. Asset requests, metric scrapes and WebSockets are excluded from request counters. A separate gauge tracks open WebSockets. The API logs server errors and requests taking at least one second to stderr as JSON.

Enable the optional local monitoring services with the following command.

```powershell
docker compose --profile monitoring up -d --build
```

[Prometheus](http://127.0.0.1:9090/targets) scrapes the API every 15 seconds. [Grafana](http://127.0.0.1:3000/) opens the HarbourWatch API dashboard. Sign in with `admin` and the development password `tracker_local`, or set `GRAFANA_PASSWORD` in the ignored `.env` before startup. Allow a few scrapes for rates and send requests to see traffic. Scrape status indicates whether Prometheus can read the metrics endpoint. Use the in-app health screen to check storage and ingestion.

The [scrape config](../monitoring/prometheus.yml) and [Grafana dashboard](../monitoring/dashboard.json) are version controlled. For changes, see the [Prometheus guide](https://prometheus.io/docs/prometheus/latest/getting_started/) and [Grafana provisioning reference](https://grafana.com/docs/grafana/latest/administration/provisioning/). Stop all services with `docker compose --profile monitoring down`. The named database and metrics volumes persist. Keep the unauthenticated tracker and metrics endpoints on loopback for local use.

## Development and verification

For hot reload, run `go run ./cmd/tracker serve --demo` and `pnpm --dir web dev` in separate terminals. Vite proxies the API and WebSocket routes to port 8080. Set `TRACKER_API` to a different local HTTP origin before starting Vite to change the target. A Go-only checkout can still build the API and ingestion commands. Rebuild the frontend before compiling Go to embed UI changes.

```powershell
pnpm --dir web test
pnpm --dir web build
go test ./...
go vet ./...
docker compose --profile monitoring config --quiet
```

The local basemap needs WebGL. The vessel list and event log remain available without it. The 24 vector tiles in `web/public/map` are a Hamilton Harbour extract from [OpenFreeMap](https://openfreemap.org/quick_start/) build `20261220_080001_pt`, © [OpenMapTiles](https://openmaptiles.org/), data © [OpenStreetMap contributors](https://www.openstreetmap.org/copyright) under [ODbL 1.0](https://opendatacommons.org/licenses/odbl/1-0/). The tile files retain the original vector data at zoom levels 10, 11 and 12. The local style uses the disjoint x ranges to serve them as `{x}-{y}.pbf`. No map key or runtime tile service is required.
