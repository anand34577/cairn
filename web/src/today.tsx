import { useEffect, useState } from 'react'
import { api, Failure, useLoad, type Approval, type Check, type Task } from './api'
import { ApprovalCard, ServiceQuestions } from './approval'
import { JobsPage } from './jobs'
import { cost, Empty, Go, Loading, Outcome, Page, Problem, Proof, Tabs, useAct } from './parts'
import { money, say, sayCode, when } from './text'

type List = { open: Task[]; recent: Task[]; month_spent: number; month_limit: number; approvals: Approval[] }
type Spending = { month: string; days_in_month: number; days: { day: string; model: string; amount: number }[]; total: number; limit: number }

function Row({ task, stop }: { task: Task; stop?: () => void }) {
  return (
    <li className="flex items-center gap-2 border-b border-line last:border-0">
      <Go to={`/task/${task.id}`} className="flex-1 min-w-0 grid sm:grid-cols-[8.5rem_1fr_auto] gap-x-4 px-4 py-3 hover:bg-sunk">
        {task.state === 'finished' && task.outcome === 'done' && task.proof ? <Proof proof={task.proof} /> : <Outcome task={task} />}
        <span className="min-w-0"><span className="block truncate">{task.title}</span>
          {task.reason && task.outcome !== 'done' && <span className="block text-sm text-soft">{sayCode('reason', task.reason)}</span>}</span>
        <span className="text-sm text-soft tabular-nums sm:text-end">{cost(task)} · {when(task.created_at)}</span>
      </Go>
      {stop && <button className="btn me-3" onClick={stop}>{say('ui.stop')}</button>}
    </li>
  )
}

function ByDay() {
  const { data, error, load } = useLoad<Spending>('/spending')
  if (error) return <Problem error={error} retry={load} />
  if (!data) return <Loading />
  if (!data.total) return <p className="text-soft mt-3">{say('ui.spent_none')}</p>
  const sums = Array.from({ length: data.days_in_month }, (_, i) => data.days.filter((d) => Number(d.day.slice(8)) === i + 1).reduce((n, d) => n + d.amount, 0))
  const most = Math.max(...sums)
  const w = 100 / sums.length
  return (
    <div className="mt-4">
      <p className="text-sm text-soft tabular-nums">{money(most)}</p>
      <svg viewBox="0 0 100 24" preserveAspectRatio="none" className="w-full h-28 border-y border-line" aria-hidden="true">
        {sums.map((v, i) => v > 0 && <rect key={i} x={i * w + w * 0.12} width={w * 0.76} y={24 - Math.max(0.5, (v / most) * 24)} height={Math.max(0.5, (v / most) * 24)} fill="var(--mark)"><title>{`${i + 1}: ${money(v)}`}</title></rect>)}
      </svg>
      <div className="flex justify-between text-sm text-soft tabular-nums" aria-hidden="true"><span>1</span><span>{Math.ceil(sums.length / 2)}</span><span>{sums.length}</span></div>
      <table className="w-full mt-4 text-start">
        <caption className="sr-only">{say('ui.spent_day')}</caption>
        <thead><tr className="text-sm text-soft"><th className="text-start font-medium">{say('ui.day')}</th><th className="text-start font-medium">{say('ui.model')}</th><th className="text-end font-medium">{say('ui.cost')}</th></tr></thead>
        <tbody>{[...data.days].reverse().filter((d) => d.amount > 0).map((d) => <tr key={d.day + d.model} className="border-t border-line"><td className="py-1.5 tabular-nums">{d.day}</td><td>{d.model || say('ui.model_tests')}</td><td className="text-end tabular-nums">{money(d.amount)}</td></tr>)}</tbody>
      </table>
    </div>
  )
}

