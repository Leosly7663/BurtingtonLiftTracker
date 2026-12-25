import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Map, Marker, type StyleSpecification } from 'maplibre-gl'
import 'maplibre-gl/dist/maplibre-gl.css'
import { Crosshair, Layers, Maximize2, Minus, Plus, X } from 'lucide-react'
import { motion, name, speed, type Vessel } from './model.ts'
import { BridgeIcon } from './icons.tsx'

type Point = [number, number]
const bridge: Point = [-79.795283, 43.299167]
const center: Point = [-79.801, 43.296]
const region: [Point, Point] = [[-79.98046, 43.1972], [-79.62892, 43.4529]]
const labels: [string, number, number, string][] = [
  ['BURLINGTON', -79.831, 43.316, 'city'],
  ['HAMILTON', -79.845, 43.257, 'city'],
  ['Hamilton Harbour', -79.841, 43.291, 'water'],
  ['Lake Ontario', -79.735, 43.288, 'water'],
  ['Burlington Beach', -79.786, 43.2815, 'district'],
  ['LaSalle', -79.85, 43.304, 'district'],
  ['QEW', -79.800, 43.311, 'hwy'],
  ['QEW', -79.781, 43.272, 'hwy'],
  ['403', -79.858, 43.319, 'hwy'],
]

// OpenMapTiles vector features. The small local extract has no network,
// glyph or token dependency. Labels and ship symbols are accessible DOM.
function style(): StyleSpecification {
  return {
    version: 8,
    sources: {
      harbour: {
        type: 'vector', tiles: [location.origin + '/map/{x}-{y}.pbf'],
        minzoom: 10, maxzoom: 12, bounds: [...region[0], ...region[1]],
      },
    },
    layers: [
      { id: 'ground', type: 'background', paint: { 'background-color': '#f0f0e9' } },
      { id: 'industry', type: 'fill', source: 'harbour', 'source-layer': 'landuse',
        filter: ['in', 'class', 'industrial', 'commercial', 'retail', 'railway'],
        paint: { 'fill-color': '#e4e6e5' } },
      { id: 'green', type: 'fill', source: 'harbour', 'source-layer': 'landcover',
        paint: { 'fill-color': '#cae3c5' } },
      { id: 'park', type: 'fill', source: 'harbour', 'source-layer': 'park',
        paint: { 'fill-color': '#c7e2c0' } },
      { id: 'recreation', type: 'fill', source: 'harbour', 'source-layer': 'landuse',
        filter: ['in', 'class', 'cemetery', 'park', 'pitch', 'grass', 'garden', 'stadium'],
        paint: { 'fill-color': '#c4e1bb' } },
      { id: 'stream', type: 'line', source: 'harbour', 'source-layer': 'waterway',
        paint: { 'line-color': '#a8d6f0', 'line-width': 1.8 } },
      { id: 'water', type: 'fill', source: 'harbour', 'source-layer': 'water',
        paint: { 'fill-color': '#add9f2', 'fill-outline-color': '#98cbe9' } },
      { id: 'rail', type: 'line', source: 'harbour', 'source-layer': 'transportation',
        filter: ['==', 'class', 'rail'], paint: { 'line-color': '#cbd1d2', 'line-width': 1.3 } },
      { id: 'street', type: 'line', source: 'harbour', 'source-layer': 'transportation',
        filter: ['in', 'class', 'minor', 'service', 'tertiary', 'track'],
        paint: { 'line-color': '#ffffff', 'line-width': ['interpolate', ['linear'], ['zoom'], 10, 0.7, 13, 2.6] } },
      { id: 'road-outline', type: 'line', source: 'harbour', 'source-layer': 'transportation',
        filter: ['in', 'class', 'trunk', 'motorway', 'primary', 'secondary'],
        paint: { 'line-color': '#d2d5d4', 'line-width': ['match', ['get', 'class'], 'motorway', 6, 4] } },
      { id: 'road', type: 'line', source: 'harbour', 'source-layer': 'transportation',
        filter: ['in', 'class', 'trunk', 'motorway', 'primary', 'secondary'],
        paint: { 'line-color': '#ffffff', 'line-width': ['match', ['get', 'class'], 'motorway', 4.3, 2.7] } },
    ],
  }
}

