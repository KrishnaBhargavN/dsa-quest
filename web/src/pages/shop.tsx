import { useCallback, useEffect, useState } from 'react'
import { api, MYSTERY_COST, type Reward } from '../api'
import { errText, type PageProps, type Toast } from '../ui'

export function ShopPage({ s, refresh, toast }: PageProps) {
  const [rewards, setRewards] = useState<Reward[] | null>(null)
  const [armed, setArmed] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [editing, setEditing] = useState(false)
  const [reveal, setReveal] = useState<Reward | null>(null)

  const load = useCallback(async () => {
    try {
      setRewards(await api.rewards())
    } catch (e) {
      toast({ title: errText(e) })
    }
  }, [toast])

  useEffect(() => { void load() }, [load])

  useEffect(() => {
    if (!armed) return
    const t = window.setTimeout(() => setArmed(null), 3000)
    return () => window.clearTimeout(t)
  }, [armed])

  // First tap arms the button, second tap spends. Stops accidental purchases.
  const spend = async (key: string, fn: () => Promise<void>) => {
    if (armed !== key) {
      setArmed(key)
      return
    }
    setArmed(null)
    setBusy(true)
    try {
      await fn()
      await refresh()
    } catch (e) {
      toast({ title: errText(e) })
    } finally {
      setBusy(false)
    }
  }

  if (!rewards) return <p className="muted">Loading the shop</p>
  if (editing) return <ShopEditor rewards={rewards} done={async () => { setEditing(false); await load() }} toast={toast} />

  const buyable = rewards.filter(r => r.cost !== null)
  const pool = rewards.filter(r => r.mysteryWeight > 0)
  const poolTotal = pool.reduce((n, r) => n + r.mysteryWeight, 0)

  return (
    <div className="stack-lg">
      <div className="shop-head">
        <h2 className="section-title">Shop</h2>
        <span className="pill">{s.balance} points</span>
      </div>

      <ul className="rows">
        {buyable.map(r => {
          const key = `buy-${r.id}`
          const afford = s.balance >= (r.cost ?? 0)
          return (
            <li key={r.id} className="row">
              <span className="row-name">{r.name}</span>
              <span className="cost">{r.cost}</span>
              <button className={armed === key ? 'btn small armed' : 'btn small'} disabled={!afford || busy}
                onClick={() => spend(key, async () => {
                  const res = await api.buy(r.id)
                  toast({ title: `Bought: ${res.reward.name}`, lines: [`${res.balance} points left. Enjoy it.`] })
                })}>
                {armed === key ? 'Tap to confirm' : 'Buy'}
              </button>
            </li>
          )
        })}
        <li className="row mystery">
          <span className="row-name">
            Mystery box
            <span className="muted small block">
              {pool.map(r => `${r.name} ${Math.round((r.mysteryWeight / poolTotal) * 100)}%`).join(', ')}
            </span>
          </span>
          <span className="cost">{MYSTERY_COST}</span>
          <button className={armed === 'mystery' ? 'btn small armed' : 'btn small'} disabled={s.balance < MYSTERY_COST || busy || pool.length === 0}
            onClick={() => spend('mystery', async () => {
              const res = await api.mystery()
              setReveal(res.reward)
            })}>
            {armed === 'mystery' ? 'Tap to confirm' : 'Open'}
          </button>
        </li>
      </ul>

      <section className="stack">
        <h2 className="section-title">Big rewards</h2>
        <p className="muted small">Unlocked by good weeks, not points. {s.goodWeeks} good {s.goodWeeks === 1 ? 'week' : 'weeks'} banked so far.</p>
        <ul className="rows">
          {s.milestones.map(m => (
            <li key={m.id} className="row">
              <span className="row-name">
                {m.name}
                <span className="muted small block">{m.needed} good weeks</span>
              </span>
              {m.claimedAt ? (
                <span className="muted small">Claimed {new Date(m.claimedAt).toLocaleDateString(undefined, { day: 'numeric', month: 'short' })}</span>
              ) : m.unlocked ? (
                <button className={armed === `m-${m.id}` ? 'btn small armed' : 'btn small primary'} disabled={busy}
                  onClick={() => spend(`m-${m.id}`, async () => {
                    await api.claim(m.id)
                    toast({ title: `${m.name} claimed`, lines: ['Go get it. You earned it.'] })
                  })}>
                  {armed === `m-${m.id}` ? 'Tap to confirm' : 'Claim'}
                </button>
              ) : (
                <span className="muted small">{Math.min(s.goodWeeks, m.needed)} of {m.needed}</span>
              )}
            </li>
          ))}
        </ul>
      </section>

      <button className="link" onClick={() => setEditing(true)}>Edit rewards and prices</button>

      {reveal && (
        <div className="overlay" role="dialog" aria-label="Mystery box result" onClick={() => setReveal(null)}>
          <div className="reveal">
            <p className="muted small">The box holds</p>
            <p className="reveal-name">{reveal.name}</p>
            <button className="btn primary" onClick={() => setReveal(null)}>Nice</button>
          </div>
        </div>
      )}
    </div>
  )
}

