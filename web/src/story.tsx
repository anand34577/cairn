import { useEffect, useState } from 'react'
import { api, useLoad, type Approval, type Model, type Step, type Story, type Task } from './api'
import { answered, ApprovalCard, Fields, useApprovals } from './approval'
import { Answer, Files } from './chat'
import { Copy, cost, Go, go, Labelled, Loading, Modal, Outcome, Page, place, Problem, Proof, Stone, stoneWidth, Sure, took, useAct } from './parts'
import { count, money, say, sayCode, sayName, seconds, when, type Key } from './text'

type Part = { source: string; name: string; text: string }
const kinds: [Key, string][] = [['ui.part_rules', 'var(--edge)'], ['ui.part_instructions', 'var(--ink)'], ['ui.part_owner', 'var(--mark)'], ['ui.part_helper', 'var(--line)'], ['ui.part_memory', 'var(--good)'], ['ui.part_tools', 'var(--sunk)'], ['ui.part_outside', 'var(--warn)']]
const shades = Object.fromEntries(kinds)
const partKey = (p: Part): Key => (p.name === 'rules' ? 'ui.part_rules' : p.name === 'instructions' ? 'ui.part_instructions' : p.source === 'outside' ? 'ui.part_outside' : p.source === 'memory' ? 'ui.part_memory'
  : p.source === 'tools' || p.source === 'cairn' ? 'ui.part_tools' : p.source === 'owner' ? 'ui.part_owner' : 'ui.part_helper')

function Request({ step }: { step: Step }) {
  const [open, setOpen] = useState(false)
  const [exact, setExact] = useState(false)
  const { data, error, load } = useLoad<{ body: string; parts: Part[] }>(open ? `/steps/${step.id}/request` : null)
  const parts = data?.parts ?? []
  const total = parts.reduce((n, p) => n + p.text.length, 0) || 1
  const groups = [...new Set(parts.map(partKey))].map((k) => ({ k, share: parts.filter((p) => partKey(p) === k).reduce((n, p) => n + p.text.length, 0) / total }))
  const tab = (on: boolean) => `min-h-11 px-3 border-b-2 ${on ? 'border-mark font-semibold' : 'border-transparent text-soft'}`
  return <>
    <button className="link min-h-11 text-start" onClick={() => setOpen(true)}>{say('ui.see_request')}</button>
    <Modal wide open={open} close={() => setOpen(false)} title={say('ui.request_title')} help={say('ui.request_help')}>
      <div className="border-b border-line mb-4">
        <button className={tab(!exact)} aria-pressed={!exact} onClick={() => setExact(false)}>{say('ui.request_parts')}</button>
        <button className={tab(exact)} aria-pressed={exact} onClick={() => setExact(true)}>{say('ui.request_exact')}</button>
      </div>
      {error && <Problem error={error} retry={load} />}
      {!data && !error && <Loading />}
      {data && exact && <pre className="font-mono text-sm whitespace-pre-wrap break-all" data-testid="exact">{data.body}</pre>}
      {data && !exact && <>
        <div className="flex h-4 rounded-full overflow-hidden gap-0.5 mb-3" aria-hidden="true">
          {groups.map((g) => <div key={g.k} style={{ width: `${g.share * 100}%`, minWidth: 4, background: shades[g.k] }} />)}
        </div>
        <ul className="flex flex-wrap gap-x-5 gap-y-1 text-sm mb-6">
          {groups.map((g) => <li key={g.k} className="flex items-center gap-2"><span className="size-3 rounded-full border border-edge" style={{ background: shades[g.k] }} />{say(g.k)}: {say('ui.part_size', { percent: Math.round(g.share * 100) })}</li>)}
        </ul>
        {parts.map((p, i) => (
          <section key={i} className="mb-5">
            <h3 className="text-sm font-semibold text-soft mb-1">{say(partKey(p))}</h3>
            <p className="whitespace-pre-wrap break-words border-s-2 ps-3" style={{ borderColor: shades[partKey(p)] }}>{p.text}</p>
          </section>
        ))}
      </>}
    </Modal>
  </>
}