function Pin({ map, at, children, priority = 1 }: { map: Map; at: Point; children: React.ReactNode; priority?: number }) {
  const [element] = useState(() => document.createElement('div'))
  const [lon, lat] = at
  useEffect(() => {
    element.style.zIndex = String(priority)
    const marker = new Marker({ element }).setLngLat([lon, lat]).addTo(map)
    return () => { marker.remove() }
  }, [map, element, lon, lat, priority])
  return createPortal(children, element)
}

function ShipPin({ vessel, map, state, onClick, showName, approaching }: {
  vessel: Vessel; map: Map; state: string; onClick: () => void; showName: boolean; approaching: boolean
}) {
  const direction = vessel.heading ?? vessel.course
  return <Pin map={map} at={[vessel.longitude, vessel.latitude]} priority={4}>
    <button className={'map-ship ' + state.toLowerCase() + (approaching ? ' approaching' : '')} onClick={onClick}
      aria-label={name(vessel) + ', ' + state + ', ' + speed(vessel)}>
      <svg viewBox="0 0 34 34" style={{ transform: 'rotate(' + (direction ?? 0) + 'deg)' }} aria-hidden="true">
        {state === 'Stationary' || direction == null
          ? <circle cx="17" cy="17" r="7.5" />
          : <path d="M17 3 27 28 17 23 7 28Z" />}
      </svg>
      <span className={showName || approaching ? 'named' : ''}>{name(vessel)}</span>
    </button>
  </Pin>
}

