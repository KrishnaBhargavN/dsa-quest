import { useContext, useDeferredValue, useEffect, useId, useState, type ReactNode } from 'react'
import {
  api, ApiError, MAX_THEORY_BODY, MAX_THEORY_TITLE,
  type Problem, type TheoryMeta, type TheoryPage as Page,
} from '../api'
import { LessonIndex, LessonsContext } from '../lessons'
import { StatusMark } from '../problems'
import { RichMarkdown } from '../richmd'
import { goBack, Link, navigate } from '../router'
import { errText, type Toast } from '../ui'

const pageURL = (id: string) => `/theory/pages/${id}`

function fmtDate(iso: string) {
  return new Date(iso).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' })
}

// ---------------------------------------------------------------- list

/** His own pages, then the built-in lessons. stamp changes when a page was saved or deleted. */
export function TheoryPage({ stamp, toast }: { stamp: number; toast: (t: Toast) => void }) {
  const lessons = useContext(LessonsContext)
  const [all, setAll] = useState<TheoryMeta[] | null>(null)
  const [search, setSearch] = useState('')
  const [found, setFound] = useState<TheoryMeta[] | null>(null) // null: no search
  const [topic, setTopic] = useState('')
  const [err, setErr] = useState('')

  useEffect(() => {
    let live = true
    api.theoryPages().then(p => { if (live) { setAll(p); setErr('') } }).catch(e => { if (live) setErr(errText(e)) })
    return () => { live = false }
  }, [stamp])

  // The server searches, because bodies aren't loaded here.
  const query = search.trim()
  useEffect(() => {
    if (!query) { setFound(null); return }
    let live = true
    const t = window.setTimeout(() => {
      api.theoryPages(query).then(p => { if (live) setFound(p) }).catch(e => { if (live) toast({ title: errText(e) }) })
    }, 250)
    return () => { live = false; window.clearTimeout(t) }
  }, [query, stamp, toast])

  const topics = [...new Set((all ?? []).flatMap(p => p.topic ?? []))].sort()
  const filter = topics.includes(topic) ? topic : '' // the last page of a topic may be gone
  const pages = ((query && found) || all || []).filter(p => !filter || p.topic === filter)

  return (
    <div className="stack-lg">
      <section className="stack" aria-label="My theory pages">
        <div className="shop-head">
          <h2 className="section-title">My pages</h2>
          {all && all.length > 0 && <Link className="btn small primary" to="/theory/new">Create page</Link>}
        </div>
        {err && <p className="error">{err}</p>}
        {!all && !err && <p className="muted">Loading your pages</p>}
        {all?.length === 0 && (
          <div className="card stack">
            <h3 className="problem-title">Start your first theory page</h3>
            <p className="muted">Write up a pattern once, with its template and how to spot it, and link every problem that uses it.</p>
            <Link className="btn primary" to="/theory/new">Create page</Link>
          </div>
        )}
        {all && all.length > 0 && (
          <>
            <div className="theory-filters">
              <label className="field">
                <span>Search</span>
                <input type="search" placeholder="Titles and text" value={search} onChange={e => setSearch(e.target.value)} />
              </label>
              <label className="field">
                <span>Topic</span>
                <select value={filter} onChange={e => setTopic(e.target.value)}>
                  <option value="">All topics</option>
                  {topics.map(t => <option key={t}>{t}</option>)}
                </select>
              </label>
            </div>
            {pages.length === 0
              ? <p className="muted small">No pages match.</p>
              : (
                <ul className="picks">
                  {pages.map(p => (
                    <li key={p.id}>
                      <Link to={pageURL(p.id)}>
                        <span>{p.title}</span>
                        <span className="meta">
                          {p.topic && <span>{p.topic}</span>}
                          <span>{p.problemIds.length} linked problem{p.problemIds.length === 1 ? '' : 's'}</span>
                          <span>Updated {fmtDate(p.updatedAt)}</span>
                        </span>
                      </Link>
                    </li>
                  ))}
                </ul>
              )}
          </>
        )}
      </section>
      <LessonIndex lessons={lessons} />
    </div>
  )
}

// ---------------------------------------------------------------- loading one page

function usePage(id: string | null) {
  const [page, setPage] = useState<Page | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => {
    if (!id) return
    let live = true
    api.theoryPage(id)
      .then(p => { if (live) setPage(p) })
      .catch(e => { if (live) setErr(e instanceof ApiError && e.status === 404 ? 'There is no theory page here. It may have been deleted.' : errText(e)) })
    return () => { live = false }
  }, [id])
  return { page, err }
}

function Bar({ back, children }: { back: () => void; children?: ReactNode }) {
  return (
    <div className="detail-bar">
      <button className="btn small" onClick={back}>‹ Back</button>
      {children}
    </div>
  )
}

// ---------------------------------------------------------------- view

