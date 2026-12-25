import { lazy, Suspense, useEffect, useState } from 'react'
import {
  ArrowLeftRight, ArrowRight, ChevronRight, CircleHelp, Clock3, Construction, Info, MapPin,
  MoveDownLeft, MoveUpRight, Navigation, Sailboat, Ship, ShipWheel,
} from 'lucide-react'
import { request } from './api.ts'
import { age, angle, confidenceWindow, date, motion, name, relative, resolveName, speed, time, vesselType } from './model.ts'
import type { Prediction, Snapshot, Vessel } from './model.ts'
import { Badge, Drawer, Empty, SearchBox, Select, Stat, ViewAll } from './ui.tsx'
import { Events } from './Events.tsx'
import illustration from './bridge.svg'

const HarbourMap = lazy(() => import('./HarbourMap.tsx'))

function ShipName({ vessel }: { vessel: Vessel }) {
  const type = vesselType(vessel)
  const small = ['Sailing', 'Pleasure craft'].includes(type)
  const Icon = small ? Sailboat : type === 'Tug' ? ShipWheel : Ship
  const color = small ? 'violet' : type === 'Tanker' ? 'orange' : type === 'Cargo' ? 'blue' : 'green'
  return <span className="ship-name"><span className={'tile ' + color}><Icon /></span>
    <span><strong>{name(vessel)}</strong><small>{vessel.mmsi}</small></span></span>
}

function VesselList({ snapshot, select, compact = false }: {
  snapshot: Snapshot; select: (v: Vessel) => void; compact?: boolean
}) {
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState('')
  const { vessels, asOf } = snapshot
  const matches = vessels.filter(v => (!filter || filter === motion(v, asOf)) &&
    [name(v), v.mmsi, vesselType(v), v.destination].join(' ').toLowerCase().includes(query.trim().toLowerCase()))
  return <section className="card">
    <div className="card-title">
      <h2>{compact ? 'Tracked vessels' : 'Vessels'} <span className="count">{matches.length}</span></h2>
      {compact ? <ViewAll href="#vessels" /> : <div className="filters">
        <SearchBox label="Search vessel or MMSI" value={query} onChange={setQuery} />
        <Select label="Filter by movement" value={filter} onChange={setFilter}>
          <option value="">All statuses</option>
          {['Underway', 'Stationary', 'Stale', 'Unknown'].map(s => <option key={s}>{s}</option>)}
        </Select>
      </div>}
    </div>
    <div className="scroll">
      <table className="vessel-table">
        <thead><tr><th>Vessel</th><th className="optional">Type</th><th>Status</th><th>Speed</th>
          {!compact && <><th>Course</th><th>Destination</th></>}<th className="optional">Last fix</th><th /></tr></thead>
        <tbody>{(compact ? matches.slice(0, 5) : matches).map(v => {
          const status = motion(v, asOf)
          return <tr key={v.mmsi} onClick={() => select(v)}>
            <td><button onClick={e => { e.stopPropagation(); select(v) }}><ShipName vessel={v} /></button></td>
            <td className="optional">{vesselType(v)}</td>
            <td><Badge color={status === 'Underway' ? 'green' : status === 'Stale' ? 'orange' : 'grey'}>{status}</Badge></td>
            <td>{speed(v)}</td>
            {!compact && <><td>{angle(v.course)}</td><td>{v.destination || '—'}</td></>}
            <td className="optional" title={date(v.observed_at) + ' ' + time(v.observed_at) + ' ET'}>{relative(v.observed_at, asOf)}</td>
            <td><ChevronRight size={16} /></td>
          </tr>
        })}</tbody>
      </table>
    </div>
    {!matches.length && <Empty>{vessels.length ? 'No vessels match these filters.' : 'No positions received in this run.'}</Empty>}
  </section>
}

function PortCalls({ snapshot }: { snapshot: Snapshot }) {
  return <section className="card">
    <div className="card-title"><h2>Port calls <span className="count">{snapshot.calls.length}</span></h2></div>
    {snapshot.calls.length ? <div className="scroll"><table>
      <thead><tr><th>Vessel</th><th>Berth</th><th>Status</th><th>Port time (ET)</th><th>Source</th></tr></thead>
      <tbody>{snapshot.calls.map(call => <tr key={call.id}><td>{call.name}</td><td>{call.berth || '—'}</td>
        <td>{call.status.replaceAll('_', ' ')}</td><td>{date(call.port_time)} · {time(call.port_time)}</td><td>{call.source}</td></tr>)}</tbody>
    </table></div> : <Empty>No port calls reported.</Empty>}
  </section>
}

