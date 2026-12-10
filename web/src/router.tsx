import { useSyncExternalStore, type AnchorHTMLAttributes, type MouseEvent } from 'react'

// A small router over the History API: every page has its own URL, and moving
// between pages doesn't reload the app. The server answers any path with the app.

type EntryState = {
  /** Set on entries the app added, so going back stays inside it. */
  inApp?: boolean
  /** Where the page was scrolled to when it was left. */
  y?: number
} | null

const listeners = new Set<() => void>()

function subscribe(fn: () => void) {
  listeners.add(fn)
  window.addEventListener('popstate', fn)
  return () => {
    listeners.delete(fn)
    window.removeEventListener('popstate', fn)
  }
}

function currentPath() {
  return location.pathname.replace(/(.)\/+$/, '$1') // "/list/" is "/list"
}

export function usePath() {
  return useSyncExternalStore(subscribe, currentPath)
}

export function navigate(to: string, replace = false) {
  if (to === currentPath()) {
    window.scrollTo(0, 0)
    return
  }
  const here = history.state as EntryState
  if (replace) {
    history.replaceState(here, '', to)
  } else {
    history.replaceState({ ...here, y: window.scrollY }, '')
    history.pushState({ inApp: true }, '', to)
  }
  listeners.forEach(fn => fn())
}

/** Goes back if that stays in the app, otherwise (say, a shared link) to the fallback. */
export function goBack(fallback: string) {
  if ((history.state as EntryState)?.inApp) history.back()
  else navigate(fallback, true)
}

/** Where to scroll to on the current page: the saved spot after going back, else the top. */
export function savedScroll() {
  return (history.state as EntryState)?.y ?? 0
}

/** A real link, so opening in a new tab works; a plain click stays in the app. */
export function Link({ to, onClick, ...rest }: { to: string } & Omit<AnchorHTMLAttributes<HTMLAnchorElement>, 'href'>) {
  return (
    <a
      {...rest}
      href={to}
      onClick={(e: MouseEvent<HTMLAnchorElement>) => {
        onClick?.(e)
        if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
        e.preventDefault()
        navigate(to)
      }}
    />
  )
}