type Reasons = { rule: string; read_before: { position: number; name: string; place?: string; outside: boolean }[]; approvals: Approval[]; permission?: { per_day: number; until: number } }

/** Only recorded facts. No model is asked to explain itself. */
function Why({ step }: { step: Step }) {
  const [open, setOpen] = useState(false)
  const { data, error, load } = useLoad<Reasons>(open ? `/steps/${step.id}/why` : null)
  const rule = data?.rule.startsWith('refused:') ? sayCode('reason', data.rule.slice(8)) : sayName('rule', data?.rule.replace(/^yes:.*/, 'yes') || 'none')
  return <>
    <button className="link min-h-11" onClick={() => setOpen(true)}>{say('ui.why')}</button>
    <Modal open={open} close={() => setOpen(false)} title={say('ui.why')} help={say('ui.why_help')}>
      {error && <Problem error={error} retry={load} />}
      {!data && !error && <Loading />}
      {data && <div className="grid gap-5">
        <section><h3 className="font-semibold">{say('ui.why_rule')}</h3><p>{rule}</p>{data.permission && <p className="text-soft">{say('ui.standing_facts', { n: data.permission.per_day, time: when(data.permission.until) })}</p>}</section>
        {data.approvals.map((a) => <section key={a.id}><h3 className="font-semibold mb-1">{say('ui.why_asked')}</h3><p className="mb-2">{answered(a)}{a.answered_on && ` · ${a.answered_on === 'web' ? say('ui.on_page') : a.answered_on === 'telegram' ? 'Telegram' : a.answered_on}`}</p>{a.card && <div className="border-s-2 border-line ps-3"><Fields card={a.card} /></div>}</section>)}
        <section><h3 className="font-semibold">{say('ui.why_read')}</h3>
          {data.read_before.length ? <ul>{data.read_before.map((r) => <li key={r.position}>{r.position}. {sayName('ability', r.name)}{r.place && r.place !== 'local' ? ` · ${r.place}` : ''}{r.outside && <span className="text-warn"> · {say('origin.outside')}</span>}</li>)}</ul> : <p>{say('ui.why_read_nothing')}</p>}</section>
      </div>}
    </Modal>
  </>
}

function Whole({ step }: { step: Step }) {
  const [open, setOpen] = useState(false)
  const { data, error, load } = useLoad<{ type: string; origin: string; file: string; text?: string }>(open ? `/steps/${step.id}/result` : null)
  return <>
    <button className="link min-h-11" onClick={() => setOpen(true)}>{say('ui.details')}</button>
    <Modal wide open={open} close={() => setOpen(false)} title={say('ui.details')}>
      {error && <Problem error={error} retry={load} />}
      {step.input && <section className="mb-5"><h3 className="font-semibold mb-1">{say('ui.input')}</h3><pre className="font-mono text-sm whitespace-pre-wrap break-words bg-sunk rounded-[10px] p-3">{JSON.stringify(step.input, null, 2)}</pre></section>}
      {step.has_output && !data && !error && <Loading />}
      {data && <section><h3 className="font-semibold mb-1">{say('ui.result')} <span className="font-normal text-soft">{sayName('origin', data.origin)}</span></h3>
        {data.text === undefined ? <img src={`/api/v1/files/${data.file}`} alt={say('ui.result')} className="max-w-full border border-line rounded-[10px]" /> : <pre className="font-mono text-sm whitespace-pre-wrap break-words bg-sunk rounded-[10px] p-3">{data.text || say('ui.text_deleted')}</pre>}</section>}
    </Modal>
  </>
}

/** The one value that says most about an action. */
function detail(input?: Record<string, unknown>): string {
  for (const k of ['question', 'address', 'url', 'path', 'to', 'paths', 'name', 'agent', 'fact', 'query', 'words', 'command', 'subject', 'request']) {
    const v = input?.[k]
    if (typeof v === 'string' && v) return v
    if (Array.isArray(v) && v.length) return v.length > 3 ? `${v.slice(0, 3).join(', ')} +${v.length - 3}` : v.join(', ')
  }
  return ''
}

