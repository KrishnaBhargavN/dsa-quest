import { useState } from 'react'
import { api, type Milestone, type Summary } from '../api'
import { Link } from '../router'
import { cap, Elapsed, errText, resultToast, type PageProps } from '../ui'

const DAY_LETTERS = ['M', 'T', 'W', 'T', 'F', 'S', 'S']

export function HomePage({ s, refresh, toast }: PageProps) {
  const [busy, setBusy] = useState(false)
  const next = s.nextReward
  const progress = next ? Math.max(0, Math.min(1, s.balance / next.cost)) : 1
  const target = s.milestones.find(m => !m.claimedAt)

  return (
    <div className="stack-lg">
      <section className="balance" aria-label="Points balance">
        <div className="balance-num">{s.balance}</div>
        <div className="balance-unit">points</div>
        <p className="today-line">{s.todayPoints > 0 ? `+${s.todayPoints} earned today` : 'Nothing logged today yet'}</p>
        <div className="meter" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(progress * 100)}>
          <div className="meter-fill" style={{ width: `${progress * 100}%` }} />
        </div>
        <p className="muted small">
          {next ? `Next: ${next.name}, ${next.need} points away` : 'You can afford everything in the shop'}
        </p>
      </section>

      {s.running && (
        <Link className="running" to="/solve">
          <span>Timer running</span>
          <strong>{s.running.title || cap(s.running.difficulty)}</strong>
          <Elapsed since={s.running.startedAt} />
        </Link>
      )}

      {!s.running && (s.nextUp || s.revisionsDue.length > 0) && (
        <Link className="upnext" to="/solve">
          {s.revisionsDue.length > 0 && (
            <span className="small"><strong>{s.revisionsDue.length} revision{s.revisionsDue.length > 1 ? 's' : ''} due</strong></span>
          )}
          {s.nextUp && <span><span className="muted small">Next up</span> {s.nextUp.title}</span>}
        </Link>
      )}

      <WeekBoard s={s} />

      {target && <QueenTrack m={target} have={s.goodWeeks} />}

      <div className="actions">
        <Link className="btn primary" to="/solve">
          {s.running ? 'Back to the timer' : 'Start a problem'}
        </Link>
        <button
          className="btn"
          disabled={busy}
          onClick={async () => {
            setBusy(true)
            try {
              toast(resultToast(await api.chess()))
              await refresh()
            } catch (e) {
              toast({ title: errText(e) })
            } finally {
              setBusy(false)
            }
          }}
        >
          Log chess session
        </button>
      </div>
    </div>
  )
}

function WeekBoard({ s }: { s: Summary }) {
  const w = s.week
  const piece = w.goodWeek ? '♛' : '♟'
  let caption: string
  if (w.goodWeek) caption = `Good week banked, +50. ${w.activeCount} active days so far.`
  else {
    const left = w.needed - w.activeCount
    caption = `${w.activeCount} of ${w.needed} days for a good week. ${w.skipPassesLeft} skip ${w.skipPassesLeft === 1 ? 'pass' : 'passes'} left.`
    if (left > 0 && w.skipPassesLeft === 0 && w.days.filter(d => d.future || d.isToday).length < left) {
      caption = `${w.activeCount} of ${w.needed} days. This week can't make it now, so bank what you can.`
    }
  }
  return (
    <section aria-label="This week">
      <div className="board">
        {w.days.map((d, i) => {
          const missed = !d.active && !d.future && !d.isToday
          const cls = ['sq', i % 2 === 0 ? 'light' : 'dark', d.isToday ? 'today' : '', d.future ? 'future' : ''].join(' ')
          return (
            <div key={d.date} className={cls} aria-label={`${d.date}${d.active ? ', active' : missed ? ', skipped' : ''}`}>
              <span className="piece">{d.active ? piece : missed ? '·' : ''}</span>
              <span className="file">{DAY_LETTERS[i]}</span>
            </div>
          )
        })}
      </div>
      <p className="muted small">{caption}</p>
    </section>
  )
}

function QueenTrack({ m, have }: { m: Milestone; have: number }) {
  const owned = Math.min(have, m.needed)
  return (
    <section className="queens" aria-label="Next big reward">
      <div className="queen-row" aria-hidden="true">
        {Array.from({ length: m.needed }, (_, i) => (
          <span key={i} className={i < owned ? 'q owned' : 'q'}>{i < owned ? '♛' : '♕'}</span>
        ))}
      </div>
      <p className="small">
        {m.unlocked
          ? `${m.name} unlocked. Claim it in the shop.`
          : `${m.name}: ${owned} of ${m.needed} good weeks`}
      </p>
    </section>
  )
}