export function TheoryView({ id }: { id: string }) {
  const { page, err } = usePage(id)
  useEffect(() => { if (page) document.title = `${page.title} · DSA Quest` }, [page])
  return (
    <div>
      <Bar back={() => goBack('/theory')}>
        {page && <Link className="btn small" to={`${pageURL(id)}/edit`}>Edit</Link>}
      </Bar>
      {err && <p className="error">{err}</p>}
      {!page && !err && <p className="muted">Loading</p>}
      {page && (
        <article>
          <h2 className="lesson-title">{page.title}</h2>
          <p className="meta theory-meta">
            {page.topic && <span>{page.topic}</span>}
            <span>Updated {fmtDate(page.updatedAt)}</span>
          </p>
          {page.problems.length > 0 && (
            <ul className="chips" aria-label="Linked problems">
              {page.problems.map(p => (
                <li key={p.id}>
                  <Link className="chip" to={`/list/${p.id}`}><StatusMark status={p.status} />{p.title}</Link>
                </li>
              ))}
            </ul>
          )}
          <RichMarkdown source={page.body} />
        </article>
      )}
    </div>
  )
}

// ---------------------------------------------------------------- edit

type Form = { title: string; topic: string; body: string; problems: { id: string; title: string }[] }
type Draft = { form: Form; base: Page | null } // base: the saved page the edit started from

// Unsaved edits by page ID ('' for a new page), so switching pages doesn't lose them.
const drafts = new Map<string, Draft>()

function formOf(p: Page | null): Form {
  return p
    ? { title: p.title, topic: p.topic ?? '', body: p.body, problems: p.problems.map(({ id, title }) => ({ id, title })) }
    : { title: '', topic: '', body: '', problems: [] }
}

function same(a: unknown, b: unknown) {
  return JSON.stringify(a) === JSON.stringify(b)
}

/** id is null for a new page. */
export function TheoryEditor({ id, changed, toast }: { id: string | null; changed: () => void; toast: (t: Toast) => void }) {
  const { page, err } = usePage(id)
  const draft = drafts.get(id ?? '')
  useEffect(() => { document.title = `${id ? 'Edit theory page' : 'New theory page'} · DSA Quest` }, [id])
  if (err) return <div><Bar back={() => goBack('/theory')} /><p className="error">{err}</p></div>
  if (id && !page) return <p className="muted">Loading</p>
  return <EditorForm start={draft ?? { form: formOf(page), base: page }} changed={changed} toast={toast} />
}

