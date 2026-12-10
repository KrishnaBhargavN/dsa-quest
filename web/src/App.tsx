import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { api, ApiError, type LessonMeta, type StartBody, type Summary } from './api'
import { LessonsContext, LessonView, TheoryPage } from './lessons'
import { HistoryPage } from './pages/history'
import { HomePage } from './pages/home'
import { ShopPage } from './pages/shop'
import { SolvePage } from './pages/solve'
import { CalendarPage, ListPage } from './problems'
import { goBack, Link, navigate, savedScroll, usePath } from './router'
import { errText, type Toast } from './ui'

const PAGES: Record<string, string> = {
  '/': 'Home',
  '/solve': 'Solve',
  '/list': 'List',
  '/calendar': 'Calendar',
  '/theory': 'Theory',
  '/shop': 'Shop',
  '/history': 'History',
}
const TABS = ['/', '/solve', '/list', '/shop', '/history']
/** Pages that live under the List tab, with links between them. */
const LIST_PAGES = ['/list', '/calendar', '/theory']

export default function App() {
  const [auth, setAuth] = useState<'checking' | 'out' | 'in'>('checking')
  const [fatal, setFatal] = useState('')
  const [summary, setSummary] = useState<Summary | null>(null)
  const [toast, setToast] = useState<Toast>(null)
  const toastTimer = useRef<number | undefined>(undefined)
  const [lessonIndex, setLessonIndex] = useState<LessonMeta[]>([])

  const path = usePath()
  const lessonId = /^\/theory\/([^/]+)$/.exec(path)?.[1] ?? null
  const known = lessonId !== null || path in PAGES

  // A lesson covers the page it was opened from. That page stays mounted but
  // hidden, so going back finds it just as it was.
  const [page, setPage] = useState(lessonId ? '/theory' : path)
  if (known && !lessonId && page !== path) setPage(path)

  useEffect(() => {
    if (!known) navigate('/', true)
  }, [known])

  const title = lessonId ? lessonIndex.find(l => l.id === lessonId)?.title : PAGES[path]
  useEffect(() => {
    document.title = title && path !== '/' ? `${title} · DSA Quest` : 'DSA Quest'
  }, [title, path])

  // On the first page the browser decides, so a refresh keeps its place.
  const lastPath = useRef(path)
  useLayoutEffect(() => {
    if (lastPath.current === path) return
    lastPath.current = path
    window.scrollTo(0, savedScroll())
  }, [path])

  const showToast = useCallback((t: Toast) => {
    window.clearTimeout(toastTimer.current)
    setToast(t)
    toastTimer.current = window.setTimeout(() => setToast(null), 4200)
  }, [])

  const refresh = useCallback(async () => {
    try {
      setSummary(await api.summary())
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) setAuth('out')
      else showToast({ title: errText(e) })
    }
  }, [showToast])

  const startProblem = useCallback(async (b: StartBody) => {
    await api.start(b)
    await refresh()
    navigate('/solve')
  }, [refresh])

  useEffect(() => {
    api.me()
      .then(() => setAuth('in'))
      .catch(e => {
        if (e instanceof ApiError && e.status === 401) setAuth('out')
        else setFatal(errText(e))
      })
  }, [])

  useEffect(() => {
    if (auth !== 'in') return
    void refresh()
    api.lessons().then(setLessonIndex).catch(() => setLessonIndex([]))
  }, [auth, refresh])

  useEffect(() => {
    const onFocus = () => { if (auth === 'in') void refresh() }
    window.addEventListener('focus', onFocus)
    return () => window.removeEventListener('focus', onFocus)
  }, [auth, refresh])

  if (fatal) {
    return (
      <main className="center-screen">
        <h1 className="wordmark">DSA Quest</h1>
        <p className="muted">{fatal}</p>
        <button className="btn" onClick={() => location.reload()}>Try again</button>
      </main>
    )
  }
  if (auth === 'checking') return <main className="center-screen"><p className="muted">Loading</p></main>
  if (auth === 'out') return <Login onIn={() => setAuth('in')} />

  const props = { s: summary!, refresh, toast: showToast }
  return (
    <LessonsContext.Provider value={lessonIndex}>
    {lessonId && <LessonView key={lessonId} id={lessonId} close={() => goBack('/theory')} />}
    <div className="app" hidden={lessonId !== null}>
      <header className="topbar">
        <Link className="wordmark" to="/">DSA Quest</Link>
        <button className="link" onClick={async () => { await api.logout(); setAuth('out') }}>Log out</button>
      </header>
      <main className="screen">
        {LIST_PAGES.includes(page) && (
          <nav className="subnav" aria-label="List pages">
            {LIST_PAGES.map(p => (
              <Link key={p} to={p} className={page === p ? 'on' : ''} aria-current={page === p ? 'page' : undefined}>{PAGES[p]}</Link>
            ))}
          </nav>
        )}
        {!summary ? <p className="muted">Loading</p> : (
          <>
            {page === '/' && <HomePage {...props} />}
            {page === '/solve' && <SolvePage {...props} />}
            {page === '/list' && <ListPage startProblem={startProblem} toast={showToast} />}
            {page === '/calendar' && <CalendarPage startProblem={startProblem} toast={showToast} />}
            {page === '/theory' && <TheoryPage />}
            {page === '/shop' && <ShopPage {...props} />}
            {page === '/history' && <HistoryPage toast={showToast} />}
          </>
        )}
      </main>
      {toast && (
        <div className="toast" role="status" onClick={() => setToast(null)}>
          <strong>{toast.title}</strong>
          {toast.lines?.map(l => <span key={l}>{l}</span>)}
        </div>
      )}
      <nav className="tabbar" aria-label="Sections">
        {TABS.map(t => {
          const on = t === page || (t === '/list' && LIST_PAGES.includes(page))
          return (
            <Link key={t} to={t} className={on ? 'tab on' : 'tab'} aria-current={t === page ? 'page' : on ? 'true' : undefined}>
              {t === '/solve' && summary?.running ? <span className="dot" aria-label="timer running" /> : null}
              {PAGES[t]}
            </Link>
          )
        })}
      </nav>
    </div>
    </LessonsContext.Provider>
  )
}

// ---------------------------------------------------------------- login

function Login({ onIn }: { onIn: () => void }) {
  const [pw, setPw] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  return (
    <main className="center-screen">
      <h1 className="wordmark big">DSA Quest</h1>
      <form
        className="stack"
        onSubmit={async e => {
          e.preventDefault()
          setBusy(true)
          setErr('')
          try {
            await api.login(pw)
            onIn()
          } catch (ex) {
            setErr(errText(ex))
          } finally {
            setBusy(false)
          }
        }}
      >
        <label className="field">
          <span>Password</span>
          <input type="password" autoComplete="current-password" value={pw} onChange={e => setPw(e.target.value)} autoFocus />
        </label>
        {err && <p className="error">{err}</p>}
        <button className="btn primary" disabled={busy || !pw}>{busy ? 'Checking' : 'Log in'}</button>
      </form>
    </main>
  )
}