type MapProps = {
  vessels: Vessel[]; asOf: string; select: (v: Vessel) => void; openBridge: () => void
  track?: Vessel[]
  approaching?: string[]
}
export default function HarbourMap({ vessels, asOf, select, openBridge, track, approaching }: MapProps) {
  const ref = useRef<HTMLDivElement>(null)
  const [map, setMap] = useState<Map>()
  const [error, setError] = useState(false)
  const [layers, setLayers] = useState(false)
  const [expand, setExpand] = useState(false)
  const [names, setNames] = useState(false)
  const [places, setPlaces] = useState(true)
  const [still, setStill] = useState(true)
  const [focus] = useState(vessels[0])
  const detail = !!track

  function reset(instance: Map) {
    if (detail) {
      instance.jumpTo({ center: [focus.longitude, focus.latitude], zoom: 12.5 })
    } else {
      const { clientWidth: width, clientHeight: height } = instance.getContainer()
      // Keep the canal approaches inside both the narrow and wide layouts.
      const scale = Math.min(width / .132, height * Math.cos(center[1] * Math.PI / 180) / .057)
      instance.jumpTo({ center, zoom: Math.log2(scale * 360 / 512) })
    }
  }

  useEffect(() => {
    let instance: Map
    try {
      instance = new Map({
        container: ref.current!, style: style(), center, zoom: 11.7, minZoom: 10, maxZoom: 15,
        maxBounds: region, attributionControl: false, dragRotate: false, pitchWithRotate: false,
        touchPitch: false, renderWorldCopies: false,
      })
    } catch {
      setError(true)
      return
    }
    instance.touchZoomRotate.disableRotation()
    instance.on('error', () => setError(true))
    reset(instance)
    setMap(instance)
    const resize = new ResizeObserver(() => instance.resize())
    resize.observe(ref.current!)
    return () => { resize.disconnect(); instance.remove() }
  }, [])

  useEffect(() => {
    if (!map || !track?.length) return
    const render = () => {
      if (map.getLayer('track')) map.removeLayer('track')
      if (map.getSource('track')) map.removeSource('track')
      const points: Point[] = track.map(p => [p.longitude, p.latitude])
      if (points.length < 2) return
      const segments: Point[][] = []
      for (const [i, point] of points.entries()) {
        if (i === 0 || Date.parse(track[i].observed_at) - Date.parse(track[i-1].observed_at) > 360000) segments.push([])
        segments[segments.length-1].push(point)
      }
      map.addSource('track', { type: 'geojson', data: {
        type: 'Feature', properties: {}, geometry: { type: 'MultiLineString', coordinates: segments.filter(s => s.length > 1) },
      } })
      map.addLayer({ id: 'track', type: 'line', source: 'track',
        paint: { 'line-color': '#2167e8', 'line-width': 3, 'line-dasharray': [2, 1] } })
      const lons = track.map(p => p.longitude)
      const lats = track.map(p => p.latitude)
      map.fitBounds([[Math.min(...lons), Math.min(...lats)], [Math.max(...lons), Math.max(...lats)]],
        { padding: 48, maxZoom: 13, duration: 0 })
    }
    if (map.isStyleLoaded()) render()
    else map.once('load', render)
    return () => { map.off('load', render) }
  }, [map, track])

  useEffect(() => {
    if (!expand) return
    const handle = (e: KeyboardEvent) => { if (e.key === 'Escape') setExpand(false) }
    window.addEventListener('keydown', handle)
    document.body.style.overflow = 'hidden'
    return () => { window.removeEventListener('keydown', handle); document.body.style.overflow = '' }
  }, [expand])

  return <section className={'map-card card' + (expand ? ' expanded' : '') + (detail ? ' detail-map' : '')} aria-label="Vessel map">
    {!detail && <div className="card-title">
      <h2>Vessel map</h2>
      <div className="actions">
        <button className="button small" aria-expanded={layers} onClick={() => setLayers(!layers)}><Layers />Layers</button>
        <button className="icon-button" aria-label={expand ? 'Exit full screen' : 'Expand map'} onClick={() => setExpand(!expand)}>
          {expand ? <X /> : <Maximize2 />}
        </button>
      </div>
      {layers && <div className="layer-options">
        <label><input type="checkbox" checked={names} onChange={() => setNames(!names)} />All vessel names</label>
        <label><input type="checkbox" checked={places} onChange={() => setPlaces(!places)} />Place names</label>
        <label><input type="checkbox" checked={still} onChange={() => setStill(!still)} />Stationary vessels</label>
      </div>}
    </div>}
    <div className="map-body">
      <div className="map-canvas" ref={ref} />
      {map && <>
        {places && labels.map(([label, lon, lat, kind]) => <Pin key={label + lat} map={map} at={[lon, lat]}>
          <span className={'place ' + kind + (label === 'Lake Ontario' || label === 'HAMILTON' ? ' outer' : '')}>{label}</span>
        </Pin>)}
        {!detail && <Pin map={map} at={bridge} priority={3}>
          <button className="bridge-pin" onClick={openBridge} aria-label="View Burlington Lift Bridge"><BridgeIcon /><span>Lift bridge</span></button>
        </Pin>}
        {vessels.map(v => {
          const state = motion(v, asOf)
          return (still || state !== 'Stationary') && <ShipPin key={v.mmsi} vessel={v} map={map} state={state}
            showName={names || detail} approaching={!!approaching?.includes(v.mmsi)} onClick={() => select(v)} />
        })}
        <div className="map-controls">
          <button aria-label="Zoom in" onClick={() => map.zoomIn()}><Plus /></button>
          <button aria-label="Zoom out" onClick={() => map.zoomOut()}><Minus /></button>
          <button aria-label="Recenter map" onClick={() => reset(map)}><Crosshair /></button>
        </div>
        <span className="map-credit"><a href="https://openfreemap.org/" target="_blank" rel="noreferrer">OpenFreeMap</a> · <a href="https://openmaptiles.org/" target="_blank" rel="noreferrer">© OpenMapTiles</a> · <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noreferrer">© OpenStreetMap</a></span>
      </>}
      {error && <div className="map-error">Map unavailable. Check WebGL support or use the vessel list.</div>}
    </div>
    {!detail && <div className="map-legend">
      <span><i className="underway" />Underway</span>
      {still && <span><i className="stationary" />Stationary</span>}
      {['Unknown', 'Stale'].map(s => vessels.some(v => motion(v, asOf) === s) &&
        <span key={s}><i className={s.toLowerCase()} />{s}</span>)}
      <span><BridgeIcon />Lift bridge</span>
    </div>}
  </section>
}
