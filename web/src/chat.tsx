import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import Markdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { api, Failure, on, thoughts, useLoad, writing, type Agent, type Chat, type ChatOptions, type Command, type Message, type Model, type Said, type Saved, type Session, type Step, type Task } from './api'
import { ApprovalCard, ServiceQuestions, useApprovals } from './approval'
import { cost, Go, go, Labelled, Loading, Modal, Outcome, Problem, Proof, useAct, Working } from './parts'
import { clock, say, sayCode, sayName, seconds, size, type Key } from './text'

const Setup = lazy(() => import('./setup').then((m) => ({ default: m.Setup })))
const ChatPanel = lazy(() => import('./chatpanel'))

/** Answers of commands. They are not part of the chat, so they live only on this page. */
const told = new Map<string, Said[]>()

/** Pictures are never loaded: their address could carry private text to a stranger. */
export function Answer({ text }: { text: string }) {
  return (
    <div className="answer break-words">
      <Markdown remarkPlugins={[remarkGfm]} components={{
        img: ({ alt }) => <span className="text-soft">{alt || say('ui.no_picture')}</span>,
        a: ({ href, children }) => <a href={href} target="_blank" rel="noopener noreferrer nofollow">{children}</a>,
        pre: ({ children }) => <pre tabIndex={0}>{children}</pre>,
        table: ({ children }) => <div className="table" tabIndex={0}><table>{children}</table></div>,
      }}>{text}</Markdown>
    </div>
  )
}

const shown = ['image/png', 'image/jpeg', 'image/gif', 'image/webp']
export function Files({ files }: { files?: Saved[] }) {
  if (!files?.length) return null
  return (
    <ul className="flex flex-wrap gap-2 mt-2">
      {files.map((f) => (
        <li key={f.id}>
          <a href={`/api/v1/files/${f.id}`} download={shown.includes(f.type) ? undefined : f.name} target="_blank" rel="noreferrer" className="block">
            {shown.includes(f.type) ? <img src={`/api/v1/files/${f.id}`} alt={f.name} className="max-h-60 max-w-full rounded-[10px] border border-line" />
              : <span className="btn !font-normal"><span className="break-all">{f.name}</span> <span className="text-sm text-soft whitespace-nowrap">{size(f.size)}</span></span>}
          </a>
        </li>
      ))}
    </ul>
  )
}

function Under({ task, nextTry, text }: { task: Task; nextTry?: number; text?: string }) {
  const [copied, setCopied] = useState(false)
  const { act, problem } = useAct()
  const copy = async () => { await navigator.clipboard.writeText(text!); setCopied(true); setTimeout(() => setCopied(false), 2000) }
  return (
    <div className="mt-2">
      {task.reason && task.outcome !== 'done' && task.state !== 'queued' && (
        <p className="mb-1">{sayCode('reason', task.reason)}{task.state === 'waiting' && nextTry ? ' ' + say('ui.waiting', { time: clock(nextTry) }) : ''}</p>
      )}
      <div className="flex flex-wrap items-center gap-x-3 text-sm text-soft">
        {(task.state !== 'finished' || task.outcome !== 'done') && <Outcome task={task} />}
        {task.state === 'finished' && task.proof && task.outcome === 'done' && <Proof proof={task.proof} />}
        {task.skill && <span>{say('ui.with_skill', { name: task.skill })}</span>}
        {task.state === 'queued' && <span>{say('ui.queued')}</span>}
        {task.state === 'finished' && <span className="tabular-nums">{cost(task)} · {seconds(task.finished_at! - task.created_at)}</span>}
        <Go to={`/task/${task.id}`} className="link min-h-11 inline-flex items-center">{say('ui.what_happened')}</Go>
        {text && task.state === 'finished' && <button className="link min-h-11" onClick={copy}>{copied ? say('ui.copied') : say('ui.copy')}</button>}
        {task.state !== 'finished' && <button className="link min-h-11" onClick={() => act(() => api('POST', `/tasks/${task.id}/stop`))}>{say('ui.stop')}</button>}
        {task.state === 'finished' && !task.job_id && <button className="link min-h-11" onClick={() => act(() => api('POST', `/tasks/${task.id}/retry`))}>{say(task.outcome === 'done' ? 'ui.answer_again' : 'ui.try_again')}</button>}
      </div>
      {problem}
    </div>
  )
}

