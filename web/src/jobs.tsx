import { useEffect, useState } from 'react'
import { api, useLoad, type Agent, type Task } from './api'
import { cost, Empty, Go, Labelled, Loading, Outcome, place, Problem, Sure, useAct } from './parts'
import { say, sayCode, sayName, when } from './text'

type Job = { id: string; agent_id: string; chat_id?: string; name: string; ask: string; rule: string; when: string; watch: string; watch_part: string; if_missed: string; cost_limit: number; next_run_at?: number; last_run_at?: number; last_problem?: string; paused: boolean }
type Permission = { id: string; ability: string; destination: string; job_id?: string; per_day: number; until: number }
type Pattern = 'daily' | 'weekdays' | 'weekly' | 'monthly' | 'hourly' | 'own'

/** Turns a simple rule back into the form it was made with. */
function read(rule: string): { pattern: Pattern; time: string; day: string; date: string } {
  const [m, h, d, mo, w] = rule.split(/\s+/)
  const time = /^\d+$/.test(m) && /^\d+$/.test(h) ? `${h.padStart(2, '0')}:${m.padStart(2, '0')}` : '08:00'
  const base = { time, day: /^\d$/.test(w) ? w : '1', date: /^\d+$/.test(d) ? d : '1' }
  const fixed = /^\d+$/.test(m) && /^\d+$/.test(h) && mo === '*'
  const pattern: Pattern = rule === '0 * * * *' ? 'hourly' : fixed && d === '*' && w === '*' ? 'daily' : fixed && d === '*' && w === '1-5' ? 'weekdays' : fixed && d === '*' && /^\d$/.test(w) ? 'weekly' : fixed && /^\d+$/.test(d) && w === '*' ? 'monthly' : 'own'
  return { pattern, ...base }
}