function StepView({ s, steps, task, load }: { s: Step; steps: Step[]; task: Task; load: () => void }) {
  const { act, busy, problem } = useAct(load)
  const wide = matchMedia('(min-width: 640px)').matches
  const title = s.kind === 'model' ? say(s.state === 'refused' ? 'ui.step_refused' : 'ui.step_model', { model: s.name }) + (s.purpose ? `: ${sayName('purpose', s.purpose)}` : '') : s.kind === 'question' ? say('ability.ask.owner') : sayName('ability', s.name)
  return (
    <li className="grid grid-cols-[72px_1fr] sm:grid-cols-[160px_1fr] gap-4">
      <div className="flex justify-center items-start pt-0.5"><Stone step={s} width={stoneWidth(s, steps, wide ? 160 : 72)} /></div>
      <div className="pb-3 min-w-0">
        <p className="font-medium break-words">{s.position}. {title}</p>
        {s.kind !== 'model' && <p className="break-words line-clamp-3">{detail(s.input)}</p>}
        <p className="flex flex-wrap gap-x-2 text-soft tabular-nums">
          {s.proof ? <Proof proof={s.proof} /> : <span>{say(`ui.step_state_${s.state}`)}</span>}
          {!!s.started_at && s.state !== 'refused' && <span>· {seconds(took(s))}</span>}
          {s.kind === 'model' && task.price_known && s.state !== 'refused' && <span>· {money(s.cost)}</span>}
          {s.destination && s.destination !== 'local' && s.kind !== 'model' && s.state !== 'refused' && <span className="break-all">· {s.destination}</span>}
          {!!s.undone_at && <span>· {say('ui.undone_at', { time: when(s.undone_at) })}</span>}
        </p>
        {s.reason && <p>{sayCode('reason', s.reason)}</p>}
        {s.kind !== 'model' && s.result && <p className="text-sm text-soft whitespace-pre-wrap break-words line-clamp-3 mt-1">{s.result}</p>}
        {s.tokens_in > 0 && <p className="text-sm text-soft">{say('ui.tokens', { in: count(s.tokens_in), reused: count(s.tokens_reused), out: count(s.tokens_out) })}</p>}
        {s.thinking && <details><summary className="link min-h-11 inline-flex items-center cursor-pointer">{say('ui.thoughts')}</summary><p className="text-soft whitespace-pre-wrap break-words border-s-2 border-line ps-3">{s.thinking}</p></details>}
        <div className="flex flex-wrap gap-x-4">
          {s.kind === 'model' && s.has_input && <Request step={s} />}
          {s.kind !== 'model' && s.state !== 'proposed' && <Why step={s} />}
          {s.kind !== 'model' && (s.has_output || s.input) && <Whole step={s} />}
          {s.team_task && <Go to={`/task/${s.team_task}`} className="link min-h-11 inline-flex items-center">{say('ui.team_story')}</Go>}
          {s.can_undo && !s.undone_at && <button className="link min-h-11" disabled={busy} onClick={() => act(() => api('POST', `/steps/${s.id}/undo`))}>{say('ui.undo')}</button>}
        </div>
        {problem}
      </div>
    </li>
  )
}