const Icon = ({ d }: { d: string }) => <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={d} /></svg>

/** Records your voice and puts the words in the box, so you can correct them before sending. */
function Voice({ heard, fail }: { heard: (words: string) => void; fail: (e: Failure) => void }) {
  const [state, setState] = useState<'' | 'on' | 'busy'>('')
  const recorder = useRef<MediaRecorder>(null)
  useEffect(() => () => recorder.current?.stop(), [])
  const start = async () => {
    try {
      const stream = await navigator.mediaDevices.getUserMedia({ audio: true })
      const pieces: Blob[] = []
      const r = new MediaRecorder(stream)
      r.ondataavailable = (e) => pieces.push(e.data)
      r.onstop = async () => {
        stream.getTracks().forEach((t) => t.stop())
        setState('busy')
        try { heard((await api<{ text: string }>('POST', '/listen', new Blob(pieces, { type: r.mimeType }))).text) } catch (e) { fail(e as Failure) }
        setState('')
      }
      recorder.current = r
      r.start(); setState('on')
    } catch { fail(new Failure(0, 'no_microphone', say('ui.no_microphone'), say('ui.no_microphone_help'))) }
  }
  return (
    <button type="button" className={`btn !min-h-[50px] !rounded-2xl !px-3 ${state === 'on' ? '!border-bad text-bad' : ''}`} disabled={state === 'busy'} aria-pressed={state === 'on'}
      aria-label={state === 'on' ? say('ui.stop_listening') : say('ui.speak')} title={state === 'on' ? say('ui.stop_listening') : say('ui.speak')}
      onClick={() => (state === 'on' ? recorder.current!.stop() : void start())}>
      <Icon d={state === 'on' ? 'M7 7h10v10H7z' : 'M12 3a3 3 0 0 0-3 3v5a3 3 0 0 0 6 0V6a3 3 0 0 0-3-3zM6 11a6 6 0 0 0 12 0M12 17v4'} />
    </button>
  )
}

/** How an answer was made: one line, or every step with its thoughts. */
function Steps({ task, steps, all }: { task: Task; steps: Step[]; all: boolean }) {
  const list = steps.filter((s) => s.kind !== 'model' || s.thinking || s.purpose)
  if (!list.length) return null
  const done = list.filter((s) => s.kind !== 'model').length
  const mark = (s: Step) => (s.state === 'done' ? '✓' : s.state === 'failed' || s.state === 'refused' ? '✕' : s.state === 'unknown' ? '!' : '…')
  const rows = (
    <ol className="border-s-2 border-line ps-3 text-soft grid gap-1">
      {list.map((s) => <li key={s.id} className="break-words">{s.kind === 'model'
        ? <>{s.purpose && <span>{sayName('purpose', s.purpose)}</span>}{s.thinking && <span className="whitespace-pre-wrap italic">{s.thinking}</span>}</>
        : <><span aria-hidden="true">{mark(s)} </span>{sayName('ability', s.name)}{typeof s.input?.name === 'string' && s.name === 'skill.read' ? `: ${s.input.name}` : ''}{s.reason && ` · ${sayCode('reason', s.reason)}`}</>}</li>)}
    </ol>
  )
  if (all || task.state !== 'finished') return rows
  return <details><summary className="link min-h-11 inline-flex items-center cursor-pointer">{done ? say('ui.how_done', { n: done }) : say('ui.thoughts')}</summary>{rows}</details>
}

