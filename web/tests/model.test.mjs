import test from 'node:test'
import assert from 'node:assert/strict'
import { angle, confidenceWindow, date, eventLabel, feedStatus, motion, relative, speed, time } from '../src/model.ts'

test('Toronto date, midnight and daylight saving time', () => {
  assert.equal(date('2026-07-14T03:59:00Z'), 'Jul 13, 2026')
  assert.equal(time('2026-07-14T04:00:00Z'), '00:00')
  assert.equal(time('2026-12-01T05:00:00Z'), '00:00')
  assert.equal(time('0001-01-01T00:00:00Z'), '—')
})

test('unknown movement differs from rest, stale and recent fixes', () => {
  const v = { observed_at: '2026-07-14T18:46:00Z' }
  assert.equal(motion(v, v.observed_at), 'Unknown')
  assert.equal(speed(v), '—')
  assert.equal(angle(0), '0°')
  assert.equal(motion({ ...v, speed_knots: 0 }, v.observed_at), 'Stationary')
  assert.equal(motion({ ...v, speed_knots: 4 }, v.observed_at), 'Underway')
  assert.equal(motion(v, '2026-07-14T18:53:00Z'), 'Stale')
  assert.equal(relative(v.observed_at, '2026-07-14T18:53:00Z'), '7m ago')
})

test('forecast uses the entire window and resolves the triggering ship', () => {
  assert.equal(confidenceWindow({
    estimated_start: '2026-07-14T18:50:00Z',
    earliest_end: '2026-07-14T19:20:00Z',
    latest_end: '2026-07-14T19:50:00Z',
  }), '30–60 min')
  assert.equal(eventLabel({ type: 'bridge.lift.predicted', entity_id: '999000007-456', details: {} },
    [{ mmsi: '999000007', name: 'Oak' }]), 'Lift predicted for Oak')
})

test('scheduled sources have different freshness bounds from AIS', () => {
  assert.equal(feedStatus('HOPA', 970), 'Recent')
  assert.equal(feedStatus('openwaters', 970), 'Delayed')
  assert.equal(feedStatus('Ontario511', 241), 'Delayed')
})