/** Only parts with a problem. The whole list is under Connections. */
function Problems() {
  const { data } = useLoad<{ checks: Check[] }>('/health', ['health.changed', 'settings.changed', 'connections.changed'])
  const bad = data?.checks.filter((c) => c.state === 'bad') ?? []
  if (!bad.length) return null
  return <section className="mb-8"><h2 className="mb-2">{say('ui.problems')}</h2><ul className="card divide-y divide-line">{bad.map((c) => (
    <li key={c.name + c.say} className="p-4 flex flex-wrap items-center gap-3 justify-between"><span className="min-w-0 flex-1 basis-60"><span className="block font-medium">{c.say}</span><span className="block text-soft">{c.fix}</span></span>
      {c.place && <Go to={c.place} className="btn">{say('ui.fix')}</Go>}</li>))}</ul></section>
}

const tabs = (): [string, string][] => [['/today', say('ui.now')], ['/today/scheduled', say('ui.scheduled')], ['/today/history', say('ui.history')]]

function Now() {
  const { data, error, load } = useLoad<List>('/tasks?limit=8', ['task.updated', 'settings.changed', 'approval.asked', 'approval.closed'])
  const { act, problem } = useAct(load)
  const [open, setOpen] = useState(false)
  const used = data && data.month_limit > 0 ? data.month_spent / data.month_limit : 0
  const questions = data?.open.filter((t) => t.state === 'waiting' && t.reason === 'question') ?? []
  const others = data?.open.filter((t) => !questions.includes(t) && t.reason !== 'approval') ?? []
  const recent = data?.recent.filter((t) => t.state === 'finished') ?? []
  if (error) return <Problem error={error} retry={load} />
  if (!data) return <Loading />
  return <>
    {problem}
    <Problems />
    {(data.approvals.length > 0 || questions.length > 0) && <section className="mb-8"><h2 className="mb-2">{say('ui.needs_you')}</h2>
      <div className="grid gap-3">{data.approvals.map((a) => <ApprovalCard key={a.id} approval={a} elsewhere done={load} />)}
        {questions.map((t) => <div key={t.id} className="card !border-warn p-4 flex flex-wrap items-center justify-between gap-3"><span className="min-w-0"><span className="block font-medium break-words">{t.title}</span><span className="text-soft">{sayCode('reason', 'question')}</span></span><Go to={`/chat/${t.chat_id}`} className="btn btn-main">{say('ui.answer')}</Go></div>)}</div></section>}
    <div className="grid gap-3 mb-8 empty:hidden"><ServiceQuestions /></div>
    {others.length > 0 && <section className="mb-8"><div className="flex items-center justify-between mb-2"><h2>{say('ui.working_on')}</h2><button className="btn" onClick={() => act(() => api('POST', '/stop-all'))}>{say('ui.stop_all')}</button></div>
      <ul className="card overflow-hidden">{others.map((t) => <Row key={t.id} task={t} stop={() => act(() => api('POST', `/tasks/${t.id}/stop`))} />)}</ul></section>}
    <section className="card p-4 mb-8">
      <div className="flex flex-wrap justify-between gap-x-4 mb-2"><h2>{say('ui.spent_month')}</h2>
        <p className="tabular-nums">{say('ui.spent_of', { spent: money(data.month_spent), limit: money(data.month_limit) })}</p></div>
      <div className="h-2.5 rounded-full bg-sunk overflow-hidden" aria-hidden="true"><div className="h-full rounded-full" style={{ width: `${Math.min(100, used * 100)}%`, background: used >= 0.8 ? 'var(--warn)' : 'var(--mark)' }} /></div>
      {used >= 1 ? <p className="mt-2">{sayCode('reason', 'month_limit')}</p> : used >= 0.8 ? <p className="mt-2">{say('ui.spent_most')}</p> : used >= 0.5 && <p className="mt-2">{say('ui.spent_half')}</p>}
      <button className="link min-h-11 mt-1" aria-expanded={open} onClick={() => setOpen(!open)}>{say('ui.spent_day')}</button>
      {open && <ByDay />}
    </section>
    {recent.length > 0 ? <section><h2 className="mb-2">{say('ui.recent')}</h2><ul className="card overflow-hidden">{recent.map((t) => <Row key={t.id} task={t} />)}</ul>
      <Go to="/today/history" className="link min-h-11 inline-flex items-center">{say('ui.all_history')}</Go></section>
      : !data.open.length && <Empty title={say('ui.nothing_yet')} help={say('ui.nothing_help')}><Go to="/" className="btn btn-main">{say('ui.ask_something')}</Go></Empty>}
  </>
}

