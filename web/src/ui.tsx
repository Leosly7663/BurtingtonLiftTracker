import { useEffect, useRef, type ReactNode } from 'react'
import { ArrowRight, ChevronDown, Search, X } from 'lucide-react'

export function Empty({ children }: { children: ReactNode }) {
  return <div className="empty">{children}</div>
}

export function Badge({ children, color = 'grey' }: { children: ReactNode; color?: string }) {
  return <span className={'badge ' + color}>{children}</span>
}

export function ViewAll({ href }: { href: string }) {
  return <a className="view-all" href={href}>View all <ArrowRight /></a>
}

export function SearchBox({ label, value, onChange }: { label: string; value: string; onChange: (value: string) => void }) {
  return <label className="search"><Search /><input type="search" placeholder={label} aria-label={label}
    value={value} onChange={e => onChange(e.target.value)} /></label>
}

export function Select({ value, onChange, label, children }: {
  value: string; onChange: (v: string) => void; label: string; children: ReactNode
}) {
  return <label className="select">
    <select aria-label={label} value={value} onChange={e => onChange(e.target.value)}>{children}</select>
    <ChevronDown />
  </label>
}

export function Drawer({ title, children, close }: { title: string; children: ReactNode; close: () => void }) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const node = ref.current!
    node.showModal()
    return () => node.close()
  }, [])
  return <dialog ref={ref} className="drawer" onCancel={close} aria-label={title}
    onClick={e => { if (e.target === ref.current) close() }}>
    <div className="drawer-inner">
      <div className="card-title"><h2>{title}</h2><button className="icon-button" aria-label="Close panel" onClick={close}><X /></button></div>
      <div className="drawer-content">{children}</div>
    </div>
  </dialog>
}

export function Stat({ icon, color, label, value, onClick }: {
  icon: ReactNode; color: string; label: string; value: ReactNode; onClick?: () => void
}) {
  const contents = <><span className={'stat-icon ' + color}>{icon}</span>
    <span><span className="stat-title">{label}</span><strong>{value}</strong></span></>
  return onClick ? <button className="card stat" onClick={onClick}>{contents}</button> : <div className="card stat">{contents}</div>
}
