import { useState } from 'react'
import { api, type Difficulty, type NoteTarget, type Outcome, type StartBody } from '../api'
import { hasDraft, HiddenNote, NoteEditor } from '../notes'
import { DueRevisions, NextUp, ProblemBody, RevisePrompt, type ReviseTarget } from '../problems'
import { cap, DifficultyPicker, Elapsed, errText, resultToast, type PageProps, type Toast } from '../ui'

/** The attempt that just ended: what to revise, and where its note goes. */
type JustFinished = { target: ReviseTarget; noteFor: NoteTarget; note: string }

export function SolvePage({ s, refresh, toast }: PageProps) {
  const [url, setUrl] = useState('')
  const [difficulty, setDifficulty] = useState<Difficulty>('medium')
  const [busy, setBusy] = useState(false)
  const [other, setOther] = useState(false)
  const [manual, setManual] = useState(false)
  const [minutes, setMinutes] = useState('')
  const [outcome, setOutcome] = useState<Outcome>('solved')
  const [daysAgo, setDaysAgo] = useState(0)
  const [after, setAfter] = useState<JustFinished | null>(null)
  const run = s.running

  const act = async (fn: () => Promise<void>) => {
    setBusy(true)
    try {
      await fn()
    } catch (e) {
      toast({ title: errText(e) })
    } finally {
      setBusy(false)
    }
  }

  const start = (b: StartBody) => act(async () => {
    await api.start(b)
    setAfter(null)
    await refresh()
  })

  if (run) {
    const rp = s.runningProblem
    // What to offer a revision for once this attempt is finished.
    const target: ReviseTarget | null = rp
      ? { problemId: rp.id, url: rp.url, title: rp.title, difficulty: rp.difficulty }
      : run.url ? { url: run.url, title: run.title || run.url, difficulty: run.difficulty as Difficulty } : null
    const finish = (o: Outcome) => act(async () => {
      const res = await api.finish(run.id, o)
      toast(resultToast(res))
      setAfter(target && { target, note: res.myNote, noteFor: rp ? { problemId: rp.id } : { attemptId: run.id } })
      await refresh()
    })
    return (
      <div className="stack-lg">
        <section className="timer">
          <p className="muted small">{cap(run.difficulty)}{rp?.topic ? ` · ${rp.topic}` : ''}</p>
          <h2 className="problem-title">
            {run.url ? <a href={run.url} target="_blank" rel="noreferrer">{run.title || run.url}</a> : (run.title || 'Untitled problem')}
          </h2>
          <Elapsed since={run.startedAt} big />
          {run.difficulty === 'medium' && <p className="muted small">Solve a medium in under 25:00 for +10.</p>}
        </section>
        {rp && <ProblemBody p={rp} />}
        <HiddenNote key={run.id} note={rp?.myNote ?? run.myNote} />
        <div className="actions">
          <button className="btn primary" disabled={busy} onClick={() => finish('solved')}>Solved</button>
          <button className="btn" disabled={busy} onClick={() => finish('stuck')}>Stuck, log the attempt</button>
          <button className="link danger" disabled={busy} onClick={() => act(async () => {
            if (!confirm('Discard this timer? Nothing will be logged.')) return
            await api.discard(run.id)
            toast({ title: 'Timer discarded' })
            await refresh()
          })}>Discard timer</button>
        </div>
      </div>
    )
  }

  if (after) return <AfterSolve key={after.target.url + after.target.title} {...after} close={() => { setAfter(null); void refresh() }} toast={toast} />

  return (
    <div className="stack-lg">
      {s.revisionsDue.length > 0 && <DueRevisions revs={s.revisionsDue} busy={busy} onStart={start} />}

      <NextUp next={s.nextUp} busy={busy} onStart={start} refresh={refresh} toast={toast} />

      <section className="stack">
        <button className="link" aria-expanded={other} onClick={() => setOther(o => !o)}>
          {other ? 'Hide' : 'Solving something else? Paste a link'}
        </button>
        {other && (
          <form
            className="stack panel"
            onSubmit={e => {
              e.preventDefault()
              void start({ url, difficulty })
              setUrl('')
            }}
          >
            <label className="field">
              <span>Problem link (optional)</span>
              <input type="url" inputMode="url" placeholder="https://leetcode.com/problems/…" value={url} onChange={e => setUrl(e.target.value)} />
            </label>
            <DifficultyPicker value={difficulty} onChange={setDifficulty} />
            <button className="btn primary" disabled={busy}>Start timer</button>
          </form>
        )}
      </section>

      <section className="stack">
        <button className="link" aria-expanded={manual} onClick={() => setManual(m => !m)}>
          {manual ? 'Hide' : 'Solved it without the timer? Log it here'}
        </button>
        {manual && (
          <form
            className="stack panel"
            onSubmit={e => {
              e.preventDefault()
              const mins = parseInt(minutes, 10)
              if (!mins || mins < 1) {
                toast({ title: 'Enter how many minutes it took' })
                return
              }
              void act(async () => {
                const res = await api.log({ url, difficulty, outcome, minutes: mins, daysAgo })
                toast(resultToast(res))
                if (res.canNote) {
                  setAfter({
                    target: { url: url.trim(), title: url.trim(), difficulty },
                    note: res.myNote, noteFor: { attemptId: res.attemptId },
                  })
                }
                setMinutes('')
                setUrl('')
                await refresh()
              })
            }}
          >
            <label className="field">
              <span>Problem link (optional)</span>
              <input type="url" inputMode="url" placeholder="https://leetcode.com/problems/…" value={url} onChange={e => setUrl(e.target.value)} />
            </label>
            <DifficultyPicker value={difficulty} onChange={setDifficulty} />
            <label className="field">
              <span>Minutes it took</span>
              <input type="number" inputMode="numeric" min={1} max={600} value={minutes} onChange={e => setMinutes(e.target.value)} />
            </label>
            <div className="seg" role="radiogroup" aria-label="Outcome">
              {(['solved', 'stuck'] as Outcome[]).map(o => (
                <button key={o} type="button" role="radio" aria-checked={outcome === o} className={outcome === o ? 'on' : ''} onClick={() => setOutcome(o)}>
                  {cap(o)}
                </button>
              ))}
            </div>
            <div className="seg" role="radiogroup" aria-label="When">
              {[0, 1].map(d => (
                <button key={d} type="button" role="radio" aria-checked={daysAgo === d} className={daysAgo === d ? 'on' : ''} onClick={() => setDaysAgo(d)}>
                  {d === 0 ? 'Today' : 'Yesterday'}
                </button>
              ))}
            </div>
            <button className="btn" disabled={busy}>Log it</button>
          </form>
        )}
      </section>
    </div>
  )
}

/** Right after finishing: write down what you learned, then pick a day to revise it. */
function AfterSolve({ target, noteFor, note, close, toast }: JustFinished & { close: () => void; toast: (t: Toast) => void }) {
  const [revised, setRevised] = useState(false)
  return (
    <div className="stack-lg">
      <section className="card stack" aria-label="Note">
        <h2 className="section-title">What did you learn?</h2>
        <p className="muted small">{target.title}. Your note stays with the problem, whenever you solve it again.</p>
        <NoteEditor target={noteFor} note={note} startOpen toast={toast} closed={() => { if (revised) close() }} />
      </section>
      {!revised && (
        <RevisePrompt target={target} toast={toast} done={() => {
          // Stay while there is unsaved text, so it isn't lost.
          if (hasDraft(noteFor)) setRevised(true)
          else close()
        }} />
      )}
    </div>
  )
}