function Again({ task }: { task: Task }) {
  const [open, setOpen] = useState(false)
  const [prompt, setPrompt] = useState('')
  const [model, setModel] = useState('')
  const models = useLoad<Model[]>(open ? '/models' : null)
  const { act, busy, problem } = useAct()
  return <>
    <button className="btn" onClick={() => setOpen(true)}>{say('ui.replay')}</button>
    <Modal open={open} close={() => setOpen(false)} title={say('ui.replay')} help={say('ui.replay_help')}>
      <form className="grid gap-4" onSubmit={(e) => { e.preventDefault(); void act(async () => { const t = await api<Task>('POST', `/tasks/${task.id}/again`, { prompt, model }); setOpen(false); go(`/task/${t.id}`) }) }}>
        <Labelled label={say('ui.replay_prompt')} help={say('ui.replay_prompt_help')}>{(p) => <textarea {...p} className="field min-h-28" value={prompt} onChange={(e) => setPrompt(e.target.value)} />}</Labelled>
        <Labelled label={say('ui.model')}>{(p) => <select {...p} className="field" value={model} onChange={(e) => setModel(e.target.value)}><option value="">{say('ui.same_model')}</option>{models.data?.map((m) => <option key={m.name} value={m.name}>{m.model}</option>)}</select>}</Labelled>
        {problem}
        <button className="btn btn-main justify-self-start" disabled={busy}>{say('ui.replay')}</button>
      </form>
    </Modal>
  </>
}

/** The first run and the second one next to each other. */
function Compare({ first, second }: { first: string; second: Story }) {
  const { data } = useLoad<Story>(`/tasks/${first}`)
  if (!data) return null
  const side = (s: Story, title: string) => {
    const answer = s.messages.findLast((m) => m.sender === 'helper')?.text
    return <div className="card p-4 min-w-0"><h3 className="font-semibold">{title}</h3>
      <p className="text-sm text-soft tabular-nums mb-2">{cost(s.task)} · {say('ui.steps_count', { n: s.steps.length })}</p>{answer ? <Answer text={answer} /> : <Outcome task={s.task} />}</div>
  }
  return <section className="mb-8"><h2 className="mb-2">{say('ui.compare')}</h2><div className="grid sm:grid-cols-2 gap-3">{side(data, say('ui.first_run'))}{side(second, say('ui.this_run'))}</div>
    <Go to={`/task/${first}`} className="link min-h-11 inline-flex items-center">{say('ui.open_first')}</Go></section>
}

function Handover({ id }: { id: string }) {
  const [open, setOpen] = useState(false)
  const { data, error } = useLoad<{ text: string }>(open ? `/tasks/${id}/handover` : null)
  return <>
    <button className="btn" onClick={() => setOpen(true)}>{say('ui.handover')}</button>
    <Modal wide open={open} close={() => setOpen(false)} title={say('ui.handover')} help={say('ui.handover_help')}>
      {error && <Problem error={error} />}{!data && !error && <Loading />}
      {data && <><div className="mb-4"><Answer text={data.text} /></div><Copy text={data.text} /></>}
    </Modal>
  </>
}

