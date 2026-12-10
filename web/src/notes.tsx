import { useEffect, useState } from 'react'
import { api, ApiError, MAX_NOTE, type NoteTarget } from './api'
import { errText, type Toast } from './ui'

// Text typed but not saved, by problem. It outlives the editor, so switching
// pages or closing a row doesn't lose it.
type Draft = { text: string; base: string }
const drafts = new Map<string, Draft>()

function keyOf(t: NoteTarget) {
  return 'problemId' in t ? `p:${t.problemId}` : `a:${t.attemptId}`
}

export function hasDraft(t: NoteTarget) {
  return drafts.has(keyOf(t))
}

/** Shows a problem's note and lets him edit it. Plain text; line breaks are kept. */
export function NoteEditor({ target, note, startOpen, toast, saved, closed }: {
  target: NoteTarget
  note: string
  /** Start with the text box open. */
  startOpen?: boolean
  toast: (t: Toast) => void
  /** Called after a save, to reload whatever shows this note. */
  saved?: () => void
  /** Called when editing ends, saved or not. */
  closed?: () => void
}) {
  const key = keyOf(target)
  const [draft, setDraft] = useState<Draft | null>(() => drafts.get(key) ?? (startOpen ? { text: note, base: note } : null))
  const [shown, setShown] = useState(note) // what the server has, as far as we know
  const [busy, setBusy] = useState(false)
  const dirty = draft !== null && draft.text.trim() !== draft.base

  useEffect(() => { setShown(note) }, [note])

  // Closing the browser tab would lose the text, so the browser asks first.
  useEffect(() => {
    if (!dirty) return
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [dirty])

  const change = (d: Draft | null) => {
    setDraft(d)
    if (d && d.text.trim() !== d.base) drafts.set(key, d)
    else drafts.delete(key)
  }

  if (!draft) {
    return (
      <div className="stack-sm">
        {shown && <p className="my-note">{shown}</p>}
        <button className="link small" onClick={() => change({ text: shown, base: shown })}>
          {shown ? 'Edit note' : 'Add a note'}
        </button>
      </div>
    )
  }

  const save = async () => {
    setBusy(true)
    const body = draft.text.trim()
    try {
      await api.setNote(target, body, draft.base)
      change(null)
      setShown(body)
      toast({ title: body ? 'Note saved' : 'Note deleted' })
      saved?.()
      closed?.()
    } catch (e) {
      const current = e instanceof ApiError && e.status === 409 ? e.data?.current : undefined
      if (current !== undefined) {
        // Someone (likely Claude) edited it meanwhile: show both and let him decide.
        change({ text: [current, body].filter(Boolean).join('\n\n'), base: current })
        toast({ title: 'This note was changed somewhere else', lines: ['Both versions are in the box. Tidy up and save again.'] })
      } else {
        toast({ title: errText(e) })
      }
    } finally {
      setBusy(false)
    }
  }

  const deleting = draft.base !== '' && draft.text.trim() === ''
  return (
    <form className="stack-sm" onSubmit={e => { e.preventDefault(); void save() }}>
      <label className="field">
        <span>My note</span>
        <textarea
          className="note-box"
          rows={4}
          maxLength={MAX_NOTE}
          placeholder="The key idea, the mistake I made, what to remember next time"
          value={draft.text}
          onChange={e => change({ ...draft, text: e.target.value })}
        />
      </label>
      <div className="btn-row">
        <button className="btn small primary" disabled={busy || !dirty}>{deleting ? 'Delete note' : 'Save note'}</button>
        {(dirty || !startOpen) && (
          <button type="button" className="btn small" disabled={busy} onClick={() => {
            change(startOpen ? { text: draft.base, base: draft.base } : null)
            setShown(draft.base)
            closed?.()
          }}>{dirty ? 'Discard changes' : 'Cancel'}</button>
        )}
      </div>
    </form>
  )
}

/** A note behind a tap, for places where reading it would spoil a fresh attempt. */
export function HiddenNote({ note }: { note: string }) {
  const [open, setOpen] = useState(false)
  if (!note) return null
  return (
    <div className="stack-sm">
      {open && <p className="my-note">{note}</p>}
      <button className="link" aria-expanded={open} onClick={() => setOpen(o => !o)}>{open ? 'Hide my note' : 'Show my note'}</button>
    </div>
  )
}