function Composer({ send, start, listens, agent, summary, open }: { send: (text: string, files: string[]) => Promise<void>; start: { text: string }; listens: boolean; agent?: string; summary: string; open: () => void }) {
  const [text, setText] = useState(start.text)
  const [menu, setMenu] = useState<Command[]>()
  const [at, setAt] = useState(0)
  const [shut, setShut] = useState(false)
  const slash = /^\/[\w-]*$/.test(text)
  useEffect(() => { setMenu(undefined) }, [agent])
  useEffect(() => {
    if (slash && !menu) api<{ commands: Command[]; skills: Command[] }>('GET', `/commands?agent=${agent ?? ''}`).then((m) => setMenu([...m.skills, ...m.commands])).catch(() => {})
    if (!text) setMenu(undefined) // skills may have changed by the next time
  }, [slash, menu, agent, text])
  useEffect(() => { setAt(0); if (!text) setShut(false) }, [text])
  const list = slash && !shut ? (menu ?? []).filter((c) => c.name.startsWith(text.slice(1).toLowerCase())).sort((x, y) => Number(y.name === text.slice(1)) - Number(x.name === text.slice(1))).slice(0, 30) : []
  const pickOne = (c: Command) => { setText(`/${c.name}${c.args ? ' ' : ''}`); setShut(true); box.current?.focus() }
  useEffect(() => { document.getElementById('cmd-' + at)?.scrollIntoView({ block: 'nearest' }) }, [at])
  const [files, setFiles] = useState<Saved[]>([])
  const [loading, setLoading] = useState(0)
  const [over, setOver] = useState(false)
  const { act, busy, problem, setError } = useAct()
  const box = useRef<HTMLTextAreaElement>(null)
  const pick = useRef<HTMLInputElement>(null)
  useEffect(() => { if (start.text) { setText(start.text); box.current?.focus() } }, [start])
  useLayoutEffect(() => {
    const b = box.current!
    b.style.height = 'auto'
    b.style.height = Math.min(b.scrollHeight + 2, innerHeight * 0.4) + 'px'
  }, [text])
  const add = async (list: Iterable<File>) => {
    for (const f of list) {
      setLoading((n) => n + 1)
      try { const s = await api<Saved>('POST', '/files', f); setFiles((old) => [...old, s]) } catch (e) { setError(e as Failure) }
      setLoading((n) => n - 1)
    }
  }
  const empty = !text.trim() && !files.length
  const submit = async () => {
    if (empty || busy || loading) return
    if (await act(() => send(text, files.map((f) => f.id)))) { setText(''); setFiles([]) }
    box.current?.focus()
  }
  return (
    <form className={`mx-auto w-full max-w-[720px] px-4 sm:px-6 pb-4 pt-2 rounded-2xl ${over ? 'outline-3 outline-dashed outline-mark' : ''}`} onSubmit={(e) => { e.preventDefault(); void submit() }}
      onDragOver={(e) => { if (e.dataTransfer.types.includes('Files')) { e.preventDefault(); setOver(true) } }} onDragLeave={() => setOver(false)}
      onDrop={(e) => { e.preventDefault(); setOver(false); void add(e.dataTransfer.files) }}>
      {problem}
      {list.length > 0 && <ul id="commands" role="listbox" tabIndex={0} aria-label={say('ui.commands')} className="card mb-2 max-h-64 overflow-y-auto p-1">
        {list.map((c, i) => <li key={c.name} id={'cmd-' + i} role="option" aria-selected={i === at} onMouseDown={(e) => { e.preventDefault(); pickOne(c) }} onMouseMove={() => setAt(i)}
          className={`px-3 py-2 min-h-11 rounded-[10px] cursor-pointer sm:flex gap-3 ${i === at ? 'bg-mark-wash' : ''}`}><span className="font-medium whitespace-nowrap">/{c.name}</span> <span className="text-soft line-clamp-1">{c.about}</span></li>)}</ul>}
      <p className="sr-only" role="status">{list.length > 0 && say('ui.commands_found', { n: list.length })}</p>
      {(files.length > 0 || loading > 0) && <ul className="flex flex-wrap gap-2 mb-2">
        {files.map((f) => <li key={f.id} className="btn !cursor-default !font-normal !min-h-11 !pe-1"><span className="break-all">{f.name}</span><span className="text-sm text-soft whitespace-nowrap">{size(f.size)}</span>
          <button type="button" className="size-9 rounded-full hover:bg-sunk" aria-label={say('ui.remove_file', { name: f.name })} onClick={() => setFiles(files.filter((x) => x.id !== f.id))}>✕</button></li>)}
        {loading > 0 && <li role="status" className="btn !cursor-default !font-normal"><Working />{say('ui.uploading')}</li>}
      </ul>}
      <div className="flex items-end gap-2">
        <label className="sr-only" htmlFor="message">{say('ui.message')}</label>
        <input ref={pick} type="file" multiple hidden onChange={(e) => { void add([...e.target.files!]); e.target.value = '' }} />
        <button type="button" className="btn !min-h-[50px] !rounded-2xl !px-3" aria-label={say('ui.attach')} title={say('ui.attach')} onClick={() => pick.current!.click()}><Icon d="M20 11l-8.5 8.5a5 5 0 0 1-7-7L13 4a3.4 3.4 0 0 1 4.8 4.8L9.5 17a1.7 1.7 0 0 1-2.4-2.4L15 7" /></button>
        <textarea id="message" ref={box} rows={1} className="field min-w-0 resize-none !rounded-2xl !py-3 !px-4" placeholder={say('ui.message_hint')} aria-describedby="message-help" value={text}
          aria-autocomplete="list" aria-controls={list.length ? 'commands' : undefined} aria-activedescendant={list.length ? 'cmd-' + at : undefined}
          onChange={(e) => setText(e.target.value)} onPaste={(e) => { if (e.clipboardData.files.length) { e.preventDefault(); void add(e.clipboardData.files) } }}
          onKeyDown={(e) => {
            if (list.length && !e.nativeEvent.isComposing) {
              if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); setAt((at + (e.key === 'ArrowDown' ? 1 : list.length - 1)) % list.length); return }
              if (e.key === 'Escape') { e.preventDefault(); setShut(true); return }
              if ((e.key === 'Tab' || e.key === 'Enter') && !e.shiftKey && text !== '/' + list[at].name) { e.preventDefault(); pickOne(list[at]); return }
            }
            if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); void submit() } }} />
        {listens && <Voice heard={(w) => { setText((t) => (t ? t + ' ' + w : w)); box.current?.focus() }} fail={setError} />}
        <button className="btn btn-main !min-h-[50px] !rounded-2xl" disabled={busy || loading > 0 || empty}>{say('ui.send')}</button>
      </div>
      <div className="flex justify-between items-center gap-4 mt-1 px-1 text-sm text-soft">
        <button type="button" className="min-h-11 min-w-0 truncate text-start hover:text-ink" onClick={open}><span className="sr-only">{say('ui.this_chat')}: </span>{summary} <span aria-hidden="true">▾</span></button>
        <p id="message-help" className="hidden sm:block whitespace-nowrap">{say('ui.send_help')}</p></div>
    </form>
  )
}