function VesselDetail({ run, vessel }: { run: string; vessel: Vessel }) {
  const [track, setTrack] = useState<Vessel[]>([])
  const [error, setError] = useState(false)
  const [index, setIndex] = useState<number>()
  const [play, setPlay] = useState(false)
  useEffect(() => {
    const ctl = new AbortController()
    const path = '/v1/vessels/' + vessel.mmsi + '/positions?limit=10000&run_id=' + encodeURIComponent(run)
    request<{ items: Vessel[] }>(path, ctl.signal)
      .then(page => setTrack(page.items))
      .catch(() => { if (!ctl.signal.aborted) setError(true) })
    return () => ctl.abort()
  }, [run, vessel.mmsi])
  useEffect(() => {
    if (!play) return
    if (index == null || index >= track.length - 1) { setPlay(false); return }
    const timer = setTimeout(() => setIndex(index + 1), 500)
    return () => clearTimeout(timer)
  }, [index, play, track])
  const fix = index != null ? track[index] : vessel
  return <>
    <ShipName vessel={vessel} />
    <Suspense fallback={<Empty>Loading track…</Empty>}>
      <HarbourMap vessels={[fix]} asOf={fix.observed_at} track={track} select={() => {}} openBridge={() => {}} />
    </Suspense>
    {error ? <p role="alert">Position history unavailable.</p> : track.length > 1 && <>
      <div className="playback">
        <button className="button" onClick={() => {
          if (index == null || index >= track.length - 1) setIndex(0)
          setPlay(!play)
        }}>{play ? 'Pause' : 'Play'}</button>
        <input aria-label="Position history" type="range" min="0" max={track.length - 1} value={index ?? track.length - 1}
          onChange={e => { setPlay(false); setIndex(Number(e.target.value)) }} />
        <button className="text-button" onClick={() => { setPlay(false); setIndex(undefined) }}>Latest</button>
      </div>
      <small>{track.length === 10000 ? 'First 10,000' : track.length} recorded fixes · {index != null ? 'Playback' : 'Last report'}</small>
    </>}
    <dl className="details">
      <dt>Observed (ET)</dt><dd>{date(fix.observed_at)} · {time(fix.observed_at)}</dd>
      <dt>Vessel type</dt><dd>{vesselType(vessel)}</dd>
      <dt>Speed</dt><dd>{speed(fix)}</dd><dt>Course / heading</dt><dd>{angle(fix.course)} / {angle(fix.heading)}</dd>
      <dt>Position</dt><dd>{fix.latitude.toFixed(5)}, {fix.longitude.toFixed(5)}</dd>
      <dt>Destination</dt><dd>{vessel.destination || 'Unknown'}</dd>
      <dt>Source</dt><dd>{fix.source}</dd>
    </dl>
    <p>{fix.attribution}</p>
  </>
}

function Forecast({ value, snapshot }: { value: Prediction; snapshot: Snapshot }) {
  const crossings = value.crossing_ids.map(id => snapshot.crossings.find(c => c.id === id))
  const minutes = Math.ceil(age(snapshot.asOf, value.estimated_start) / 60)
  const start = minutes > 0 ? 'Next estimated lift' : 'Estimated lift start'
  return <div className="forecast">
    <div className="forecast-line"><span>{start}</span><Badge color={value.confidence === 'likely' ? 'orange' : 'grey'}>{value.confidence}</Badge></div>
    <div className="forecast-clock"><strong>{time(value.estimated_start)} <small>ET</small></strong>
      {date(value.estimated_start) !== date(snapshot.asOf) ? date(value.estimated_start) : minutes > 0 && <span>in {minutes} min</span>}</div>
    <div className="forecast-line"><span><Clock3 />Duration</span><b>{confidenceWindow(value)}</b></div>
    <div className="forecast-line"><span><Ship />{crossings.length === 1 ? 'Vessel' : 'Vessels'}</span>
      <b>{crossings.map(c => c ? resolveName(snapshot.vessels, c.mmsi) + ' · ' + c.direction : 'Unknown').join(', ')}</b></div>
  </div>
}

function BridgeCard({ snapshot, open }: { snapshot: Snapshot; open: () => void }) {
  return <section className="card bridge-card">
    <div className="card-title"><h2>Burlington Lift Bridge</h2><button className="quiet" aria-label="About lift forecasts" onClick={open}><Info /></button></div>
    <img src={illustration} alt="" className="bridge-art" />
    {snapshot.forecasts.length ? <Forecast value={snapshot.forecasts[0]} snapshot={snapshot} />
      : <Empty>No active lift forecast.<br />Physical bridge position is unknown.</Empty>}
    <button className="bridge-action" onClick={open}>View bridge details <ArrowRight /></button>
  </section>
}

