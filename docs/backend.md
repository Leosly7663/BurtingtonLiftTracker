# Burlington ingestion service

The tracker has one Go executable. Its `simulate`, `replay` and `live` commands write observations into the same engine. The `serve` command reads committed results from PostgreSQL. Use `serve --demo` for a read-only in-memory example. The [dashboard guide](dashboard.md) covers building and opening the web interface. Run the API in parallel with any number of **distinct** runs. Only one writer can advance a particular run safely.

## Windows quick start

Use the local `tracker.exe` if already built. For a source checkout, install [Go](https://go.dev/dl/) 1.26 or newer and run these commands in PowerShell from the repository root.

```powershell
go build -o tracker.exe ./cmd/tracker
.\tracker.exe simulate --scenario harbour-day --seed 42 --speed 0 --quiet
.\tracker.exe replay --file testdata/inbound.csv
.\tracker.exe replay --file testdata/outbound.geojson --speed 120
```

With `DATABASE_URL` unset, these commands run entirely in memory. Events are newline-delimited JSON on stdout, followed by a summary. Logs go to stderr. Use `--quiet` for the summary alone. A speed of zero skips sleeps, one follows the original timeline and 120 advances two simulated minutes every second. A replay ends at its last observation. A final pending forecast may still be visible there.

The 12-hour July scenario uses synthetic names and identifiers. Five vessels pass, one turns away, one stops transmitting and one remains anchored. Two cargo movements overlap. One gap lasts 289 seconds and one vessel slows down after its first forecast. The score compares the first predicted crossing time with each scripted passage. For the defaults, expect five detected passages, no misses, no false passages and two cancelled approaches. These synthetic results measure the crossing algorithm. They do not establish real lift accuracy.

## Start the local API and database

[Docker Desktop](https://www.docker.com/products/docker-desktop/) with Linux containers and Compose can build the service without a host Go installation. The development database uses a named volume. The unauthenticated API and database ports bind to loopback. Change the development password with a URL-safe `POSTGRES_PASSWORD` before first initialization if needed.

```powershell
docker compose up -d --build
$run = "demo-$([DateTime]::UtcNow.Ticks)"
docker compose run --rm api simulate --run $run --quiet
$base = 'http://127.0.0.1:8080'
(Invoke-RestMethod "$base/v1/crossings?run_id=$run").items
(Invoke-RestMethod "$base/v1/events?run_id=$run").items |
    Select-Object cursor,at,type,entity_id,confidence
Invoke-RestMethod "$base/health?run_id=$run"
```

For a replay using host files, bind the source directory read-only.

```powershell
docker compose run --rm -v "${PWD}/testdata:/samples:ro" api replay --file /samples/inbound.csv
docker compose run --rm api live --ais openwaters --duration 2m
docker compose down
```

Alternatively, start only the database with `docker compose up -d db` and set the following variable in **each** PowerShell terminal that needs persistence. The same variable works with an existing PostGIS-capable database. On first connection the service applies embedded migrations, including `CREATE EXTENSION IF NOT EXISTS postgis`.

```powershell
$env:DATABASE_URL = 'postgresql://tracker:tracker_local@127.0.0.1:5432/tracker?sslmode=disable'
.\tracker.exe serve
```

In another terminal with the same database setting, run `.\tracker.exe live --ais openwaters`. Stop with Ctrl+C. Use `--duration 30s` for a short capture. The default live run resumes on restart. Simulation and file replay create fresh run IDs by default. Reusing their IDs is rejected to protect previous results.

## Read data and resume events

All routes use GET. Supply `?run_id=...` to select a run. The default is `live` with PostgreSQL and `harbour-day` in demo mode. Run timestamps use RFC 3339. Positions use decimal degrees, knots and degrees true.

| Route | Response |
| --- | --- |
| `/` | Embedded HarbourWatch dashboard when built |
| `/health` | Database status, run clock, last commit and last successful contact per source |
| `/metrics` | Prometheus exposition for this API process |
| `/v1/metrics` | Uptime, open WebSockets, counters by route and 30 one-minute buckets, with minutes since the Unix epoch |
| `/v1/runs` | Up to 100 most recently updated runs |
| `/v1/vessels` | Latest fix and known identity per MMSI |
| `/v1/vessels/{mmsi}/positions` | Chronological fixes with optional inclusive `from`, exclusive `to` and `limit` up to 10,000 |
| `/v1/port-calls` | Expected arrivals, vessels in port and departures, with the corresponding `port_time` |
| `/v1/crossings` | Predicted, completed and cancelled passages with direction, initial ETA and revised ETA |
| `/v1/bridge/predictions` | Current disruption windows and an explicit unknown physical bridge position |
| `/v1/roads` | Municipal restrictions, permits and optional highway reports |
| `/v1/events` | Ordered events strictly after `after`, with a page `limit` up to 1,000 |
| `/v1/ws` | WebSocket delivering the same event objects from the specified `after` cursor onward |

Read a snapshot, then open `ws://127.0.0.1:8080/v1/ws?run_id=live&after=0` with the snapshot cursor replacing zero. Save the last processed cursor per run. Reconnect with that value to recover intervening events. With zero, clients can watch the entire event history, including completed simulations. Each event includes `id`, `cursor`, `run_id`, `version`, `type`, `at`, `source`, `entity_id`, `confidence` and `details`. The stream carries domain transitions. Poll the vessel endpoints for individual movement fixes.

The writer commits up to 128 inputs or 250 ms of work per transaction. PostgreSQL stores an indexed spatial position history, a run checkpoint and an append-only event log. The checkpoint holds the latest vessel, port, crossing, forecast and road projections plus recent motion samples. WebSockets read the committed log in cursor order. Restarting restores the last committed state. Across a network outage, intermediate AIS fixes may be missing.

## Forecast interpretation

1. A first fix emits `vessel.discovered`. A port schedule can emit `port_call.expected` or `port_call.updated`. The tracker links a normalized vessel name only when it identifies a single MMSI. Port schedules cannot establish bridge passage times.
2. Three fixes must approach the canal along its axis at a closing speed of at least 0.5 m/s. The ETA must fall within `--horizon 30m`. This produces `crossing.predicted`. The provisional gate is centred at 43.299167 N, 79.795283 W along the channel axis of 55.24 degrees, based on [bridge location](https://nis.ccg-gcc.gc.ca/public/rest/messages/en/message/142795) and [pier lights](https://www.notmar.gc.ca/publications/list-lights/inland-waters/iwvolumee.pdf#page=69).
3. A track segment crossing the 120 m gate within `--gap 6m` produces `crossing.completed` with an interpolated passage time. A departure from the corridor, reversal or stale signal can produce `crossing.cancelled`. Bad jumps above 25 m/s are rejected. Older reports may enter history without regressing live state.
4. Commercial AIS types 60–89 produce `bridge.lift.predicted` with a provisional `--lead 10m` and a 30–60 minute window. Types 36 and 37 produce `bridge.lift.possible` at the next local half-hour slot, allowing 5–10 minutes. Overlapping windows of the same confidence are combined. Membership changes or timing changes of at least two minutes produce `bridge.prediction.updated`. Withdrawals produce `bridge.prediction.cancelled`. Elapsed windows age out automatically.
5. `road.incident.changed` describes a separate road report, including clearance. A permit, a QEW incident or a predicted vessel passage cannot confirm actual bridge status.

Use Toronto local dates for the provisional season from `--season-start 0315` to `--season-end 1231`. Adjust these for published operating changes. Timing ranges use [Public Services and Procurement Canada guidance](https://www.canada.ca/en/public-services-procurement/services/infrastructure-buildings/bridges-docks-dams/burlington-bridge.html). The lead time, corridor and motion thresholds are engineering assumptions. Accurate calibration needs independently timestamped lift observations. **Never use this service for navigation or safety decisions.**

## Inputs and coverage

| Source | Access and handling |
| --- | --- |
| [Open Waters](https://openwaters.io/api/ais/) | Default server-sent event stream with an initial snapshot and bounded reconnects. Regional coverage can change, particularly [after January 1, 2027](https://openwaters.io/updates/ais-coverage-is-changing/). |
| [Pelyr](https://dashboard.pelyr.com/en/docs/stream/) | Set `PELYR_KEY` and use `live --ais pelyr`. The alternate WebSocket feed is opt-in. Local coverage depends on its receivers and plan. |
| [HOPA Ports](https://www.hopaports.ca/locations/port-of-hamilton/vessel-tracking/) | Public HTML tables every 15 minutes. Undesignated timestamps are interpreted in Toronto time. A layout failure leaves the previous snapshot intact. |
| [Hamilton permits](https://services1.arcgis.com/DkpbFZAaJs7sZX2x/arcgis/rest/services/Active_Temporary_Full_Road_Closure_Permit/FeatureServer/0) and [Burlington closures](https://services1.arcgis.com/xbWF6o8qyXoMFa8L/arcgis/rest/services/RoadClosures_public/FeatureServer/1) | ArcGIS GeoJSON every five minutes. Dates, status and geometry are preserved. Reports can include planned work. |
| [Ontario 511](https://511on.ca/help/endpoint/event) | Set `ONTARIO511_KEY` to poll the traffic event endpoint every two minutes. |

Use environment variables for credentials. Compose also reads a local ignored `.env` file. Keep captured data private and retain attribution. Review [Open Waters source terms](https://openwaters.io/ais/faq/license/) and [Pelyr terms](https://pelyr.com/stream-terms) before any redistribution or public deployment. A healthy stream with no recent local vessel reports is possible. Check `observed_at` separately from feed contact time.

### Historical imports

The default region is 43.20–43.40 N and 79.90–79.65 W. Imports sort in-region records in memory. Split large archives into manageable files.

- [MarineCadastre CSV](https://coast.noaa.gov/data/marinecadastre/ais/data-dictionary.pdf) accepts both legacy and snake_case headers. Time without a zone is UTC. Coverage in Canadian waters is limited.
- [Open Waters GeoJSON](https://openwaters.io/api/ais/) accepts a track feature or collection with point or line geometry, MMSI and aligned `times`. Use `interval=1m` or finer and split truncated results. Track files often omit vessel type. For a single known cargo ship, use `replay --file voyage.geojson --vessel-type 70`. Omit the flag if unsure. Unknown classes can produce passage events without lift forecasts. Use `--pass-under` only for a single vessel independently known to clear the lowered bridge. Water draught cannot provide this information.
- Both files under `testdata` are synthetic format examples. They contain no provider captures.

## Verification

```powershell
go test ./...
go vet ./...
docker compose config --quiet
```

Set `TEST_DATABASE_URL` to a separate test database with PostGIS available and run `go test -count=1 ./...` to include migrations, spatial storage, duplicate handling, rollback, recovery, API isolation and WebSocket delivery. The integration test removes its own run and leaves the schema installed. Other tests run offline and include seeded replay, source parsing, state restoration and forecast boundaries.