function JobForm({ old, agents, done }: { old?: Job; agents: Agent[]; done: () => void }) {
  const start = read(old?.rule ?? '0 8 * * *')
  const [f, setF] = useState({ name: old?.name ?? '', ask: old?.ask ?? '', agent_id: old?.agent_id ?? agents.find((a) => a.main)?.id ?? '', watch: old?.watch ?? '', watch_part: old?.watch_part ?? '', if_missed: old?.if_missed ?? 'run_late' })
  const [limit, setLimit] = useState(old ? String(old.cost_limit / 1e6) : '')
  const [t, setT] = useState(start)
  const [own, setOwn] = useState(old?.rule ?? '0 8 * * *')
  const [says, setSays] = useState<{ words: string; next: number }>()
  const [wrong, setWrong] = useState('')
  const { act, busy, problem } = useAct(done)
  const [h, m] = t.time.split(':').map(Number)
  const rule = t.pattern === 'own' ? own : t.pattern === 'hourly' ? '0 * * * *' : `${m || 0} ${h || 0} ${t.pattern === 'monthly' ? t.date : '*'} * ${t.pattern === 'weekdays' ? '1-5' : t.pattern === 'weekly' ? t.day : '*'}`
  useEffect(() => {
    const timer = setTimeout(() => api<{ words: string; next: number }>('POST', '/jobs/when', { rule }).then((s) => { setSays(s); setWrong('') }, (e) => { setSays(undefined); setWrong(e.message) }), 200)
    return () => clearTimeout(timer)
  }, [rule])
  const save = () => act(() => api(old ? 'PATCH' : 'POST', old ? `/jobs/${old.id}` : '/jobs', { ...f, rule, ...(limit === '' ? {} : { cost_limit: Number(limit) }) }))
  return (
    <form className="card p-4 sm:p-5 grid gap-5" onSubmit={(e) => { e.preventDefault(); void save() }}>
      <Labelled label={say('ui.name')}>{(p) => <input {...p} className="field" required maxLength={80} value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} />}</Labelled>
      <Labelled label={say('ui.job_ask')} help={say('ui.job_ask_help')}>{(p) => <textarea {...p} className="field min-h-24" required value={f.ask} onChange={(e) => setF({ ...f, ask: e.target.value })} />}</Labelled>
      <div className="flex flex-wrap gap-4">
        <Labelled label={say('ui.repeat')}>{(p) => <select {...p} className="field" value={t.pattern} onChange={(e) => { if (e.target.value === 'own') setOwn(rule); setT({ ...t, pattern: e.target.value as Pattern }) }}>
          {(['daily', 'weekdays', 'weekly', 'monthly', 'hourly', 'own'] as const).map((x) => <option key={x} value={x}>{say(`ui.repeat_${x}`)}</option>)}</select>}</Labelled>
        {t.pattern === 'weekly' && <Labelled label={say('ui.day')}>{(p) => <select {...p} className="field" value={t.day} onChange={(e) => setT({ ...t, day: e.target.value })}>{([1, 2, 3, 4, 5, 6, 0] as const).map((d) => <option key={d} value={d}>{say(`when.day${d}`)}</option>)}</select>}</Labelled>}
        {t.pattern === 'monthly' && <Labelled label={say('ui.day')}>{(p) => <input {...p} className="field max-w-28" type="number" min="1" max="31" required value={t.date} onChange={(e) => setT({ ...t, date: e.target.value })} />}</Labelled>}
        {t.pattern !== 'hourly' && t.pattern !== 'own' && <Labelled label={say('ui.time')}>{(p) => <input {...p} className="field" type="time" required value={t.time} onChange={(e) => setT({ ...t, time: e.target.value })} />}</Labelled>}
        {t.pattern === 'own' && <Labelled label={say('ui.rule')} help={say('ui.rule_help')}>{(p) => <input {...p} className="field font-mono" required value={own} onChange={(e) => setOwn(e.target.value)} />}</Labelled>}
      </div>
      <p role="status" className={wrong ? 'text-bad' : 'text-soft'}>{wrong || (says && <>{says.words}. {say('when.next', { times: when(says.next) })}</>)}</p>
      <details open={!!f.watch}><summary className="link min-h-11 cursor-pointer">{say('ui.job_more')}</summary>
        <div className="grid gap-5 pt-3">
          <Labelled label={say('ui.watch')} help={say('ui.watch_help')}>{(p) => <input {...p} className="field" value={f.watch} onChange={(e) => setF({ ...f, watch: e.target.value })} />}</Labelled>
          {f.watch && <Labelled label={say('ui.watch_part')} help={say('ui.watch_part_help')}>{(p) => <input {...p} className="field" value={f.watch_part} onChange={(e) => setF({ ...f, watch_part: e.target.value })} />}</Labelled>}
          {agents.length > 1 && <Labelled label={say('ui.agent')}>{(p) => <select {...p} className="field" value={f.agent_id} onChange={(e) => setF({ ...f, agent_id: e.target.value })}>{agents.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}</select>}</Labelled>}
          <Labelled label={say('ui.if_missed')}>{(p) => <select {...p} className="field" value={f.if_missed} onChange={(e) => setF({ ...f, if_missed: e.target.value })}><option value="run_late">{say('ui.missed_late')}</option><option value="skip">{say('ui.missed_skip')}</option></select>}</Labelled>
          <Labelled label={say('ui.job_limit')}>{(p) => <input {...p} className="field max-w-40" type="number" min="0" step="any" value={limit} onChange={(e) => setLimit(e.target.value)} />}</Labelled>
        </div></details>
      {problem}
      <div className="flex gap-2"><button className="btn btn-main" disabled={busy || !!wrong}>{say('ui.save')}</button><button type="button" className="btn" onClick={done}>{say('ui.cancel')}</button></div>
    </form>
  )
}

function Runs({ id }: { id: string }) {
  const { data } = useLoad<Task[]>(`/jobs/${id}/tasks`, ['task.updated'])
  if (!data) return <Loading />
  if (!data.length) return <p className="text-soft">{say('ui.job_no_runs')}</p>
  return <ul>{data.map((t) => <li key={t.id}><Go to={`/task/${t.id}`} className="flex flex-wrap gap-x-4 py-2 border-t border-line"><Outcome task={t} /><span className="text-soft tabular-nums">{when(t.created_at)} · {cost(t)}</span></Go></li>)}</ul>
}