export function StoryPage({ id }: { id: string }) {
  const { data, error, load } = useLoad<Story>(`/tasks/${id}`, ['task.updated', 'step.updated', 'approval.closed'])
  const approvals = useApprovals()
  const { act, busy, problem } = useAct(load)
  const [, tick] = useState(0)
  const working = data?.task.state === 'working'
  useEffect(() => {
    if (!working) return
    const t = setInterval(() => tick((n) => n + 1), 500)
    return () => clearInterval(t)
  }, [working])
  if (error) return <Page title={say('ui.what_happened')}><Problem error={error} retry={load} /></Page>
  if (!data) return <Loading />
  const { task: t, steps, destinations } = data
  const asked = data.messages.find((m) => m.sender === 'owner')
  const answer = data.messages.findLast((m) => m.sender === 'helper')
  const undoable = steps.filter((s) => s.can_undo && !s.undone_at)
  return (
    <Page title={t.title}>
      <p className="flex flex-wrap gap-x-4 gap-y-1 text-soft -mt-3 mb-8 tabular-nums">
        <Outcome task={t} />{t.proof && t.outcome === 'done' && <Proof proof={t.proof} />}<span>{cost(t)}</span>
        {t.finished_at && <span>{seconds(t.finished_at - t.created_at)}</span>}
        <span>{when(t.created_at)}</span><span>{data.agent}</span>{t.skill && <span>{say('ui.with_skill', { name: t.skill })}</span>}
      </p>
      {t.reason && t.outcome !== 'done' && <p className="card p-4 mb-6 border-s-4 border-s-warn">{sayCode('reason', t.reason)}{data.next_try ? ' ' + say('ui.waiting', { time: when(data.next_try) }) : ''}</p>}
      {approvals.data?.filter((a) => a.task_id === id).map((a) => <div key={a.id} className="mb-6"><ApprovalCard approval={a} done={approvals.load} /></div>)}
      {t.replay_of && <Compare first={t.replay_of} second={data} />}
      {asked && <section className="mb-6"><h2 className="mb-1">{say('ui.you_asked')}</h2><p className="whitespace-pre-wrap break-words line-clamp-6">{asked.text || say('ui.text_deleted')}</p><Files files={asked.files} /></section>}
      {answer && t.state === 'finished' && !t.replay_of && <section className="mb-8"><h2 className="mb-1">{say('ui.result')}</h2><Answer text={answer.text || say('ui.text_deleted')} /><Files files={answer.files} /></section>}

      <section className="mb-8">
        <h2>{say('ui.steps')}</h2>
        <p className="text-sm text-soft mb-4">{say('ui.stones_help')}</p>
        {/* Newest on top, as a cairn is built. */}
        <ol reversed className="grid gap-1.5">{[...steps].reverse().map((s) => <StepView key={s.id} s={s} steps={steps} task={t} load={load} />)}</ol>
      </section>

      <section className="mb-8">
        <h2 className="mb-1">{say('ui.data_went')}</h2>
        {destinations.length ? <ul>{destinations.map((d) => <li key={d} className="break-all">{place(d)}</li>)}</ul> : <p>{say('ui.data_none')}</p>}
        {(t.marked || t.read_private) && <p className="text-sm text-soft mt-2">{t.marked && say('ui.read_outside')} {t.read_private && say('ui.read_private')}</p>}
      </section>
      {data.again.length > 0 && <section className="mb-8"><h2 className="mb-1">{say('ui.replays')}</h2><ul>{data.again.map((x) => <li key={x.id}><Go to={`/task/${x.id}`} className="link min-h-11 inline-flex items-center">{x.title} · {when(x.created_at)}</Go></li>)}</ul></section>}
      {problem}
      <div className="flex flex-wrap gap-2">
        {t.parent_id ? <Go to={`/task/${t.parent_id}`} className="btn btn-main">{say('ui.open_lead')}</Go> : !t.replay_of && <Go to={`/chat/${t.chat_id}`} className="btn btn-main">{say('ui.open_chat')}</Go>}
        {t.state !== 'finished' && <button className="btn" disabled={busy} onClick={() => act(() => api('POST', `/tasks/${id}/stop`))}>{say('ui.stop')}</button>}
        {t.state === 'finished' && !t.parent_id && !t.replay_of && <>
          <button className="btn" disabled={busy} onClick={() => act(async () => { await api('POST', `/tasks/${id}/retry`); go(`/chat/${t.chat_id}`) })}>{say('ui.try_again')}</button>
          {undoable.length > 1 && <button className="btn" disabled={busy} onClick={() => act(async () => { for (const s of undoable.reverse()) await api('POST', `/steps/${s.id}/undo`) })}>{say('ui.undo_all', { n: undoable.length })}</button>}
          <Again task={t} />
          <button className="btn" disabled={busy} aria-pressed={t.saved_case} onClick={() => act(() => api('POST', `/tasks/${id}/case`, { on: !t.saved_case }))}>{t.saved_case ? '✓ ' : ''}{say('ui.keep_case')}</button>
        </>}
        <Handover id={id} />
        {t.state === 'finished' && <Sure quiet label={say('ui.forget_text')} title={say('ui.forget_text')} help={say('ui.forget_text_help')} yes={() => act(() => api('DELETE', `/tasks/${id}/content`))} />}
      </div>
    </Page>
  )
}
