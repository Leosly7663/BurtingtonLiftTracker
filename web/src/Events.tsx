import { useEffect, useState } from 'react'
import { ArrowLeftRight, ChevronDown, Construction, Dock, Ship } from 'lucide-react'
import { eventPage } from './api.ts'
import { BridgeIcon } from './icons.tsx'
import { date, eventLabel, relative, time, type Snapshot, type TrackerEvent } from './model.ts'
import { Empty, SearchBox, Select, ViewAll } from './ui.tsx'

const categories = {
  vessel: { label: 'Vessels', icon: Ship, color: 'blue' },
  crossing: { label: 'Crossings', icon: ArrowLeftRight, color: 'green' },
  bridge: { label: 'Bridge', icon: BridgeIcon, color: 'violet' },
  road: { label: 'Roads', icon: Construction, color: 'orange' },
  port_call: { label: 'Port calls', icon: Dock, color: 'blue' },
}

export function Events({ run, snapshot, compact = false }: { run: string; snapshot: Snapshot; compact?: boolean }) {
  const [query, setQuery] = useState('')
  const [kind, setKind] = useState('')
  const [older, setOlder] = useState<TrackerEvent[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState(false)
  const [ctl] = useState(() => new AbortController())
  useEffect(() => () => ctl.abort(), [ctl])
  const first = snapshot.events.at(-1)?.cursor ?? 0
  const events = [...snapshot.events, ...older.filter(e => e.cursor < first)]
  const oldest = events.at(-1)?.cursor ?? 0
  const filtered = compact ? events.slice(0, 5) : events.filter(e => {
    const text = [e.type, e.entity_id, e.source, eventLabel(e, snapshot.vessels)].join(' ')
    return (!kind || e.type.startsWith(kind + '.')) && text.toLowerCase().includes(query.trim().toLowerCase())
  })

  async function more() {
    setLoading(true)
    try {
      const result = await eventPage(run, Math.max(0, oldest - 201), ctl.signal)
      setOlder(prev => [...prev, ...result.items.filter(e => e.cursor < oldest).reverse()])
      setError(false)
    } catch {
      setError(true)
    } finally {
      setLoading(false)
    }
  }

  return <section className={'card events' + (compact ? ' compact' : '')}>
    <div className="card-title">
      <h2>{compact ? 'Recent events' : 'Event log'}</h2>
      {compact ? <ViewAll href="#events" /> : <div className="filters">
        <SearchBox label="Search events" value={query} onChange={setQuery} />
        <Select label="Filter by event type" value={kind} onChange={setKind}>
          <option value="">All events</option>
          {Object.entries(categories).map(([key, group]) => <option value={key} key={key}>{group.label}</option>)}
        </Select>
      </div>}
    </div>
    {filtered.map(event => {
      const group = event.type.split('.')[0] as keyof typeof categories
      const { icon: Icon, color } = categories[group] || categories.vessel
      return <details key={event.id}>
        <summary className="row">
          <span className={'tile ' + color}><Icon /></span>
          <div><strong>{eventLabel(event, snapshot.vessels)}</strong>
            {!compact && <small>#{event.cursor} · {event.type} · {event.source}</small>}</div>
          <time title={event.at} dateTime={event.at}>{compact ? relative(event.at, snapshot.asOf) : date(event.at) + ' · ' + time(event.at) + ' ET'}</time>
          {!compact && <ChevronDown size={16} />}
        </summary>
        <pre>{JSON.stringify(event, null, 2)}</pre>
      </details>
    })}
    {!filtered.length && <Empty>{events.length ? 'No matching events in the loaded history.' : 'No events recorded yet.'}</Empty>}
    {!compact && oldest > 1 && <button className="bridge-action" disabled={loading} onClick={more}>
      {loading ? 'Loading…' : error ? 'Retry older events' : 'Load older events'}
    </button>}
  </section>
}