type Recipe = { id: string; name: string; ask: string; source?: string }

function Start({ agents, agent, choose, pick }: { agents: Agent[]; agent?: string; choose: (id: string) => void; pick: (text: string) => void }) {
  const recipes = useLoad<Recipe[]>('/recipes', ['agents.changed'])
  const [adding, setAdding] = useState(false)
  const [name, setName] = useState('')
  const [ask, setAsk] = useState('')
  const { act, busy, problem } = useAct(recipes.load)
  const current = agents.find((a) => a.id === agent) ?? agents.find((a) => a.main)
  return (
    <div className="my-auto py-10">
      <p className="text-[1.75rem] leading-tight font-semibold tracking-tight mb-2">{say('ui.ask_title')}</p>
      <p className="text-soft mb-6 max-w-[52ch]">{current?.about || say('ui.ask_help')}</p>
      {agents.length > 1 && <fieldset className="mb-6"><legend className="font-medium mb-2">{say('ui.talk_to')}</legend>
        <div className="flex flex-wrap gap-2">{agents.map((a) => (
          <label key={a.id} className={`btn has-focus-visible:outline-3 outline-mark outline-offset-2 ${current?.id === a.id ? '!border-mark bg-mark-wash' : ''}`}>
            <input type="radio" name="agent" className="sr-only" checked={current?.id === a.id} onChange={() => choose(a.id)} />{current?.id === a.id && <span aria-hidden="true">✓</span>}{a.name}</label>))}</div></fieldset>}
      <ul className="grid gap-2">
        {recipes.data?.map((r) => (
          <li key={r.id} className="flex gap-1">
            <button className="btn flex-1 !justify-start text-start !font-normal" onClick={() => pick(r.ask + (r.ask.endsWith(':') ? '\n' : ''))}>{r.name}</button>
            {!r.source && <button className="btn btn-quiet" disabled={busy} aria-label={say('ui.remove_title', { name: r.name })} onClick={() => act(() => api('DELETE', `/recipes/${r.id}`))}>✕</button>}
          </li>
        ))}
      </ul>
      {problem}
      <button className="link min-h-11 mt-2" onClick={() => setAdding(true)}>{say('ui.save_request')}</button>
      <Modal open={adding} close={() => setAdding(false)} title={say('ui.save_request')} help={say('ui.save_request_help')}>
        <form className="grid gap-4" onSubmit={async (e) => { e.preventDefault(); if (await act(() => api('POST', '/recipes', { name, ask }))) { setAdding(false); setName(''); setAsk('') } }}>
          <Labelled label={say('ui.name')}>{(p) => <input {...p} className="field" required maxLength={100} value={name} onChange={(e) => setName(e.target.value)} />}</Labelled>
          <Labelled label={say('ui.request')}>{(p) => <textarea {...p} className="field min-h-32" required value={ask} onChange={(e) => setAsk(e.target.value)} />}</Labelled>
          <button className="btn btn-main justify-self-start" disabled={busy}>{say('ui.save')}</button>
        </form>
      </Modal>
    </div>
  )
}

