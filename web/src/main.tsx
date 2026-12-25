import { useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { Activity, AlertTriangle, ChevronDown, Clock3, Database, LayoutGrid, ListTree, MapPin, RefreshCw, Ship } from 'lucide-react'
import { useReading, useStatus, useTracker } from './api.ts'
import { date, time, validTime, type Run } from './model.ts'
import { Events } from './Events.tsx'
import { Traffic } from './Traffic.tsx'
import { Monitoring } from './Monitoring.tsx'
import { Empty } from './ui.tsx'
import logo from '../static/mark.svg'
import '@fontsource-variable/inter'
import './style.css'
import './responsive.css'

const pages = [
  { id: 'overview', title: 'Harbour overview', label: 'Overview', icon: LayoutGrid },
  { id: 'vessels', title: 'Vessel traffic', label: 'Vessels', icon: Ship },
  { id: 'events', title: 'Event history', label: 'Event log', icon: ListTree },
  { id: 'monitoring', title: 'System monitoring', label: 'Monitoring', icon: Activity },
]
const modes = { demo: 'Demo', simulate: 'Simulation', live: 'Live', replay: 'Replay' }
function runTitle(run: Run) {
  if (run.mode === 'demo') return 'Demo run'
  return modes[run.mode] + ' · ' + run.run_id
}

function App() {
  const [hash, setHash] = useState(location.hash)
  const [selected, setSelected] = useState(new URLSearchParams(location.search).get('run_id'))
  const [tick, setTick] = useState(0)
  const runs = useReading<Run[]>('/v1/runs', 30000, tick)
  const available = runs.data ?? []
  const run = available.find(r => r.run_id === selected) || (selected ? undefined : available.find(r => r.run_id === 'live') || available[0])
  const id = run?.run_id
  const { data, loading, failed, stream } = useTracker(id, tick)
  const status = useStatus(run, tick, stream)
  const page = pages.find(p => '#' + p.id === hash) || pages[0]
  const disconnected = runs.failed || failed || status.health.failed
  const live = run?.mode === 'live'
  const delayed = live && status.health.data?.last_commit && Date.now() - Date.parse(status.health.data.last_commit) > 60000

  useEffect(() => {
    const change = () => { setHash(location.hash); window.scrollTo(0, 0) }
    window.addEventListener('hashchange', change)
    return () => window.removeEventListener('hashchange', change)
  }, [])
  useEffect(() => { document.title = page.title + ' · HarbourWatch' }, [page])

  function choose(value: string) {
    const url = new URL(location.href)
    url.searchParams.set('run_id', value)
    history.replaceState(null, '', url)
    setSelected(value)
  }
  const asOf = data?.asOf
  return <>
    <header className="topbar">
      <div className="wrap top-inner">
        <a href="#overview" className="brand"><img src={logo} alt="" />HarbourWatch</a>
        <nav aria-label="Main navigation">{pages.map(p =>
          <a href={'#' + p.id} key={p.id} aria-current={p.id === page.id ? 'page' : undefined}><p.icon />{p.label}</a>)}</nav>
        <div className="system">
          <a href="#monitoring" className={'connect ' + (disconnected || delayed ? 'down' : '')}>
            <i />{disconnected ? 'Data unavailable' : delayed ? 'Ingestion delayed' : runs.data ? 'API online' : 'Connecting'}
          </a>
          <label className="run-picker">
            <Database /><span>{run ? runTitle(run) : 'Select run'}</span><ChevronDown />
            <select value={id || ''} aria-label="Select run" onChange={e => choose(e.target.value)} disabled={!available.length}>
              {!run && <option disabled value="">Select run</option>}
              {available.map(item => <option value={item.run_id} key={item.run_id}>{runTitle(item)}</option>)}
            </select>
          </label>
        </div>
      </div>
    </header>
    <main className="wrap">
      <div className="page-title">
        <div><h1>{page.title}</h1>
          <span className="location"><MapPin />Hamilton Harbour, Ontario</span></div>
        <div className="actions clock">
          {validTime(asOf) && <><Clock3 /><span>{date(asOf)} <b>·</b> {time(asOf)} ET</span></>}
          <button className="icon-button" disabled={loading} onClick={() => setTick(t => t + 1)} aria-label="Refresh data" title="Refresh data">
            <RefreshCw className={loading ? 'spin' : ''} />
          </button>
        </div>
      </div>
      {(disconnected || delayed) && <div role="alert" className="notice warning"><AlertTriangle />
        {disconnected ? 'Could not refresh tracker data.' : 'No ingestion commit for over a minute.'}
        {data ? ' Showing the last recorded state.' : ' Check the API connection.'}
        <button className="text-button" onClick={() => setTick(t => t + 1)}>Retry</button>
      </div>}
      {live && !disconnected && stream === 'Reconnecting' && <div role="status" className="notice warning">
        <AlertTriangle />Reconnecting to the event stream. Positions still refresh every 15 seconds.
      </div>}
      {page.id === 'monitoring' ? <Monitoring status={status} stream={stream} run={run} />
        : run && data ? page.id === 'events'
          ? <Events snapshot={data} run={run.run_id} key={id} />
          : <Traffic snapshot={data} run={run.run_id} key={id + page.id} page={page.id} />
          : <section className="card"><Empty>
            {disconnected ? 'Waiting for the tracker API…' : !runs.data || run ? 'Loading harbour data…'
              : available.length ? 'Run unavailable. Choose another run above.'
                : 'No runs yet. Start a live capture, simulation or replay to see vessel activity.'}
          </Empty></section>}
    </main>
    <footer className="wrap">
      <span>Estimates only. Bridge position unknown. Not for navigation.</span>
      <span>{run?.mode === 'demo' ? 'Synthetic harbour data · ' : ''}All times in Toronto</span>
    </footer>
  </>
}

createRoot(document.getElementById('root')!).render(<App />)
