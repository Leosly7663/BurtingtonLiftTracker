export type Run = { run_id: string; mode: 'demo' | 'simulate' | 'live' | 'replay'; updated: string }
export type Origin = { source: string; attribution?: string }
export type Vessel = Origin & {
  mmsi: string
  name?: string
  vessel_type?: number
  latitude: number
  longitude: number
  observed_at: string
  speed_knots?: number
  course?: number
  heading?: number
  destination?: string
}
export type Crossing = Origin & {
  id: string
  mmsi: string
  status: 'predicted' | 'completed' | 'cancelled'
  direction: 'inbound' | 'outbound'
  eta: string
  first_seen: string
  ended_at?: string
}
export type Prediction = {
  id: string
  crossing_ids: string[]
  estimated_start: string
  earliest_end: string
  latest_end: string
  confidence: string
}
export type Road = Origin & {
  id: string; road: string; description: string; status: string; start?: string; end?: string
}
export type PortCall = Origin & {
  id: string; name: string; berth?: string; port_time: string; status: string; mmsi?: string
}
export type TrackerEvent = Origin & {
  id: string; run_id: string; cursor: number; type: string; at: string; confidence: string
  entity_id: string; details: Record<string, unknown>
}
export type Health = {
  database: 'ok' | 'offline' | 'in-memory'
  last_commit?: string
  as_of?: string
  last_success?: Record<string, string>
}
export type Snapshot = {
  vessels: Vessel[]
  crossings: Crossing[]
  forecasts: Prediction[]
  roads: Road[]
  calls: PortCall[]
  events: TrackerEvent[]
  asOf: string
  cursor: number
}
export type Counter = { requests: number; errors: number; duration_seconds: number }
export type Metrics = {
  uptime_seconds: number
  websockets: number
  routes: (Counter & { route: string })[]
  minutes: (Counter & { minute: number })[]
}

const zone = 'America/Toronto'
const clock = new Intl.DateTimeFormat('en-CA', { timeZone: zone, hourCycle: 'h23', hour: '2-digit', minute: '2-digit' })
const calendar = new Intl.DateTimeFormat('en-US', { timeZone: zone, month: 'short', day: 'numeric', year: 'numeric' })

export function validTime(at?: string) {
  return at && !at.startsWith('0001') && Number.isFinite(Date.parse(at))
}
export function time(at?: string) {
  return at && validTime(at) ? clock.format(Date.parse(at)) : '—'
}
export function date(at?: string) {
  return at && validTime(at) ? calendar.format(Date.parse(at)) : '—'
}
export function elapsed(seconds: number) {
  const n = Math.max(0, Math.floor(seconds))
  if (n < 60) return n + 's'
  if (n < 3600) return Math.floor(n / 60) + 'm'
  if (n < 86400) return Math.floor(n / 3600) + 'h ' + Math.floor(n % 3600 / 60) + 'm'
  return Math.floor(n / 86400) + 'd ' + Math.floor(n % 86400 / 3600) + 'h'
}
export function age(at: string, reference: string) {
  return (Date.parse(reference) - Date.parse(at)) / 1000
}
export function relative(at: string, reference: string) {
  if (!validTime(at) || !validTime(reference)) return '—'
  const seconds = age(at, reference)
  return seconds < 5 ? 'Just now' : elapsed(seconds) + ' ago'
}
export function name(v: Vessel) {
  return v.name || v.mmsi
}
export function resolveName(vessels: Vessel[], id: string) {
  return vessels.find(v => v.mmsi === id)?.name || id
}
export function vesselType(v: Vessel) {
  const t = v.vessel_type || 0
  if (t >= 80 && t < 90) return 'Tanker'
  if (t >= 70 && t < 80) return 'Cargo'
  if (t >= 60 && t < 70) return 'Passenger'
  if (t >= 40 && t < 50) return 'High-speed craft'
  return ({ 30: 'Fishing', 31: 'Towing', 32: 'Towing', 36: 'Sailing', 37: 'Pleasure craft', 52: 'Tug' } as Record<number, string>)[t] || (t ? 'Other' : 'Unknown')
}
export function motion(v: Vessel, reference: string) {
  if (age(v.observed_at, reference) > 360) return 'Stale'
  if (v.speed_knots == null) return 'Unknown'
  return v.speed_knots >= 0.5 ? 'Underway' : 'Stationary'
}
export function speed(v: Vessel) {
  return v.speed_knots == null ? '—' : v.speed_knots.toFixed(1) + ' kn'
}
export function angle(degrees?: number) {
  return degrees == null ? '—' : Math.round(degrees) % 360 + '°'
}
export function eventLabel(event: TrackerEvent, vessels: Vessel[]) {
  const id = String(event.details.mmsi || event.entity_id.split('-')[0])
  const vessel = resolveName(vessels, id)
  const port = String(event.details.name || 'Vessel')
  const labels: Record<string, string> = {
    'bridge.lift.predicted': 'Lift predicted for ' + vessel,
    'bridge.lift.possible': 'Possible lift for ' + vessel,
    'bridge.prediction.updated': 'Lift forecast updated',
    'bridge.prediction.cancelled': 'Lift forecast cancelled',
    'crossing.predicted': vessel + ' approaching ' + event.details.direction,
    'crossing.completed': vessel + ' crossed ' + event.details.direction,
    'crossing.cancelled': vessel + ' approach cancelled',
    'vessel.discovered': vessel + ' detected',
    'port_call.expected': port + ' expected in port',
    'port_call.updated': port + ' port call updated',
    'road.incident.changed': String(event.details.road || 'Road report') + ' · ' + event.details.status,
  }
  return labels[event.type] || event.type
}
export function confidenceWindow(p: Prediction) {
  const minutes = (end: string) => Math.round(age(p.estimated_start, end) / 60)
  return minutes(p.earliest_end) + '–' + minutes(p.latest_end) + ' min'
}
export function feedStatus(source: string, seconds: number) {
  const limits: Record<string, number> = { HOPA: 1800, Hamilton: 600, Burlington: 600, Ontario511: 240 }
  return seconds > (limits[source] ?? 120) ? 'Delayed' : 'Recent'
}
