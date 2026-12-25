import { Activity, ArrowUpRight, Cable, CheckCircle2, Clock3, Database, Gauge, Radio, Server, TriangleAlert, Wifi } from 'lucide-react'
import { age, date, elapsed, feedStatus, relative, time, validTime, type Counter, type Run } from './model.ts'
import type { useStatus } from './api.ts'
import { Badge, Empty, Stat } from './ui.tsx'

function latency(c: Counter) {
  if (!c.requests) return '—'
  const ms = c.duration_seconds * 1000 / c.requests
  return (ms < .1 ? '<0.1' : ms.toFixed(1)) + ' ms'
}

export function Monitoring({ status, run, stream }: { status: ReturnType<typeof useStatus>; run?: Run; stream: string }) {
  const { health, metrics } = status
  const values = metrics.data
  const totals = values?.routes.reduce((a, b) => ({
    requests: a.requests + b.requests, errors: a.errors + b.errors,
    duration_seconds: a.duration_seconds + b.duration_seconds,
  }), { requests: 0, errors: 0, duration_seconds: 0 })
  const db = health.data
  const entries = Object.entries(db?.last_success ?? {})
  const live = run?.mode === 'live'
  const reference = live ? new Date().toISOString() : db?.as_of || ''
  const max = Math.max(...(values?.minutes || []).map(p => p.requests), 1)
  const storage = health.failed ? 'Unavailable' : !db ? 'Checking' : db.database === 'in-memory' ? 'In memory' : 'Connected'
  const stale = live && db?.last_commit && age(db.last_commit, reference) > 60

  return <>
    {metrics.failed && <div className="notice warning" role="alert">Metrics unavailable. {values && 'Showing the last successful reading.'}</div>}
    <div className="stats">
      <Stat label="API uptime" color="blue" icon={<Clock3 />} value={values ? elapsed(values.uptime_seconds) : '—'} />
      <Stat label="Mean response" color="green" icon={<Gauge />} value={totals ? latency(totals) : '—'} />
      <Stat label="HTTP errors" color="orange" icon={<TriangleAlert />} value={totals?.errors ?? '—'} />
      <Stat label="WebSockets" color="violet" icon={<Cable />} value={values?.websockets ?? '—'} />
    </div>
    <div className="columns monitor">
      <section className="card">
        <div className="card-title"><h2>API requests</h2><small>Last 30 minutes</small></div>
        <div className="chart-title"><span><b>{values?.minutes.reduce((s, p) => s + p.requests, 0) ?? '—'}</b> requests</span>
          <span><i className="blue-dot" />Per minute</span></div>
        <div className="chart">
          {values?.minutes.map(p => <div key={p.minute} title={time(new Date(p.minute * 60000).toISOString()) + ' ET · ' + p.requests + ' requests · ' + p.errors + ' errors'}>
            <div className="bar" style={{ height: p.requests * 100 / max + '%' }} />
          </div>)}
        </div>
        <div className="axis"><span>30m ago</span><span>20m</span><span>10m</span><span>Now</span></div>
      </section>
      <section className="card">
        <div className="card-title"><h2>Service health</h2><Activity size={18} /></div>
        {[
          { icon: Server, label: 'Tracker API', text: metrics.failed ? 'Unavailable' : values ? 'Online' : 'Checking' },
          { icon: Database, label: 'Storage', text: storage },
          { icon: Wifi, label: 'Event stream', text: stream },
          { icon: Radio, label: 'Ingestion', text: health.failed ? 'Unknown' : !run ? 'Waiting' : !live ? 'Recorded' : stale ? 'Delayed' : validTime(db?.as_of) ? 'Recent' : 'Waiting' },
        ].map(({ icon: Icon, label, text }) => <div className="row" key={label}>
          <Icon size={18} />{label}
          <Badge color={['Online', 'Connected', 'Recent'].includes(text) ? 'green' :
            ['Delayed', 'Unavailable', 'Reconnecting'].includes(text) ? 'orange' : 'grey'}>{text}</Badge>
        </div>)}
      </section>
    </div>
    <section className="card">
      <div className="card-title"><h2>Source activity</h2><small>{live ? 'Toronto time' : 'Run time (ET)'}</small></div>
      {entries.length ? <div className="scroll"><table>
        <thead><tr><th>Source</th><th>Last successful contact</th><th>Age</th><th>Status</th></tr></thead>
        <tbody>{entries.map(([source, success]) => {
          const label = health.failed ? 'Unknown' : live ? feedStatus(source, age(success, reference)) : 'Recorded'
          return <tr key={source}><td><strong>{source}</strong></td><td>{date(success)} · {time(success)} ET</td>
            <td>{relative(success, reference)}</td><td><Badge color={label === 'Recent' ? 'green' : label === 'Delayed' ? 'orange' : 'grey'}>{label}</Badge></td></tr>
        })}</tbody>
      </table></div> : <Empty>{health.failed ? 'Health check unavailable.' : 'No successful source contacts yet.'}</Empty>}
      <p className="card-foot"><CheckCircle2 size={16} />{run?.mode === 'demo' ? 'Synthetic snapshot' : 'Last commit'} · {date(db?.last_commit)} {time(db?.last_commit)} ET</p>
    </section>
    <section className="card">
      <div className="card-title"><h2>HTTP endpoints</h2><a className="view-all" href="/metrics" target="_blank" rel="noreferrer">Prometheus <ArrowUpRight /></a></div>
      <div className="scroll"><table>
        <thead><tr><th>Route</th><th>Requests</th><th>4xx / 5xx</th><th>Mean response</th></tr></thead>
        <tbody>{values?.routes.map(route => <tr key={route.route}><td><code>{route.route}</code></td>
          <td>{route.requests}</td><td>{route.errors}</td><td>{latency(route)}</td></tr>)}</tbody>
      </table></div>
      <p className="card-foot">Totals cover all runs since the API started. Metrics, web assets and WebSocket sessions are excluded.</p>
    </section>
  </>
}