type Found = { found: { kind: string; ref: string; name?: string; text: string; task_id?: string; chat_id?: string }[]; files?: string[] }
function Search({ q }: { q: string }) {
  const { data, error, load } = useLoad<Found>(`/search?q=${encodeURIComponent(q)}`)
  if (error) return <Problem error={error} retry={load} />
  if (!data) return <Loading />
  if (!data.found.length && !data.files?.length) return <p role="status">{say('ui.found_nothing', { words: q })}</p>
  return <>
    <ul className="card divide-y divide-line">{data.found.map((f) => {
      const to = f.task_id ? `/task/${f.task_id}` : f.chat_id ? `/chat/${f.chat_id}` : f.kind === 'memory' ? '/memory' : undefined
      const inside = <><span className="text-sm text-soft">{f.kind === 'memory' ? say('ui.memory') : f.kind === 'task' ? say('ui.task') : f.kind === 'message' ? say('ui.message_word') : say('field.file')}</span><span className="block break-words whitespace-pre-wrap line-clamp-3">{f.text}</span></>
      return <li key={f.kind + f.ref}>{to ? <Go to={to} className="block px-4 py-3 hover:bg-sunk">{inside}</Go> : <div className="px-4 py-3">{inside}</div>}</li>
    })}</ul>
    {!!data.files?.length && <section className="mt-6"><h2 className="mb-2">{say('ui.files_found')}</h2><ul className="text-sm font-mono break-all grid gap-1">{data.files.map((f) => <li key={f}>{f}</li>)}</ul></section>}
  </>
}

function History() {
  const { data, error, load } = useLoad<List>('/tasks?limit=50', ['task.updated'])
  const cases = useLoad<Task[]>('/cases')
  const [older, setOlder] = useState<Task[]>([])
  const [more, setMore] = useState(true)
  const [problem, setProblem] = useState<Failure>()
  const [q, setQ] = useState('')
  const [asked, setAsked] = useState('')
  const [kept, setKept] = useState(false)
  useEffect(() => { const t = setTimeout(() => setAsked(q.trim()), 250); return () => clearTimeout(t) }, [q])
  const recent = data?.recent ?? []
  useEffect(() => { if (data) setMore(recent.length === 50) }, [data === undefined])
  const seen = new Set<string>()
  const finished = [...recent, ...older].filter((t) => t.state === 'finished' && !seen.has(t.id) && seen.add(t.id))
  const last = [...recent, ...older].at(-1)
  const loadMore = () => api<List>('GET', `/tasks?limit=50&before=${last!.updated_at}`).then((l) => { setOlder([...older, ...l.recent]); setMore(l.recent.length === 50) }, setProblem)
  return <>
    <label className="sr-only" htmlFor="find">{say('ui.find')}</label>
    <input id="find" type="search" className="field mb-4" placeholder={say('ui.find_hint')} value={q} onChange={(e) => setQ(e.target.value)} />
    {!!cases.data?.length && !asked && <button className="btn mb-4" aria-pressed={kept} onClick={() => setKept(!kept)}>{kept ? '✓ ' : ''}{say('ui.only_cases')}</button>}
    {error && <Problem error={error} retry={load} />}{problem && <Problem error={problem} />}
    {asked ? <Search q={asked} /> : !data ? !error && <Loading /> : kept ? <ul className="card overflow-hidden">{cases.data!.map((t) => <Row key={t.id} task={t} />)}</ul>
      : finished.length > 0 ? <><ul className="card overflow-hidden">{finished.map((t) => <Row key={t.id} task={t} />)}</ul>{more && <button className="btn mt-4" onClick={loadMore}>{say('ui.older')}</button>}</>
      : <Empty title={say('ui.nothing_yet')} help={say('ui.nothing_help')} />}
  </>
}

export function TodayPage({ tab }: { tab?: string }) {
  return <Page title={say('ui.today')}><Tabs label={say('ui.today')} list={tabs()} />{tab === 'scheduled' ? <JobsPage /> : tab === 'history' ? <History /> : <Now />}</Page>
}