function EditorForm({ start, changed, toast }: { start: Draft; changed: () => void; toast: (t: Toast) => void }) {
  const [{ form, base }, setDraft] = useState(start)
  const [other, setOther] = useState<Page | null>(null) // what someone else saved meanwhile
  const [problems, setProblems] = useState<Problem[]>([])
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const topicList = useId()
  const preview = useDeferredValue(form.body)
  const key = base?.id ?? ''
  const dirty = !same(form, formOf(base))
  const back = base ? pageURL(base.id) : '/theory'

  useEffect(() => {
    api.problems().then(l => setProblems(l.problems)).catch(e => setErr(errText(e)))
  }, [])

  useEffect(() => {
    if (!dirty) return
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [dirty])

  const change = (d: Draft) => {
    setDraft(d)
    if (same(d.form, formOf(d.base))) drafts.delete(key)
    else drafts.set(key, d)
  }
  const set = (patch: Partial<Form>) => change({ base, form: { ...form, ...patch } })

  const save = async () => {
    setBusy(true)
    setErr('')
    const body = { title: form.title, topic: form.topic, body: form.body, problemIds: form.problems.map(p => p.id) }
    try {
      const saved = base ? await api.updateTheory(base.id, { version: base.version, ...body }) : await api.createTheory(body)
      drafts.delete(key)
      changed()
      toast({ title: base ? 'Page saved' : 'Page created' })
      if (base) goBack(pageURL(saved.id))
      else navigate(pageURL(saved.id), true)
    } catch (e) {
      const now = e instanceof ApiError && e.status === 409 ? e.data?.currentPage : undefined
      if (now && base) {
        // Keep what he changed here, take the rest from the version just saved.
        const was = formOf(base), theirs = formOf(now)
        const pick = <K extends keyof Form>(k: K): Form[K] => (same(form[k], was[k]) ? theirs[k] : form[k])
        change({ base: now, form: { title: pick('title'), topic: pick('topic'), body: pick('body'), problems: pick('problems') } })
        setOther(now)
        window.scrollTo(0, 0)
      } else {
        setErr(errText(e))
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="stack-lg" onSubmit={e => { e.preventDefault(); void save() }}>
      <Bar back={() => goBack(back)}>
        <span className="muted small">{dirty ? 'Unsaved changes' : ''}</span>
      </Bar>
      <h2 className="lesson-title">{base ? 'Edit page' : 'New theory page'}</h2>

      {other && (
        <section className="new-topic" role="alert">
          <p><strong>This page was changed somewhere else.</strong> Nothing was saved. Your edits are still below; saving now replaces the other version.</p>
          <details>
            <summary>Show the other version's text</summary>
            <pre className="md-code">{other.body}</pre>
          </details>
          <button type="button" className="btn small" onClick={() => {
            if (!confirm('Drop your edits and use the other version?')) return
            change({ base: other, form: formOf(other) })
            setOther(null)
          }}>Use the other version</button>
        </section>
      )}

      <div className="theory-filters">
        <label className="field">
          <span>Title</span>
          <input required maxLength={MAX_THEORY_TITLE} value={form.title} onChange={e => set({ title: e.target.value })} />
        </label>
        <label className="field">
          <span>Topic (optional)</span>
          <input list={topicList} maxLength={80} value={form.topic} onChange={e => set({ topic: e.target.value })} />
          <datalist id={topicList}>
            {[...new Set(problems.flatMap(p => p.topic || []))].sort().map(t => <option key={t} value={t} />)}
          </datalist>
        </label>
      </div>

      <ProblemPicker all={problems} picked={form.problems} onChange={ps => set({ problems: ps })} />

      <div className="theory-write">
        <label className="field">
          <span>Text (Markdown)</span>
          <textarea className="theory-box" required maxLength={MAX_THEORY_BODY} spellCheck rows={16} value={form.body}
            placeholder={'## How to recognise it\n\n## Template\n\n```java\n// code\n```'}
            onChange={e => set({ body: e.target.value })} />
        </label>
        <section className="theory-preview" aria-label="Preview">
          <p className="eyebrow">Preview</p>
          {preview.trim() ? <RichMarkdown source={preview} /> : <p className="muted small">What you write shows up here.</p>}
        </section>
      </div>

      {err && <p className="error" role="alert">{err}</p>}
      <div className="btn-row">
        <button className="btn small primary" disabled={busy || !dirty || !form.title.trim() || !form.body.trim()}>{base ? 'Save page' : 'Create page'}</button>
        <button type="button" className="btn small" disabled={busy} onClick={() => {
          if (dirty && !confirm('Discard your changes?')) return
          drafts.delete(key)
          goBack(back)
        }}>Cancel</button>
      </div>
      {base && (
        <button type="button" className="link danger small" disabled={busy} onClick={async () => {
          if (!confirm(`Delete "${base.title}"? This can't be undone.`)) return
          setBusy(true)
          try {
            await api.deleteTheory(base.id)
            drafts.delete(key)
            changed()
            toast({ title: 'Page deleted' })
            navigate('/theory', true)
          } catch (e) {
            setErr(errText(e))
            setBusy(false)
          }
        }}>Delete page</button>
      )}
    </form>
  )
}

function ProblemPicker({ all, picked, onChange }: {
  all: Problem[]
  picked: Form['problems']
  onChange: (p: Form['problems']) => void
}) {
  const [search, setSearch] = useState('')
  const q = search.trim().toLowerCase()
  // A blind problem's topic is hidden until it's finished, and a link to a
  // theory page would give it away. The server refuses these too.
  const matches = q
    ? all.filter(p => !(p.blind && p.status === 'todo') && !picked.some(x => x.id === p.id) &&
        (p.title.toLowerCase().includes(q) || p.id.toLowerCase().includes(q))).slice(0, 8)
    : []
  const add = (p: Problem) => { onChange([...picked, { id: p.id, title: p.title }]); setSearch('') }
  return (
    <section className="stack-sm" aria-label="Linked problems">
      {picked.length > 0 && (
        <ul className="chips">
          {picked.map(p => (
            <li key={p.id} className="chip">
              {p.title}
              <button type="button" aria-label={`Unlink ${p.title}`} onClick={() => onChange(picked.filter(x => x.id !== p.id))}>×</button>
            </li>
          ))}
        </ul>
      )}
      <label className="field">
        <span>Link a problem (optional)</span>
        <input type="search" placeholder="Title or ID, like lc-45" value={search} onChange={e => setSearch(e.target.value)}
          onKeyDown={e => {
            if (e.key !== 'Enter' || e.nativeEvent.isComposing) return
            e.preventDefault() // would submit the page
            if (matches.length > 0) add(matches[0])
          }} />
      </label>
      {q && (matches.length > 0
        ? (
          <ul className="picks">
            {matches.map(p => (
              <li key={p.id}>
                <button type="button" onClick={() => add(p)}>
                  <span>{p.title}</span>
                  <span className="muted small">{p.id}{p.topic ? ` · ${p.topic}` : ''}</span>
                </button>
              </li>
            ))}
          </ul>
        )
        : <p className="muted small">No match. Blind problems can be linked once you've finished them.</p>)}
    </section>
  )
}
