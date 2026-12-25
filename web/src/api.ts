import { useEffect, useRef, useState } from 'react'
import type { Crossing, Health, Metrics, PortCall, Prediction, Road, Run, Snapshot, TrackerEvent, Vessel } from './model.ts'

type Page<T> = { items: T[]; as_of: string; cursor: number }

export async function request<T>(path: string, signal: AbortSignal): Promise<T> {
  const res = await fetch(path, { signal: AbortSignal.any([signal, AbortSignal.timeout(10000)]), cache: 'no-store' })
  if (!res.ok) throw new Error('HTTP ' + res.status)
  return res.json()
}

// Keep the last good reading during a failed refresh, except across run changes.
export function useReading<T>(path: string, period: number, tick: number | string) {
  const [state, setState] = useState<{ path: string; data?: T; failed: boolean }>({ path, failed: false })
  useEffect(() => {
    const ctl = new AbortController()
    let timer: number
    async function read() {
      try {
        const data = await request<T>(path, ctl.signal)
        if (!ctl.signal.aborted) setState({ path, data, failed: false })
      } catch {
        if (!ctl.signal.aborted) setState(prev => ({ path, data: prev.path === path ? prev.data : undefined, failed: true }))
      } finally {
        if (!ctl.signal.aborted) timer = window.setTimeout(read, period)
      }
    }
    read()
    return () => { ctl.abort(); clearTimeout(timer) }
  }, [path, period, tick])
  return state.path === path ? state : { path, data: undefined, failed: false }
}

export function useStatus(run: Run | undefined, tick: number, stream: string) {
  const health = useReading<Health>('/health?run_id=' + encodeURIComponent(run?.run_id || 'live'), 15000, tick)
  const metrics = useReading<Metrics>('/v1/metrics', 10000, tick + stream)
  return { health, metrics }
}

export const eventPage = (run: string, after: number, signal: AbortSignal) =>
  request<Page<TrackerEvent>>('/v1/events?run_id=' + encodeURIComponent(run) + '&after=' + after + '&limit=200', signal)

async function snapshot(run: string, signal: AbortSignal): Promise<Snapshot> {
  const page = <T>(path: string) => request<Page<T>>('/v1/' + path + '?run_id=' + encodeURIComponent(run), signal)
  const [fixes, crossings, forecasts, roads, calls] = await Promise.all([
    page<Vessel>('vessels'), page<Crossing>('crossings'), page<Prediction>('bridge/predictions'),
    page<Road>('roads'), page<PortCall>('port-calls'),
  ])
  const events = await eventPage(run, Math.max(0, fixes.cursor - 200), signal)
  return {
    asOf: fixes.as_of,
    cursor: events.cursor,
    vessels: fixes.items.sort((a, b) => Date.parse(b.observed_at) - Date.parse(a.observed_at)),
    forecasts: forecasts.items.sort((a, b) => Date.parse(a.estimated_start) - Date.parse(b.estimated_start)),
    crossings: crossings.items.sort((a, b) => Date.parse(b.first_seen) - Date.parse(a.first_seen)),
    roads: roads.items, calls: calls.items, events: events.items.reverse(),
  }
}

export function useTracker(run: string | undefined, tick: number) {
  const [reading, setReading] = useState<{ run: string; data: Snapshot }>()
  const [failed, setFailed] = useState(false)
  const [loading, setLoading] = useState(false)
  const [stream, setStream] = useState('Waiting')
  const refresh = useRef<() => void>(() => {})

  useEffect(() => {
    setReading(undefined)
    setLoading(false)
    setStream('Waiting')
    setFailed(false)
    if (!run) return
    const id = run
    const ctl = new AbortController()
    let socket: WebSocket | undefined
    let retry: number | undefined
    let timer: number
    let eventTimer: number | undefined
    let cursor = 0
    let busy = false
    let pending = false

    function connect() {
      retry = undefined
      setStream('Connecting')
      const url = new URL('/v1/ws', location.href)
      url.protocol = location.protocol === 'https:' ? 'wss:' : 'ws:'
      url.searchParams.set('run_id', id)
      url.searchParams.set('after', String(cursor))
      socket = new WebSocket(url)
      socket.onopen = () => { if (!ctl.signal.aborted) setStream('Connected') }
      socket.onmessage = ({ data }) => {
        if (ctl.signal.aborted) return
        const event = JSON.parse(data) as TrackerEvent
        if (event.run_id !== id || event.cursor <= cursor) return
        cursor = event.cursor
        if (eventTimer === undefined) {
          eventTimer = window.setTimeout(() => {
            eventTimer = undefined
            read()
          }, 250)
        }
      }
      socket.onclose = () => {
        if (ctl.signal.aborted) return
        socket = undefined
        setStream('Reconnecting')
        retry = window.setTimeout(connect, 4000)
      }
    }

    function schedule(delay: number) {
      clearTimeout(timer)
      timer = window.setTimeout(read, delay)
    }
    async function read() {
      if (busy) { pending = true; return }
      busy = true
      setLoading(true)
      try {
        const value = await snapshot(id, ctl.signal)
        if (ctl.signal.aborted) return
        setReading({ run: id, data: value })
        setFailed(false)
        cursor = Math.max(cursor, value.cursor)
        if (!socket && retry === undefined) connect()
      } catch {
        if (!ctl.signal.aborted) setFailed(true)
      } finally {
        if (!ctl.signal.aborted) {
          busy = false
          setLoading(false)
          schedule(pending ? 250 : 15000)
          pending = false
        }
      }
    }
    refresh.current = read
    return () => {
      ctl.abort()
      clearTimeout(timer)
      clearTimeout(eventTimer)
      clearTimeout(retry)
      socket?.close()
      refresh.current = () => {}
    }
  }, [run])
  useEffect(() => { refresh.current() }, [tick, run])
  return { data: reading?.run === run ? reading?.data : undefined, failed, loading, stream }
}
