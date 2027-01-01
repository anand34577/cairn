import { useCallback, useEffect, useRef, useState } from 'react'

export type Task = {
  id: string; agent_id: string; chat_id: string; job_id?: string; parent_id?: string; replay_of?: string; skill?: string; title: string; state: 'queued' | 'working' | 'waiting' | 'finished'
  outcome?: 'done' | 'partly_done' | 'failed' | 'stopped'; reason?: string; proof?: Proof
  marked: boolean; read_private: boolean; saved_case: boolean
  cost: number; cost_limit: number; price_known: boolean; cost_is_most: boolean
  created_at: number; updated_at: number; finished_at?: number
}
export type Proof = 'checked' | 'confirmed' | 'not_checked' | 'did_not_work' | 'unknown'
export type Saved = { id: string; name: string; type: string; size: number }
export type Message = { id: string; chat_id: string; sender: 'owner' | 'helper' | 'cairn'; text: string; files?: Saved[]; task_id?: string; created_at: number }
export type Chat = { id: string; agent_id: string; channel: string; title: string; pinned?: boolean; options?: ChatOptions; created_at: number }
/** What was chosen for one chat. Nothing means as usual. */
export type ChatOptions = { model?: string; thinking?: string; off?: string[]; look_only?: boolean }
export type Said = { known: boolean; text: string; choices?: { text: string; command: string }[]; chat?: string }
export type Command = { name: string; about: string; args: boolean }
export type Skill = {
  id: string; name: string; about: string; needs: string[]; use: 'auto' | 'asked'; everyone: boolean; shared: boolean; state: 'on' | 'off' | 'suggested'; origin: string; source?: string; source_task_id?: string
  updated_at: number; choices?: Record<string, boolean>; mine: boolean; size: number; file_count: number
}
/** The same rule as on the server: who has a skill. */
export const allows = (k: Skill, agent: string) => k.state === 'on' && k.choices?.[''] !== false && (k.choices?.[agent] ?? k.everyone)
export type View = {
  agent: string; model: string; thinking: string; can_think: boolean; tokens: number; skills: string[]; asked: string[]
  parts: { source: string; name: string; text: string; tokens: number }[]; tools: { name: string; about: string; kind: string; state: string; always: boolean; tokens: number }[]
}
export type Step = {
  id: string; position: number; kind: 'model' | 'action' | 'question'; name: string; action_kind?: string; state: 'proposed' | 'waiting' | 'starting' | 'done' | 'failed' | 'unknown' | 'refused'
  proof?: Proof; reason?: string; destination?: string; has_input: boolean; has_output: boolean; can_undo: boolean; undone_at?: number
  input?: Record<string, unknown>; result?: string; team_task?: string; thinking?: string; purpose?: string
  tokens_in: number; tokens_reused: number; tokens_out: number; cost: number; started_at?: number; finished_at?: number
}
export type Story = { task: Task; steps: Step[]; team: Task[]; again: Task[]; messages: Message[]; agent: string; destinations: string[]; next_try?: number }
export type Card = {
  ability: string; kind: string; rule: string; fields: { name: string; value: string; origin?: string }[]; why: string; destination?: string
  outside: boolean; standing: boolean; whole_task: boolean; job?: string; phrase?: string
}
export type Approval = { id: string; step_id: string; task_id: string; chat_id: string; answer?: string; answered_on?: string; asked_at: number; expires_at: number; answered_at?: number; card?: Card }
export type Agent = {
  id: string; name: string; about: string; soul: string; work: string; model: string; thinking?: string; abilities: string[]; team: string[]; shared: boolean; main: boolean; mine: boolean; source?: string
}
export type Abilities = { reply: boolean; streaming: boolean; tools: boolean; images: boolean; space: number; millis: number; thinking?: string; think_off?: boolean; problem?: string; detail?: string }
export type Model = {
  name: string; type: string; model: string; url?: string; month?: number; thinking?: string; destination: string; price_known: boolean; free: boolean; has_key: boolean; used: boolean; fallback: boolean; test?: Abilities
}
export type Check = { name: string; state: 'ok' | 'off' | 'bad'; say: string; fix?: string; code?: string; place?: string }
export type Person = { id: string; name: string; role: 'owner' | 'admin' | 'member' | 'viewer'; language: string; time_zone: string; month_limit: number | null }
export type Session = { token: string; id: string; person: Person; language: string; helper: string; currency: string; time_zone: string; version: string; ready: boolean; can_listen: boolean }