export function ChatPage({ id, session, chats, agent: chosen }: { id?: string; session: Session; chats?: Chat[]; agent?: string }) {
  const messages = useLoad<Message[]>(id ? `/chats/${id}/messages?limit=200` : null)
  const agents = useLoad<Agent[]>('/agents', ['agents.changed'])
  const approvals = useApprovals()
  const [tasks, setTasks] = useState<Record<string, Task>>({})
  const [tries, setTries] = useState<Record<string, number>>({})
  const [doing, setDoing] = useState<Record<string, string>>({})
  const [, redraw] = useState(0)
  const [start, setStart] = useState({ text: '' })
  const [steps, setSteps] = useState<Record<string, Step[]>>({})
  const [panel, setPanel] = useState(false)
  const [wanted, setWanted] = useState<ChatOptions>({}) // for a chat that does not exist yet
  const [changed, setChanged] = useState<ChatOptions>() // until the list of chats has it too
  const models = useLoad<Model[]>('/models', ['settings.changed'])
  const [show, setShow] = useState(() => localStorage.getItem('show') ?? 'usual')
  const [agent, setAgent] = useState(chosen)
  const admin = session.person.role === 'owner' || session.person.role === 'admin'
  const [setup, setSetup] = useState(!session.ready && admin)
  const [news, setNews] = useState('')
  const end = useRef<HTMLDivElement>(null)
  const follow = useRef(true)
  const chat = chats?.find((c) => c.id === id)

  useEffect(() => setChanged(undefined), [chat])
  useEffect(() => { document.title = (chat?.title ?? say('ui.chat')) + ' · Cairn' }, [chat])
  const { setData } = messages
  const loadTask = useCallback((t: string) => api<{ task: Task; steps: Step[]; next_try?: number }>('GET', `/tasks/${t}`).then((s) => {
    setSteps((old) => ({ ...old, [t]: s.steps }))
    setTasks((old) => ({ ...old, [t]: s.task }))
    if (s.next_try) setTries((old) => ({ ...old, [t]: s.next_try! }))
  }).catch(() => {}), [])
  const ids = [...new Set((messages.data ?? []).map((m) => m.task_id).filter((x): x is string => !!x))].join(' ')
  useEffect(() => { ids.split(' ').filter(Boolean).forEach((t) => void loadTask(t)) }, [ids, loadTask])
  useEffect(() => {
    const stops = [
      on('message.added', (m: Message) => {
        if (m.chat_id !== id) return
        setData((old) => (old && !old.some((x) => x.id === m.id) ? [...old, m] : old))
        if (m.sender === 'helper') setNews(say('ui.new_answer') + ': ' + m.text)
      }),
      on('task.updated', (t: Task) => {
        if (t.chat_id !== id) return
        setTasks((old) => ({ ...old, [t.id]: t }))
        if (t.state === 'waiting' || t.state === 'finished') void loadTask(t.id)
        if (t.state === 'finished' && t.outcome !== 'done' && t.reason) setNews(sayCode('reason', t.reason))
      }),
      on('step.updated', (s: { task_id: string; chat_id: string; name: string; state: string }) => { if (s.chat_id === id) void loadTask(s.task_id); if (s.chat_id === id) setDoing((o) => ({ ...o, [s.task_id]: s.state === 'starting' ? s.name : '' })) }),
      on('approval.asked', (a: { chat_id: string }) => { if (a.chat_id === id) setNews(say('ui.needs_you')) }),
      on('text.added', (x: { chat_id: string }) => { if (x.chat_id === id) redraw((n) => n + 1) }),
      on('thinking.added', (x: { chat_id: string }) => { if (x.chat_id === id) redraw((n) => n + 1) }),
      on('text.reset', () => redraw((n) => n + 1)),
    ]
    return () => stops.forEach((s) => s())
  }, [id, setData, loadTask])

  // Follow the answer only while the reader is at the bottom.
  useEffect(() => {
    const main = document.getElementById('main')!
    const f = () => { follow.current = main.scrollHeight - main.scrollTop - main.clientHeight < 120 }
    main.addEventListener('scroll', f, { passive: true })
    return () => main.removeEventListener('scroll', f)
  }, [])
  useLayoutEffect(() => { if (follow.current && id) end.current?.scrollIntoView({ block: 'end' }) })

  const options = (id ? changed ?? chat?.options : wanted) ?? {}
  const setOptions = async (o: ChatOptions) => { if (id) { await api('PATCH', `/chats/${id}`, { options: o }); setChanged(o) } else setWanted(o) }
  const keep = (where: string, s: Said) => { told.set(where, [...(told.get(where) ?? []), s]); redraw((n) => n + 1) }
  const command = async (text: string) => {
    if (/^\/(new|reset|clear)$/i.test(text.trim())) { go(`/new/${chat?.agent_id ?? agent ?? ''}`.replace(/\/$/, '')); return true }
    // What was chosen for a new chat must not get lost when a command begins it.
    const chosen = !id && Object.keys(wanted).length ? (await api<Chat>('POST', '/chats', { agent: agent ?? '', options: wanted })).id : ''
    const s = await api<Said>('POST', '/commands', { chat: id ?? chosen, agent: agent ?? '', text })
    if (!s.known) return false
    keep(s.chat || id || 'new', { ...s, text: s.text })
    if (s.chat && s.chat !== id) go(`/chat/${s.chat}`)
    return true
  }
  const send = async (text: string, files: string[]) => {
    follow.current = true
    if (text.trim().startsWith('/') && !files.length && (await command(text))) return
    told.delete(id ?? 'new')
    if (id) { await api('POST', `/chats/${id}/messages`, { text, files }); return }
    const c = await api<Chat>('POST', '/chats', { agent: agent ?? '', options: wanted })
    await api('POST', `/chats/${c.id}/messages`, { text, files })
    go(`/chat/${c.id}`)
  }

  if (setup) return <Suspense fallback={<Loading />}><Setup session={session} done={() => setSetup(false)} /></Suspense>

  const list = messages.data ?? []
  const asked = list.findLast((m) => m.sender === 'owner')?.id
  const last = new Map(list.map((m) => [m.task_id, m.id])) // the last message of each task
  const who = agents.data?.find((a) => a.id === (chat?.agent_id ?? agent)) ?? (id ? undefined : agents.data?.find((a) => a.main))
  const name = who?.name ?? session.helper
  const modelName = options.model || who?.model || models.data?.find((m) => m.used)?.name
  const level = options.thinking || who?.thinking
  const summary = [models.data?.find((m) => m.name === modelName)?.model ?? say('ui.this_chat'), level && `${say('ui.thinking_level')}: ${say(`think.${level}` as Key)}`,
    options.look_only && say('ui.look_only'), options.off?.length && say('ui.n_off', { n: options.off.length })].filter(Boolean).join(' · ')
  const notes = told.get(id ?? 'new') ?? []
  const bubble = (m: Message): ReactNode => m.sender === 'owner' ? (
    <div className="ms-auto w-fit max-w-[85%] bg-mark-wash rounded-2xl rounded-ee-md px-4 py-2.5 break-words">
      <span className="sr-only">{say('ui.you')}: </span><span className="whitespace-pre-wrap">{m.text || (!m.files?.length && <em className="text-soft">{say('ui.text_deleted')}</em>)}</span><Files files={m.files} />
      {m.text && m.id === asked && <button className="link block min-h-11 text-sm ms-auto -mb-2" onClick={() => setStart({ text: m.text })}>{say('ui.ask_differently')}</button>}
    </div>
  ) : m.sender === 'cairn' ? <p className="border-s-4 border-line ps-3 text-soft break-words whitespace-pre-wrap">{m.text}</p> : (
    <div><span className="sr-only">{name}: </span>{m.text ? <Answer text={m.text} /> : <em className="text-soft">{say('ui.text_deleted')}</em>}<Files files={m.files} /></div>
  )
  // A question with choices can be answered with one press.
  const choices = (m: Message, t: Task) => t.state === 'waiting' && t.reason === 'question' && m.sender === 'helper' ? [...m.text.matchAll(/^- (.+)$/gm)].map((x) => x[1]) : []
  return (
    <div className="min-h-full flex flex-col">
      <h1 className="sr-only">{chat?.title ?? say('ui.chat')}</h1>
      <div className="sr-only" aria-live="polite">{news}</div>
      <div className="flex-1 mx-auto w-full max-w-[720px] px-4 sm:px-6 pt-6 flex flex-col">
        {id && <div className="flex justify-between items-center gap-3 mb-4"><p className="text-soft">{name}{chat && chat.channel !== 'web' && chat.channel !== 'replay' && ` · ${chat.channel === 'telegram' ? 'Telegram' : chat.channel === 'email' ? say('ui.email') : say('ui.job')}`}</p><span className="flex gap-2"><button className="btn" onClick={() => setPanel(true)}>{say('ui.this_chat')}</button><Go to="/" className="btn">{say('ui.new_chat')}</Go></span></div>}
        {messages.error && <Problem error={messages.error} retry={messages.load} />}
        {id && !messages.data && !messages.error && <Loading />}
        {!id && !!agents.data && <Start agents={agents.data} agent={agent} choose={setAgent} pick={(text) => setStart({ text })} />}
        <ol className="grid grid-cols-1 gap-7 pb-4">
          {list.map((m) => {
            const t = m.task_id ? tasks[m.task_id] : undefined
            const live = t && writing.get(t.id)
            const thought = t && t.state === 'working' && show !== 'less' && !live && thoughts.get(t.id)
            return (
              <li key={m.id} className="grid grid-cols-1 gap-5">
                {bubble(m)}
                {t && last.get(t.id) === m.id && <div className="grid gap-3">
                  {show !== 'less' && <Steps task={t} steps={steps[t.id] ?? []} all={show === 'all'} />}
                  {thought && <p className="border-s-2 border-line ps-3 text-soft italic whitespace-pre-wrap break-words">{thought.length > 600 && show !== 'all' ? '…' + thought.slice(-600) : thought}</p>}
                  {live && t.state !== 'finished' ? <Answer text={live} /> : t.state === 'working' && <p className="flex items-center gap-3 text-soft"><Working />{doing[t.id]?.includes('.') ? sayName('ability', doing[t.id]) : say('ui.thinking')}…</p>}
                  {approvals.data?.filter((a) => a.task_id === t.id || (t.state === 'waiting' && t.reason === 'team' && a.chat_id === id)).map((a) => <ApprovalCard key={a.id} approval={a} done={approvals.load} />)}
                  {choices(m, t).length > 0 && <div className="flex flex-wrap gap-2">{choices(m, t).map((c) => <button key={c} className="btn" onClick={() => void send(c, [])}>{c}</button>)}</div>}
                  <Under task={t} nextTry={tries[t.id]} text={list.findLast((x) => x.task_id === t.id && x.sender === 'helper')?.text} />
                </div>}
              </li>
            )
          })}
        </ol>
        {notes.length > 0 && <ul className="grid gap-3 pb-4" aria-live="polite">{notes.map((n, i) => <li key={i} className="card p-4">
          <p className="whitespace-pre-wrap break-words">{n.text}</p>
          {!!n.choices?.length && <div className="flex flex-wrap gap-2 mt-3">{n.choices.map((c) => <button key={c.command} className="btn" onClick={() => void command(c.command)}>{c.text}</button>)}</div>}</li>)}</ul>}
        {id && <div className="grid gap-3 pb-4"><ServiceQuestions /></div>}
      </div>
      <div className="sticky bottom-0 bg-page"><Composer send={send} start={start} listens={session.can_listen} agent={who?.id} summary={summary} open={() => setPanel(true)} /></div>
      <Modal open={panel} close={() => setPanel(false)} title={say('ui.this_chat')} help={say('ui.this_chat_help')}>
        <Suspense fallback={<Loading />}><ChatPanel chat={chat} agent={who} options={options} set={setOptions} show={show} setShow={(s) => { localStorage.setItem('show', s); setShow(s) }} close={() => setPanel(false)} /></Suspense>
      </Modal>
      <div ref={end} />
    </div>
  )
}
