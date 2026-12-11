export type Difficulty = 'easy' | 'medium' | 'hard'
export type Outcome = 'solved' | 'stuck'

export interface Attempt {
  id: number
  kind: 'problem' | 'chess'
  url: string
  title: string
  difficulty: Difficulty | ''
  startedAt: string
  endedAt: string | null
  outcome: Outcome | ''
  minutes: number | null
  points: number
  /** His note on the problem, shared by every attempt at it. */
  myNote: string
  /** False when the attempt has no link, so there is no problem to attach a note to. */
  canNote: boolean
}

export interface Award { reason: string; points: number }
export interface Result { attemptId: number; myNote: string; canNote: boolean; awards: Award[]; earned: number; balance: number }

export interface Reward { id: number; name: string; cost: number | null; mysteryWeight: number }
export interface SpendResult { reward: Reward; spent: number; balance: number }

export interface Milestone { id: number; name: string; needed: number; claimedAt: string | null; unlocked: boolean }

export interface Summary {
  balance: number
  todayPoints: number
  week: {
    start: string
    days: { date: string; active: boolean; isToday: boolean; future: boolean }[]
    activeCount: number
    needed: number
    skipPassesLeft: number
    goodWeek: boolean
  }
  goodWeeks: number
  milestones: Milestone[]
  nextReward: { name: string; cost: number; need: number } | null
  running: Attempt | null
  runningProblem: Problem | null
  nextUp: Problem | null
  revisionsDue: Revision[]
}

export type Status = 'todo' | 'solved' | 'stuck' | 'before'

export interface Problem {
  id: string
  ord: number
  phase: number | null
  topic?: string
  title: string
  url: string
  difficulty: Difficulty
  note: string
  description: string
  hints: string[]
  blind: boolean
  custom: boolean
  status: Status
  redo: boolean
  revisionDue: string | null
  lessonId: string
  firstOfTopic: boolean
  /** What he wrote about it; `note` above is the list's own remark. */
  myNote: string
  /** His theory pages linked to it; empty while a blind topic is hidden. */
  theory: { id: string; title: string }[]
}

/** Which problem a note is for: a list problem, or whatever an attempt was on. */
export type NoteTarget = { problemId: string } | { attemptId: number }
/** Longest note, as on the server. */
export const MAX_NOTE = 10_000

/** A theory page he or Claude wrote, as opposed to a built-in lesson. */
export interface TheoryMeta { id: string; title: string; topic: string | null; problemIds: string[]; updatedAt: string }
export interface TheoryPage {
  id: string
  title: string
  topic: string | null
  body: string
  problems: { id: string; title: string; status: Status }[]
  /** Goes up by one on every save. */
  version: number
  createdAt: string
  updatedAt: string
}
export interface TheoryInput { title: string; topic: string; body: string; problemIds: string[] }
/** Longest title and body, as on the server. */
export const MAX_THEORY_TITLE = 120
export const MAX_THEORY_BODY = 50_000

export interface LessonMeta { id: string; title: string; group: string; order: number; topics: string[]; minutes: number; summary: string }
export interface Lesson extends LessonMeta { body: string }

export interface ProblemList { problems: Problem[]; nextId: string; done: number; total: number }

export interface ProblemInput {
  title: string
  url: string
  difficulty: Difficulty
  topic: string
  description: string
  hints: string[]
  placement?: 'next' | 'end'
}

export interface Revision {
  id: number
  problemId?: string
  url: string
  title: string
  difficulty: Difficulty
  due: string
  doneAt: string | null
}

export interface RevisionInput {
  problemId?: string
  url?: string
  title?: string
  difficulty?: Difficulty
  inDays?: number
  due?: string
}

/** What starting a timer needs: a list problem, or a link and difficulty. */
export type StartBody = { problemId?: string; url?: string; title?: string; difficulty?: Difficulty }

export interface Redemption { at: string; name: string; spent: number; reason: string }
export interface WeekStat { weekStart: string; solved: number; medianMinutes: number | null }

/** What some refusals send along: the text or page as it is on the server now. */
type ErrorData = { current?: string; currentPage?: TheoryPage }

export class ApiError extends Error {
  constructor(public status: number, message: string, public data?: ErrorData) {
    super(message)
  }
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    credentials: 'same-origin',
    headers: {
      'X-DQ': '1',
      ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}),
    },
    body: body !== undefined ? JSON.stringify(body) : undefined,
  })
  let data: unknown = null
  try {
    data = await res.json()
  } catch {
    // empty or non-JSON body
  }
  if (!res.ok) {
    const msg = (data as { error?: string } | null)?.error ?? `Request failed (${res.status})`
    throw new ApiError(res.status, msg, (data as ErrorData | null) ?? undefined)
  }
  return data as T
}