function JobCard({ j, agents, load }: { j: Job; agents: Agent[]; load: () => void }) {
  const [edit, setEdit] = useState(false)
  const [runs, setRuns] = useState(false)
  const { act, busy, problem } = useAct(load)
  if (edit) return <li><JobForm old={j} agents={agents} done={() => { setEdit(false); load() }} /></li>
  return (
    <li className="card p-4 sm:p-5">
      <h3 className="font-semibold text-lg break-words">{j.name}</h3>
      <p>{j.when}{j.paused ? ` · ${say('ui.paused')}` : j.next_run_at ? ` · ${say('when.next', { times: when(j.next_run_at) })}` : ''}</p>
      <p className="text-soft whitespace-pre-wrap break-words line-clamp-3">{j.ask}</p>
      {j.watch && <p className="text-soft break-all">{say('field.watch')}: {j.watch}{j.watch_part && ` (${j.watch_part})`}</p>}
      {j.last_problem && <p className="text-warn font-medium">{sayCode('reason', j.last_problem)}</p>}
      {problem}
      <div className="flex flex-wrap gap-2 mt-3">
        <button className="btn" disabled={busy} onClick={() => act(() => api('POST', `/jobs/${j.id}/run`))}>{say('ui.run_now')}</button>
        <button className="btn" disabled={busy} onClick={() => act(() => api('PATCH', `/jobs/${j.id}`, { paused: !j.paused }))}>{j.paused ? say('ui.go_on') : say('ui.pause')}</button>
        <button className="btn" onClick={() => setEdit(true)}>{say('ui.change')}</button>
        <button className="btn btn-quiet" aria-expanded={runs} onClick={() => setRuns(!runs)}>{say('ui.job_runs')}</button>
        {j.chat_id && <Go to={`/chat/${j.chat_id}`} className="btn btn-quiet">{say('ui.open_chat')}</Go>}
        <Sure quiet label={say('ui.remove')} title={say('ui.remove_title', { name: j.name })} help={say('ui.job_remove_help')} yes={() => act(() => api('DELETE', `/jobs/${j.id}`))} />
      </div>
      {runs && <div className="mt-3"><Runs id={j.id} /></div>}
    </li>
  )
}

export function JobsPage() {
  const jobs = useLoad<Job[]>('/jobs', ['jobs.changed'])
  const agents = useLoad<Agent[]>('/agents')
  const allowed = useLoad<Permission[]>('/permissions', ['approval.closed'])
  const [adding, setAdding] = useState(false)
  const { act, problem } = useAct(allowed.load)
  if (jobs.error) return <Problem error={jobs.error} retry={jobs.load} />
  if (!jobs.data || !agents.data) return <Loading />
  return <>
    {adding ? <div className="mb-6"><JobForm agents={agents.data} done={() => { setAdding(false); void jobs.load() }} /></div> : jobs.data.length > 0 && <button className="btn mb-4" onClick={() => setAdding(true)}>{say('ui.add_job')}</button>}
    {jobs.data.length ? <ul className="grid gap-3">{jobs.data.map((j) => <JobCard key={j.id} j={j} agents={agents.data!} load={jobs.load} />)}</ul>
      : !adding && <Empty title={say('ui.no_jobs')} help={say('ui.no_jobs_help')}><button className="btn btn-main" onClick={() => setAdding(true)}>{say('ui.add_job')}</button></Empty>}
    {!!allowed.data?.length && <section className="mt-10"><h2 className="mb-1">{say('ui.standing')}</h2><p className="text-soft mb-3">{say('ui.standing_help')}</p>{problem}
      <ul className="card divide-y divide-line">{allowed.data.map((x) => <li key={x.id} className="p-4 flex flex-wrap items-center justify-between gap-3">
        <span className="min-w-0"><span className="block font-medium break-words">{sayName('ability', x.ability)} · {place(x.destination)}</span><span className="text-soft">{jobs.data!.find((j) => j.id === x.job_id)?.name} · {say('ui.standing_facts', { n: x.per_day, time: when(x.until) })}</span></span>
        <button className="btn" onClick={() => act(() => api('DELETE', `/permissions/${x.id}`))}>{say('ui.end')}</button></li>)}</ul></section>}
  </>
}
