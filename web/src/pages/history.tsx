import { useCallback, useEffect, useState } from 'react'
import { api, type Attempt, type Redemption, type WeekStat } from '../api'
import { hasDraft, NoteEditor } from '../notes'
import { cap, errText, type Toast } from '../ui'

export function HistoryPage({ toast }: { toast: (t: Toast) => void }) {
  const [data, setData] = useState<{ attempts: Attempt[]; redemptions: Redemption[] } | null>(null)
  const [stats, setStats] = useState<WeekStat[] | null>(null)
  const [err, setErr] = useState('')

  const load = useCallback(() => {
    Promise.all([api.history(), api.mediumStats()])
      .then(([h, st]) => { setData(h); setStats(st) })
      .catch(e => setErr(errText(e)))
  }, [])
  useEffect(load, [load])

  if (err) return <p className="error">{err}</p>
  if (!data || !stats) return <p className="muted">Loading history</p>

  const fmtDate = (iso: string) => new Date(iso).toLocaleString(undefined, { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' })

  return (
    <div className="stack-lg">
      <MediumChart stats={stats} />

      <section className="stack">
        <h2 className="section-title">Recent problems</h2>
        {data.attempts.length === 0 ? (
          <p className="muted small">Nothing yet. Start a problem and it shows up here.</p>
        ) : (
          <ul className="rows">
            {data.attempts.map(a => (
              <li key={a.id} className="row">
                <span className="row-name">
                  {a.kind === 'chess' ? 'Chess project session' : (a.title || cap(a.difficulty))}
                  <span className="muted small block">
                    {a.kind === 'chess'
                      ? fmtDate(a.startedAt)
                      : `${cap(a.difficulty)}, ${a.outcome === 'solved' ? 'solved' : 'stuck'} in ${Math.round(a.minutes ?? 0)} min. ${fmtDate(a.startedAt)}`}
                  </span>
                </span>
                <span className="cost earned">+{a.points}</span>
                {a.canNote && <AttemptNote a={a} toast={toast} saved={load} />}
              </li>
            ))}
          </ul>
        )}
      </section>

      {data.redemptions.length > 0 && (
        <section className="stack">
          <h2 className="section-title">Rewards taken</h2>
          <ul className="rows">
            {data.redemptions.map((r, i) => (
              <li key={i} className="row">
                <span className="row-name">
                  {r.name}
                  <span className="muted small block">{r.reason === 'mystery' ? 'From the mystery box. ' : ''}{fmtDate(r.at)}</span>
                </span>
                <span className="cost">-{r.spent}</span>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  )
}

function MediumChart({ stats }: { stats: WeekStat[] }) {
  const W = 340, H = 170, top = 18, bottom = 34, left = 8
  const maxVal = Math.max(40, ...stats.map(s => s.medianMinutes ?? 0))
  const plotH = H - top - bottom
  const bw = (W - left * 2) / stats.length
  const y = (v: number) => top + plotH - (v / maxVal) * plotH
  const any = stats.some(s => s.medianMinutes !== null)
  return (
    <section className="stack">
      <h2 className="section-title">Medium solve time</h2>
      <p className="muted small">Median minutes per week for solved mediums. The line marks 25 minutes, the bonus cutoff.</p>
      {!any ? (
        <p className="muted small">Solve a medium with the timer to start this chart.</p>
      ) : (
        <svg className="chart" viewBox={`0 0 ${W} ${H}`} role="img" aria-label="Median minutes for solved mediums, last 8 weeks">
          <line x1={left} x2={W - left} y1={y(25)} y2={y(25)} className="ref" />
          {stats.map((s, i) => {
            const x = left + i * bw + bw * 0.18
            const w = bw * 0.64
            const d = new Date(s.weekStart + 'T00:00:00')
            const label = d.toLocaleDateString(undefined, { day: 'numeric', month: 'short' })
            return (
              <g key={s.weekStart}>
                {s.medianMinutes !== null && (
                  <>
                    <rect x={x} y={y(s.medianMinutes)} width={w} height={top + plotH - y(s.medianMinutes)} rx="3"
                      className={s.medianMinutes < 25 ? 'bar fast' : 'bar'} />
                    <text x={x + w / 2} y={y(s.medianMinutes) - 5} textAnchor="middle" className="val">{Math.round(s.medianMinutes)}</text>
                  </>
                )}
                <text x={x + w / 2} y={H - 12} textAnchor="middle" className="axis">{label}</text>
              </g>
            )
          })}
        </svg>
      )}
    </section>
  )
}

function AttemptNote({ a, toast, saved }: { a: Attempt; toast: (t: Toast) => void; saved: () => void }) {
  const target = { attemptId: a.id }
  const [open, setOpen] = useState(() => hasDraft(target))
  return (
    <div className="row-note stack-sm">
      {open && <NoteEditor target={target} note={a.myNote} toast={toast} saved={saved} />}
      <button className="link small" aria-expanded={open} onClick={() => setOpen(o => !o)}>
        {open ? 'Close note' : a.myNote ? 'Show note' : 'Add a note'}
      </button>
    </div>
  )
}