export class Failure extends Error {
  constructor(public status: number, public code: string, message: string, public next = '', public details = '') { super(message) }
}

let token = ''
export const setToken = (t: string) => { token = t }

export async function api<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const headers: Record<string, string> = {}
  const raw = body instanceof Blob
  if (raw) headers['X-File-Name'] = encodeURIComponent(body instanceof File ? body.name : 'file')
  else if (body !== undefined) headers['Content-Type'] = 'application/json'
  if (method !== 'GET') headers['X-Cairn-Token'] = token
  if (method === 'POST') headers['Idempotency-Key'] = crypto.randomUUID()
  const go = () => fetch('/api/v1' + path, { method, headers, signal, body: raw ? body : body === undefined ? undefined : JSON.stringify(body) })
  let res: Response
  try {
    // A second try is safe: the same key means the server acts only once.
    res = await go().catch((e) => { if (signal?.aborted || method !== 'POST') throw e; return go() })
  } catch (e) {
    if (signal?.aborted) throw e
    throw new Failure(0, 'offline', '')
  }
  const data = await res.json().catch(() => ({}))
  if (!res.ok) throw new Failure(res.status, data.code ?? 'internal', data.message ?? '', data.next, data.details)
  return data as T
}

/** Loads data, and again whenever the page asks or a live event arrives. */
export function useLoad<T>(path: string | null, events: string[] = []) {
  const [data, setData] = useState<T>()
  const [error, setError] = useState<Failure>()
  const current = useRef(path)
  const load = useCallback(async () => {
    if (!path) return
    try {
      const d = await api<T>('GET', path)
      if (current.current === path) { setData(d); setError(undefined) }
    } catch (e) {
      if (current.current === path) setError(e as Failure)
    }
  }, [path])
  useEffect(() => {
    current.current = path
    setData(undefined); setError(undefined)
    void load()
  }, [path, load])
  const names = events.join(' ')
  useEffect(() => {
    let timer = 0
    const soon = () => { clearTimeout(timer); timer = window.setTimeout(load, 60) }
    const stops = [...names.split(' ').filter(Boolean), 'reload'].map((n) => on(n, soon))
    return () => { clearTimeout(timer); stops.forEach((s) => s()) }
  }, [names, load])
  return { data, error, load, setData }
}

// ---- Live updates ----

const kinds = ['message.added', 'task.updated', 'step.updated', 'text.added', 'thinking.added', 'text.reset', 'skills.changed', 'chat.updated', 'approval.asked', 'approval.closed', 'service.asked', 'settings.changed',
  'agents.changed', 'memory.changed', 'jobs.changed', 'connections.changed', 'health.changed', 'reload']
type Listener = (data: any) => void
const listeners = new Map<string, Set<Listener>>()
export function on(kind: string, fn: Listener) {
  if (!listeners.has(kind)) listeners.set(kind, new Set())
  listeners.get(kind)!.add(fn)
  return () => { listeners.get(kind)!.delete(fn) }
}
const tell = (kind: string, data: unknown) => listeners.get(kind)?.forEach((fn) => fn(data))

/** Answers as they are written, by task. */
export const writing = new Map<string, string>()
/** Thoughts as they come, by task. */
export const thoughts = new Map<string, string>()

export function listen(onState: (ok: boolean) => void) {
  let source: EventSource
  let timer = 0
  let lost = false
  const open = () => {
    source = new EventSource('/api/v1/events')
    source.onopen = () => {
      onState(true)
      if (lost) { lost = false; writing.clear(); thoughts.clear(); tell('reload', null) }
    }
    source.onerror = () => {
      onState(false)
      lost = true
      if (source.readyState === EventSource.CLOSED) { clearTimeout(timer); timer = window.setTimeout(open, 2000) }
    }
    for (const kind of kinds) source.addEventListener(kind, (e) => {
      const data = JSON.parse((e as MessageEvent).data)
      if (kind === 'text.reset') { writing.set(data.task_id, ''); thoughts.set(data.task_id, '') }
      if (kind === 'text.added' && writing.has(data.task_id)) writing.set(data.task_id, writing.get(data.task_id)! + data.text)
      if (kind === 'thinking.added' && thoughts.has(data.task_id)) thoughts.set(data.task_id, thoughts.get(data.task_id)! + data.text)
      if (kind === 'task.updated' && data.state === 'finished') { writing.delete(data.id); thoughts.delete(data.id) }
      tell(kind, data)
    })
  }
  open()
  return () => { clearTimeout(timer); source.close() }
}
