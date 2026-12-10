import { createContext, useContext, useEffect, useState } from 'react'
import { api, type Lesson, type LessonMeta } from './api'
import { Markdown } from './md'
import { Link } from './router'
import { errText } from './ui'

export const LessonsContext = createContext<LessonMeta[]>([])

/** A one-line link to a lesson, e.g. on a problem card. */
export function LessonLink({ id, prefix = 'Theory' }: { id: string; prefix?: string }) {
  const index = useContext(LessonsContext)
  const meta = index.find(l => l.id === id)
  if (!meta) return null
  return (
    <Link className="lesson-link" to={`/theory/${id}`}>
      <span>{prefix}: {meta.title}</span>
      <span className="muted small">{meta.minutes} min read</span>
    </Link>
  )
}

/** Full-screen reader at /theory/<id>. */
export function LessonView({ id, close }: { id: string; close: () => void }) {
  const [lesson, setLesson] = useState<Lesson | null>(null)
  const [err, setErr] = useState('')

  useEffect(() => {
    let live = true
    api.lesson(id).then(l => { if (live) setLesson(l) }).catch(e => { if (live) setErr(errText(e)) })
    return () => { live = false }
  }, [id])

  return (
    <div className="lesson" role="dialog" aria-label={lesson?.title ?? 'Lesson'}>
      <header className="lesson-bar">
        <button className="btn small" onClick={close}>‹ Back</button>
        {lesson && <span className="muted small">{lesson.group} · {lesson.minutes} min</span>}
      </header>
      <article className="lesson-body">
        {err && <p className="error">{err}</p>}
        {!lesson && !err && <p className="muted">Loading</p>}
        {lesson && (
          <>
            <h2 className="lesson-title">{lesson.title}</h2>
            <p className="lesson-summary">{lesson.summary}</p>
            <Markdown source={lesson.body} />
          </>
        )}
      </article>
    </div>
  )
}

/** Every lesson, grouped. */
export function TheoryPage() {
  const index = useContext(LessonsContext)
  if (index.length === 0) return <p className="muted">Loading the lessons</p>
  const groups: { name: string; items: LessonMeta[] }[] = []
  for (const l of index) {
    const g = groups.find(x => x.name === l.group)
    if (g) g.items.push(l)
    else groups.push({ name: l.group, items: [l] })
  }
  return (
    <div className="stack-lg">
      <div className="shop-head">
        <h2 className="section-title">Theory</h2>
        <span className="muted small">{index.length} lessons</span>
      </div>
      {groups.map(g => (
        <section key={g.name} className="stack-sm">
          <h3 className="topic">{g.name}</h3>
          <ul className="picks">
            {g.items.map(l => (
              <li key={l.id}>
                <Link to={`/theory/${l.id}`}>
                  <span>{l.title}</span>
                  <span className="muted small">{l.summary}</span>
                </Link>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  )
}