function BridgeDetail({ snapshot }: { snapshot: Snapshot }) {
  return <>
    <div className="notice"><CircleHelp />Physical bridge position is unknown. These times are estimates based on vessel movement.</div>
    {snapshot.forecasts.map(p => <div className="card" key={p.id}>
      <Forecast value={p} snapshot={snapshot} />
      <p className="forecast-end">Estimated end between {time(p.earliest_end)} and {time(p.latest_end)} ET</p>
    </div>)}
    {!snapshot.forecasts.length && <Empty>No lift windows estimated.</Empty>}
    <h3>Crossings</h3>
    {snapshot.crossings.map(c => <div className="row" key={c.id}>
      <span className="tile blue">{c.direction === 'inbound' ? <MoveDownLeft /> : <MoveUpRight />}</span>
      <div><strong>{resolveName(snapshot.vessels, c.mmsi)} · {c.direction}</strong><small>{c.ended_at ? '' : 'ETA '}{date(c.ended_at || c.eta)} · {time(c.ended_at || c.eta)} ET</small></div>
      <Badge color={c.status === 'completed' ? 'green' : 'grey'}>{c.status}</Badge>
    </div>)}
    {!snapshot.crossings.length && <Empty>No crossing activity.</Empty>}
  </>
}

function RoadReports({ snapshot }: { snapshot: Snapshot }) {
  return <>
    <p>Road reports include planned work. They do not confirm bridge position.</p>
    {snapshot.roads.map(r => <article className="card road" key={r.source + r.id}>
      <h3><MapPin size={16} /> {r.road || 'Unnamed road'}</h3>
      <p>{r.description}</p>
      <small>{r.source} · {r.status}</small>
      {r.start && <small>From {date(r.start)} · {time(r.start)} ET</small>}
      {r.end && <small>Until {date(r.end)} · {time(r.end)} ET</small>}
      {r.attribution && <small>{r.attribution}</small>}
    </article>)}
    {!snapshot.roads.length && <Empty>No road reports for this run.</Empty>}
  </>
}

export function Traffic({ snapshot, run, page }: { snapshot: Snapshot; run: string; page: string }) {
  const [panel, setPanel] = useState<string>()
  const vessel = snapshot.vessels.find(v => v.mmsi === panel)
  const select = (v: Vessel) => setPanel(v.mmsi)
  const openBridge = () => setPanel('bridge')
  return <>
    {page === 'vessels' ? <><VesselList snapshot={snapshot} select={select} /><PortCalls snapshot={snapshot} /></> : <>
      <div className="stats">
        <Stat label="Tracked vessels" icon={<Ship />} color="blue" value={snapshot.vessels.length} onClick={() => { location.hash = 'vessels' }} />
        <Stat label="Approaching" icon={<Navigation />} color="green" value={snapshot.crossings.filter(c => c.status === 'predicted').length} onClick={openBridge} />
        <Stat label="Completed crossings" icon={<ArrowLeftRight />} color="violet" value={snapshot.crossings.filter(c => c.status === 'completed').length} onClick={openBridge} />
        <Stat label="Road reports" icon={<Construction />} color="orange" value={snapshot.roads.length} onClick={() => setPanel('roads')} />
      </div>
      <div className="columns">
        <Suspense fallback={<section className="card"><Empty>Loading map…</Empty></section>}>
          <HarbourMap vessels={snapshot.vessels} asOf={snapshot.asOf} select={select} openBridge={openBridge}
            approaching={snapshot.crossings.filter(c => c.status === 'predicted').map(c => c.mmsi)} />
        </Suspense>
        <BridgeCard snapshot={snapshot} open={openBridge} />
        <VesselList snapshot={snapshot} select={select} compact />
        <Events snapshot={snapshot} run={run} compact />
      </div>
    </>}
    {panel && <Drawer title={vessel ? 'Vessel details' : panel === 'roads' ? 'Road reports' : 'Burlington Lift Bridge'} close={() => setPanel(undefined)}>
      {vessel ? <VesselDetail run={run} vessel={vessel} /> : panel === 'roads' ? <RoadReports snapshot={snapshot} /> : <BridgeDetail snapshot={snapshot} />}
    </Drawer>}
  </>
}