type Draft = { id: number | null; name: string; cost: string; weight: string }

function ShopEditor({ rewards, done, toast }: { rewards: Reward[]; done: () => Promise<void>; toast: (t: Toast) => void }) {
  const [rows, setRows] = useState<Draft[]>(() => rewards.map(r => ({
    id: r.id, name: r.name, cost: r.cost === null ? '' : String(r.cost), weight: String(r.mysteryWeight),
  })))
  const [busy, setBusy] = useState(false)

  const set = (i: number, patch: Partial<Draft>) => setRows(rs => rs.map((r, j) => (j === i ? { ...r, ...patch } : r)))

  const save = async () => {
    setBusy(true)
    try {
      const original = new Map(rewards.map(r => [r.id, r]))
      for (const d of rows) {
        if (!d.name.trim()) continue
        const cost = d.cost.trim() === '' ? null : parseInt(d.cost, 10)
        const weight = parseInt(d.weight || '0', 10) || 0
        if (cost !== null && (!Number.isFinite(cost) || cost < 1)) throw new Error(`Price for "${d.name}" must be a whole number above 0, or empty`)
        if (cost === null && weight === 0) throw new Error(`"${d.name}" needs a price or a mystery weight`)
        const payload = { name: d.name.trim(), cost, mysteryWeight: weight }
        if (d.id === null) {
          await api.createReward(payload)
        } else {
          const o = original.get(d.id)
          if (!o || o.name !== payload.name || o.cost !== payload.cost || o.mysteryWeight !== payload.mysteryWeight) {
            await api.updateReward({ id: d.id, ...payload })
          }
        }
      }
      toast({ title: 'Shop saved' })
      await done()
    } catch (e) {
      toast({ title: errText(e) })
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="stack-lg">
      <h2 className="section-title">Edit rewards</h2>
      <p className="muted small">Leave the price empty for a mystery-box-only prize. Weight sets how often the box draws it; 0 keeps it out of the box.</p>
      <div className="editor">
        <div className="editor-head" aria-hidden="true"><span>Reward</span><span>Price</span><span>Weight</span><span /></div>
        {rows.map((d, i) => (
          <div key={d.id ?? `new-${i}`} className="editor-row">
            <input aria-label="Reward name" value={d.name} onChange={e => set(i, { name: e.target.value })} />
            <input aria-label="Price" inputMode="numeric" value={d.cost} onChange={e => set(i, { cost: e.target.value.replace(/\D/g, '') })} />
            <input aria-label="Mystery weight" inputMode="numeric" value={d.weight} onChange={e => set(i, { weight: e.target.value.replace(/\D/g, '') })} />
            <button className="link danger" aria-label={`Remove ${d.name}`} disabled={busy} onClick={async () => {
              if (d.id === null) { setRows(rs => rs.filter((_, j) => j !== i)); return }
              if (!confirm(`Remove "${d.name}" from the shop?`)) return
              try {
                await api.removeReward(d.id)
                setRows(rs => rs.filter((_, j) => j !== i))
              } catch (e) {
                toast({ title: errText(e) })
              }
            }}>Remove</button>
          </div>
        ))}
      </div>
      <button className="link" onClick={() => setRows(rs => [...rs, { id: null, name: '', cost: '', weight: '0' }])}>Add a reward</button>
      <div className="actions">
        <button className="btn primary" disabled={busy} onClick={save}>Save shop</button>
        <button className="btn" disabled={busy} onClick={() => void done()}>Cancel</button>
      </div>
    </div>
  )
}