export const api = {
  me: () => call<{ ok: boolean }>('GET', '/api/me'),
  login: (password: string) => call<{ ok: boolean }>('POST', '/api/login', { password }),
  logout: () => call<{ ok: boolean }>('POST', '/api/logout'),
  summary: () => call<Summary>('GET', '/api/summary'),
  start: (b: StartBody) => call<Attempt>('POST', '/api/attempts', b),
  finish: (id: number, outcome: Outcome) => call<Result>('POST', `/api/attempts/${id}/finish`, { outcome }),
  discard: (id: number) => call<{ ok: boolean }>('DELETE', `/api/attempts/${id}`),
  log: (b: { problemId?: string; url: string; difficulty: Difficulty; outcome: Outcome; minutes: number; daysAgo: number }) =>
    call<Result>('POST', '/api/attempts/log', b),
  chess: () => call<Result>('POST', '/api/chess'),
  history: () => call<{ attempts: Attempt[]; redemptions: Redemption[] }>('GET', '/api/history'),
  mediumStats: () => call<WeekStat[]>('GET', '/api/stats/mediums'),
  rewards: () => call<Reward[]>('GET', '/api/rewards'),
  createReward: (r: Omit<Reward, 'id'>) => call<{ ok: boolean }>('POST', '/api/rewards', r),
  updateReward: (r: Reward) => call<{ ok: boolean }>('PUT', `/api/rewards/${r.id}`, r),
  removeReward: (id: number) => call<{ ok: boolean }>('DELETE', `/api/rewards/${id}`),
  buy: (id: number) => call<SpendResult>('POST', `/api/rewards/${id}/buy`),
  mystery: () => call<SpendResult>('POST', '/api/mystery'),
  claim: (id: number) => call<{ ok: boolean }>('POST', `/api/milestones/${id}/claim`),
  problems: () => call<ProblemList>('GET', '/api/problems'),
  createProblem: (p: ProblemInput) => call<{ id: string }>('POST', '/api/problems', p),
  updateProblem: (id: string, p: ProblemInput) => call<{ ok: boolean }>('PUT', `/api/problems/${id}`, p),
  removeProblem: (id: string) => call<{ ok: boolean }>('DELETE', `/api/problems/${id}`),
  doneBefore: (id: string, on: boolean) => call<{ ok: boolean }>(on ? 'POST' : 'DELETE', `/api/problems/${id}/before`),
  /** base is the text the edit started from; the server refuses (409) if the note has changed since. */
  setNote: (t: NoteTarget, body: string, base: string) =>
    call<{ ok: boolean }>('PUT', 'problemId' in t ? `/api/problems/${t.problemId}/note` : `/api/attempts/${t.attemptId}/note`, { body, base }),
  revisions: (from: string, to: string) =>
    call<{ today: string; revisions: Revision[] }>('GET', `/api/revisions?from=${from}&to=${to}`),
  scheduleRevision: (r: RevisionInput) => call<Revision>('POST', '/api/revisions', r),
  moveRevision: (id: number, due: string) => call<{ ok: boolean }>('PUT', `/api/revisions/${id}`, { due }),
  revisionDone: (id: number) => call<{ ok: boolean }>('POST', `/api/revisions/${id}/done`),
  theoryPages: (search = '') => call<TheoryMeta[]>('GET', `/api/theory?search=${encodeURIComponent(search)}`),
  theoryPage: (id: string) => call<TheoryPage>('GET', `/api/theory/${id}`),
  createTheory: (p: TheoryInput) => call<TheoryPage>('POST', '/api/theory', p),
  /** version is the one the edit started from; the server refuses (409) if the page has changed since. */
  updateTheory: (id: string, p: TheoryInput & { version: number }) => call<TheoryPage>('PUT', `/api/theory/${id}`, p),
  deleteTheory: (id: string) => call<{ ok: boolean }>('DELETE', `/api/theory/${id}`),
  lessons: () => call<LessonMeta[]>('GET', '/api/lessons'),
  lesson: (id: string) => call<Lesson>('GET', `/api/lessons/${id}`),
  deleteRevision: (id: number) => call<{ ok: boolean }>('DELETE', `/api/revisions/${id}`),
}

export const MYSTERY_COST = 40

const reasonLabels: Record<string, string> = {
  solve: 'Solved',
  fast_bonus: 'Under 25 minutes',
  attempt: 'Honest attempt',
  chess: 'Chess project session',
  good_week: 'Good week bonus',
}

export function reasonLabel(reason: string): string {
  return reasonLabels[reason] ?? reason
}
