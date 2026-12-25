# Maritime Traffic Monitor

A cloud-native application for tracking, visualizing and analyzing vessel traffic within configurable geographical regions using Automatic Identification System (AIS) data.

The initial deployment will focus on Hamilton Harbour and western Lake Ontario, with support for additional regions.

## Open the dashboard

HarbourWatch combines a local vessel map, bridge forecasts, road reports, vessel playback, a searchable event log and a monitoring screen. Start a read-only demo with Go 1.26+, Node 24 and pnpm 11 from the repository root.

```powershell
pnpm --dir web install --frozen-lockfile
pnpm --dir web build
go run ./cmd/tracker serve --demo
```

Open [HarbourWatch](http://127.0.0.1:8080/). The demo uses synthetic data, ignores `DATABASE_URL` and needs no external services. The July scenario is paused during an inbound approach. The monitoring screen measures the running API. **Bridge position is unknown. Do not use forecasts for navigation.**

With Docker, `docker compose up -d --build` includes the dashboard in the API image. Create a run as shown below to populate it. Add `--profile monitoring` before `up` for Prometheus and Grafana. See the [dashboard guide](docs/dashboard.md) for development, interpreting metrics and testing.

## Try the Go backend

Replay twelve hours around Burlington Canal with a virtual clock. The default simulation needs no database, internet connection or credentials once the executable is built.

```powershell
go build -o tracker.exe ./cmd/tracker
.\tracker.exe simulate --scenario harbour-day --speed 0 --quiet
.\tracker.exe replay --file testdata/inbound.csv
```

The default scenario includes eight vessels, five passages and two cancelled approaches. Omit `--quiet` to inspect events. To keep the results in PostGIS and explore them through HTTP, run the following with Docker Compose.

```powershell
docker compose up -d --build
$run = "demo-$([DateTime]::UtcNow.Ticks)"
docker compose run --rm api simulate --run $run --quiet
Invoke-RestMethod "http://127.0.0.1:8080/v1/events?run_id=$run"
```

See the [backend guide](docs/backend.md) for Windows setup, live feeds, replay formats, API queries and forecast assumptions. The backend estimates lift windows. Actual bridge position is unknown. Do not use it for navigation.

## Product goals

- Live vessel positions, headings, speeds and identification.
- Historical vessel trajectories and route playback.
- Configurable monitoring zones and entry/exit alerts.
- Traffic density heatmaps and vessel activity analytics.
- Optional integration with a locally operated AIS receiving station.

## Technology Stack

```text
Layer	Technology
Frontend	React, TypeScript
Mapping	MapLibre GL JS, deck.gl
Backend	Go, Gin
Database	PostgreSQL, PostGIS
Real-time communication	WebSockets
Analytics	Python
Containerization	Docker
Infrastructure	AWS, Terraform
CI/CD	GitHub Actions
Observability	JSON logs, Prometheus, Grafana
Optional edge device	Raspberry Pi, RTL-SDR
```


## Architecture
```mermaid
flowchart TD
    A[AIS API / Local Receiver / Historical Replay] --> B[Go Ingestion Service]
    B --> C[Event Processing]
    C --> D[(PostgreSQL + PostGIS)]
    C --> E[Geofence and Alert Engine]
    C --> F[Live Vessel State]
    D --> G[REST API + WebSockets]
    E --> G
    F --> G
    G --> H[React + MapLibre Dashboard]
    D --> I[Python Analytics]
    I --> G
```
Start with a modular Go backend and separate ingestion, processing, persistence and API responsibilities. Introduce a message broker (NATS or Redis Streams) and independently deployed services only when justified by scale.

## Data Sources

- [Open Waters](https://openwaters.io/api/ais/) and [Pelyr](https://dashboard.pelyr.com/en/docs/stream/) provide interchangeable live AIS sources.
- [HOPA Ports](https://www.hopaports.ca/locations/port-of-hamilton/vessel-tracking/) publishes port calls. Hamilton, Burlington and Ontario 511 supply road context.
- Marine Cadastre — historical AIS datasets for development and playback.
- AISHub — contributor-based live AIS network.
- VT Explorer — commercial regional AIS feeds.
- Local AIS receiver — optional direct reception using an RTL-SDR and marine VHF antenna.

Use interchangeable data adapters. Verify regional coverage, data access and licensing before production deployment. This application is not intended for navigation.

## Development Roadmap

- [x] Build the simulation, historical importers and automated crossing tests.
- [x] Add Go ingestion, PostGIS storage, Docker Compose, REST and WebSockets.
- [x] Add initial crossing, lift and road events.
- [ ] Validate local coverage and calibrate forecasts against observed lift times.
- [x] Render the map, vessel details and historical playback.
- [x] Add API metrics, service health, event inspection and a Grafana dashboard.
- [ ] Extend geofences, alerts, spatial queries and traffic analytics.
- [ ] Add CI/CD, AWS deployment with Terraform and OpenTelemetry tracing.
- [ ] Integrate an optional edge receiver and explore predictive analytics.

## Learning Objectives

Go concurrency and networking, geospatial databases, event-driven architecture, real-time data pipelines, cloud infrastructure as code, observability and edge-to-cloud integration.
