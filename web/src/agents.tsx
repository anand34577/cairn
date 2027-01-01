import { useEffect, useState } from 'react'
import { allows, api, useLoad, type Agent, type Model, type Session, type Skill } from './api'
import { Empty, Go, Labelled, Loading, Page, Problem, Sure, Tabs, Tick, useAct } from './parts'
import { say, sayName, when, type Key } from './text'

// Ready-made agents. Their words are in the language files, as ready.1 and so on.
const ready: { n: number; abilities: string[] }[] = [
  { n: 1, abilities: ['web.*', 'memory.find', 'chat.find', 'file.write'] },
  { n: 2, abilities: ['web.read', 'file.list', 'file.read', 'file.find', 'file.write', 'file.give', 'memory.*', 'email.draft'] },
  { n: 3, abilities: ['memory.*', 'chat.find', 'job.add', 'file.list', 'file.read', 'file.write'] },
  { n: 4, abilities: ['file.list', 'file.read', 'file.find', 'file.write', 'file.move', 'file.trash', 'file.give', 'file.keep'] },
  { n: 5, abilities: ['web.*', 'memory.*', 'file.read', 'file.list'] },
]
const word = (n: number, part = '') => say(`ready.${n}${part}` as Key)

export const agentTabs = (): [string, string][] => [['/agents', say('ui.agents')], ['/skills', say('ui.skills')], ['/tools', say('ui.tools')], ['/memory', say('ui.memory')], ['/you', say('ui.about_you')]]

type Offer = { name: string; about: string; kind: string; enabled: boolean; service?: string }
const fits = (pattern: string, name: string) => pattern === name || (pattern.endsWith('*') && name.startsWith(pattern.slice(0, -1)))

function Editor({ old, agents, session, done }: { old?: Agent; agents: Agent[]; session: Session; done: () => void }) {
  const [a, setA] = useState({ name: old?.name ?? '', about: old?.about ?? '', soul: old?.soul ?? '', work: old?.work ?? '', model: old?.model ?? '', thinking: old?.thinking ?? '', abilities: old?.abilities ?? ['*'], team: old?.team ?? [], shared: old?.shared ?? false })
  const offers = useLoad<Offer[]>('/abilities')
  const models = useLoad<Model[]>('/models')
  const skills = useLoad<Skill[]>('/skills')
  const [given, setGiven] = useState<Record<string, boolean>>({}) // changes only
  const { act, busy, problem } = useAct(done)
  const save = async () => {
    const saved = await api<Agent>(old ? 'PATCH' : 'POST', old ? `/agents/${old.id}` : '/agents', a)
    for (const [k, allowed] of Object.entries(given)) await api('POST', `/skills/${k}/choose`, { agent: old?.id ?? saved.id, allowed })
  }
  const choosable = skills.data?.filter((k) => k.state === 'on' && k.choices?.[''] !== false) ?? []
  const all = a.abilities.includes('*')
  const has = (n: string) => a.abilities.some((p) => fits(p, n))
  const toggle = (n: string, on: boolean) => {
    // A pattern such as memory.* becomes the names it stood for.
    const names = (offers.data ?? []).map((o) => o.name).filter(has)
    setA({ ...a, abilities: on ? [...names, n] : names.filter((x) => x !== n) })
  }
  const begin = (n: number) => setA({ ...a, ...(n ? { name: word(n), about: word(n, '.about'), soul: word(n, '.soul'), work: word(n, '.work'), abilities: ready[n - 1].abilities } : { name: '', about: '', soul: '', work: '', abilities: ['*'] }) })
  const groups = [...new Set((offers.data ?? []).map((o) => o.service ?? o.name.split('.')[0]))]
  const others = agents.filter((x) => x.id !== old?.id)
  return (
    <form className="card p-4 sm:p-6 grid gap-6" onSubmit={(e) => { e.preventDefault(); void act(save) }}>
      {!old && <Labelled label={say('ui.start_from')} help={say('ui.start_from_help')}>{(p) => <select {...p} className="field" defaultValue="0" onChange={(e) => begin(Number(e.target.value))}><option value="0">{say('ui.start_empty')}</option>{ready.map((r) => <option key={r.n} value={r.n}>{word(r.n)}: {word(r.n, '.about')}</option>)}</select>}</Labelled>}
      <Labelled label={say('ui.name')}>{(p) => <input {...p} className="field" required maxLength={60} value={a.name} onChange={(e) => setA({ ...a, name: e.target.value })} />}</Labelled>
      <Labelled label={say('ui.agent_about')} help={say('ui.agent_about_help')}>{(p) => <input {...p} className="field" maxLength={1000} value={a.about} onChange={(e) => setA({ ...a, about: e.target.value })} />}</Labelled>
      <Labelled label={say('ui.soul')} help={say('ui.soul_help')}>{(p) => <textarea {...p} className="field min-h-40" maxLength={12000} value={a.soul} onChange={(e) => setA({ ...a, soul: e.target.value })} />}</Labelled>
      <Labelled label={say('ui.work')} help={say('ui.work_help')}>{(p) => <textarea {...p} className="field min-h-32" maxLength={12000} value={a.work} onChange={(e) => setA({ ...a, work: e.target.value })} />}</Labelled>
      <Labelled label={say('ui.model')}>{(p) => <select {...p} className="field" value={a.model} onChange={(e) => setA({ ...a, model: e.target.value })}><option value="">{say('ui.usual_model')}</option>{models.data?.map((m) => <option key={m.name} value={m.name}>{m.model}</option>)}</select>}</Labelled>
      <Labelled label={say('ui.thinking_level')} help={say('ui.thinking_help')}>{(p) => <select {...p} className="field" value={a.thinking} onChange={(e) => setA({ ...a, thinking: e.target.value })}>{['', 'off', 'low', 'medium', 'high', 'max'].map((l) => <option key={l} value={l}>{say(`think.${l || 'usual'}` as Key)}</option>)}</select>}</Labelled>
      <fieldset><legend className="font-medium">{say('ui.skills')}</legend><p className="text-sm text-soft mb-2">{say('ui.agent_skills_help')}</p>
        {choosable.map((k) => <Tick key={k.id} label={k.name} help={k.about} on={given[k.id] ?? allows(k, old?.id ?? '-')} set={(on) => setGiven({ ...given, [k.id]: on })} />)}
        {!choosable.length && <Go to="/skills" className="link min-h-11 inline-flex items-center">{say('ui.skill_add_first')}</Go>}
      </fieldset>
      <fieldset><legend className="font-medium">{say('ui.abilities')}</legend><p className="text-sm text-soft mb-2">{say('ui.abilities_help')}</p>
        <Tick label={say('ui.all_abilities')} help={say('ui.all_abilities_help')} on={all} set={(on) => setA({ ...a, abilities: on ? ['*'] : (offers.data ?? []).map((o) => o.name) })} />
        {!all && (!offers.data ? <Loading /> : <div className="grid sm:grid-cols-2 gap-x-6 mt-2">{groups.map((g) => <div key={g} className="border-t border-line py-2">{offers.data!.filter((o) => (o.service ?? o.name.split('.')[0]) === g).map((o) => <Tick key={o.name} label={sayName('ability', o.name)} help={o.enabled ? undefined : say('ui.switched_off')} on={has(o.name)} set={(on) => toggle(o.name, on)} />)}</div>)}</div>)}
      </fieldset>
      {others.length > 0 && <fieldset><legend className="font-medium">{say('ui.team')}</legend><p className="text-sm text-soft mb-2">{say('ui.team_help')}</p>
        {others.map((x) => <Tick key={x.id} label={x.name} help={x.about} on={a.team.includes(x.id)} set={(on) => setA({ ...a, team: on ? [...a.team, x.id] : a.team.filter((i) => i !== x.id) })} />)}</fieldset>}
      {(session.person.role === 'owner' || session.person.role === 'admin') && <Tick label={say('ui.shared')} help={say('ui.shared_help')} on={a.shared} set={(shared) => setA({ ...a, shared })} />}
      {problem}
      <div className="flex gap-2"><button className="btn btn-main" disabled={busy}>{say('ui.save')}</button><button type="button" className="btn" onClick={done}>{say('ui.cancel')}</button></div>
    </form>
  )
}

function AgentCard({ a, skills, agents, session, load }: { a: Agent; skills: Skill[]; agents: Agent[]; session: Session; load: () => void }) {
  const [edit, setEdit] = useState(false)
  const { act, busy, problem } = useAct(load)
  if (edit) return <li><Editor old={a} agents={agents} session={session} done={() => { setEdit(false); load() }} /></li>
  const team = a.team.map((id) => agents.find((x) => x.id === id)?.name).filter(Boolean)
  const had = skills.filter((k) => allows(k, a.id)).map((k) => k.name)
  return (
    <li className="card p-4 sm:p-5">
      <h3 className="font-semibold text-lg break-words">{a.name}{a.main && <span className="ms-3 text-base text-mark font-medium">● {say('ui.main_agent')}</span>}</h3>
      {a.about && <p className="break-words">{a.about}</p>}
      <p className="text-soft">{[a.abilities.includes('*') ? say('ui.all_abilities') : say('ui.n_abilities', { n: a.abilities.length }), team.length ? say('ui.works_with', { names: team.join(', ') }) : '', a.shared ? say('ui.shared_short') : '', a.mine ? '' : say('ui.not_mine'), a.source ? say('ui.from_plugin') : ''].filter(Boolean).join(' · ')}</p>
      <p className="text-soft break-words">{say('ui.skills')}: {had.length ? had.slice(0, 6).join(', ') + (had.length > 6 ? ` +${had.length - 6}` : '') : say('ui.none_chosen')}{a.thinking && ` · ${say('ui.thinking_level')}: ${say(`think.${a.thinking}` as Key)}`}</p>
      {a.soul && <details className="mt-1"><summary className="link min-h-11 inline-flex items-center cursor-pointer">{say('ui.soul')}</summary><p className="whitespace-pre-wrap break-words border-s-2 border-line ps-3">{a.soul}</p>{a.work && <><p className="font-medium mt-3">{say('ui.work')}</p><p className="whitespace-pre-wrap break-words border-s-2 border-line ps-3">{a.work}</p></>}</details>}
      {problem}
      <div className="flex flex-wrap gap-2 mt-3">
        <Go to={`/new/${a.id}`} className="btn btn-main">{say('ui.talk')}</Go>
        {a.mine && <button className="btn" onClick={() => setEdit(true)}>{say('ui.change')}</button>}
        <Go to={`/sees/${a.id}`} className="btn">{say('ui.sees')}</Go>
        <Go to={`/you/${a.id}`} className="btn">{say('ui.how_treats_me')}</Go>
        {a.mine && <button className="btn btn-quiet" disabled={busy} onClick={() => act(() => api('POST', `/agents/${a.id}/undo`))}>{say('ui.earlier_version')}</button>}
        {a.mine && <a className="btn btn-quiet" href={`/api/v1/agents/${a.id}/plugin`} download title={say('ui.as_plugin_help')}>{say('ui.as_plugin')}</a>}
        {a.mine && !a.main && <Sure quiet label={say('ui.remove')} title={say('ui.remove_title', { name: a.name })} help={say('ui.agent_remove_help')} yes={() => act(() => api('DELETE', `/agents/${a.id}`))} />}
      </div>
    </li>
  )
}

export function AgentsPage({ session }: { session: Session }) {
  const { data, error, load } = useLoad<Agent[]>('/agents', ['agents.changed'])
  const skills = useLoad<Skill[]>('/skills', ['skills.changed'])
  const [adding, setAdding] = useState(false)
  return (
    <Page title={say('ui.agents')} action={!adding && session.person.role !== 'viewer' && <button className="btn" onClick={() => setAdding(true)}>{say('ui.add_agent')}</button>}>
      <Tabs label={say('ui.agents')} list={agentTabs()} />
      {error && <Problem error={error} retry={load} />}
      {!data && !error && <Loading />}
      {adding && data && <div className="mb-6"><Editor agents={data} session={session} done={() => { setAdding(false); void load() }} /></div>}
      {data && <ul className="grid gap-3">{data.map((a) => <AgentCard key={a.id} a={a} skills={skills.data ?? []} agents={data} session={session} load={load} />)}</ul>}
    </Page>
  )
}

// ---- Memory ----

type Fact = { id: string; agent_id?: string; fact: string; state: 'suggested' | 'accepted'; origin: string; source_task_id?: string; conflicts_with?: string; created_at: number }

function FactRow({ f, all, agents, load }: { f: Fact; all: Fact[]; agents: Agent[]; load: () => void }) {
  const [edit, setEdit] = useState(false)
  const [fact, setFact] = useState(f.fact)
  const { act, busy, problem } = useAct(load)
  const other = all.find((x) => x.id === f.conflicts_with)
  return (
    <li className="p-4">
      {edit ? <form className="grid gap-2" onSubmit={async (e) => { e.preventDefault(); if (await act(() => api('PATCH', `/memories/${f.id}`, { fact }))) setEdit(false) }}>
        <label className="sr-only" htmlFor={'m' + f.id}>{say('ui.fact')}</label><textarea id={'m' + f.id} className="field" required maxLength={2000} value={fact} onChange={(e) => setFact(e.target.value)} />
        <div className="flex gap-2"><button className="btn btn-main" disabled={busy}>{say('ui.save')}</button><button type="button" className="btn" onClick={() => { setEdit(false); setFact(f.fact) }}>{say('ui.cancel')}</button></div></form>
        : <>
          <p className="break-words">{f.fact}</p>
          <p className="text-sm text-soft">{sayName('origin', f.origin)} · {when(f.created_at)}{f.agent_id && ` · ${say('ui.only_agent', { name: agents.find((a) => a.id === f.agent_id)?.name ?? '' })}`}</p>
          {other && <p className="text-warn">{say('ui.conflict', { fact: other.fact })}</p>}
          <div className="flex flex-wrap gap-2 mt-2">
            {f.state === 'suggested' && <button className="btn btn-main" disabled={busy} onClick={() => act(() => api('PATCH', `/memories/${f.id}`, {}))}>{say('ui.remember')}</button>}
            <button className="btn" onClick={() => setEdit(true)}>{say('ui.change')}</button>
            {f.state === 'suggested' ? <button className="btn" disabled={busy} onClick={() => act(() => api('DELETE', `/memories/${f.id}`))}>{say('ui.dont_remember')}</button>
              : <Sure quiet label={say('ui.forget')} title={say('ui.forget')} help={say('ui.forget_help')} yes={() => act(() => api('DELETE', `/memories/${f.id}`))} />}
            {f.source_task_id && <Go to={`/task/${f.source_task_id}`} className="btn btn-quiet">{say('ui.where_from')}</Go>}
          </div></>}
      {problem}
    </li>
  )
}

export function MemoryPage() {
  const { data, error, load } = useLoad<Fact[]>('/memories', ['memory.changed'])
  const agents = useLoad<Agent[]>('/agents')
  const [fact, setFact] = useState('')
  const [agent, setAgent] = useState('')
  const { act, busy, problem } = useAct(load)
  const list = (state: string) => data!.filter((f) => f.state === state)
  const rows = (l: Fact[]) => <ul className="card divide-y divide-line">{l.map((f) => <FactRow key={f.id} f={f} all={data!} agents={agents.data ?? []} load={load} />)}</ul>
  return (
    <Page title={say('ui.memory')}>
      <Tabs label={say('ui.agents')} list={agentTabs()} />
      <p className="text-soft mb-6">{say('ui.memory_help')}</p>
      {error && <Problem error={error} retry={load} />}
      {!data && !error && <Loading />}
      {data && <>
        {list('suggested').length > 0 && <section className="mb-8"><h2 className="mb-2">{say('ui.suggested')}</h2>{rows(list('suggested'))}</section>}
        <form className="card p-4 grid gap-3 mb-8" onSubmit={async (e) => { e.preventDefault(); if (await act(() => api('POST', '/memories', { fact, agent }))) setFact('') }}>
          <Labelled label={say('ui.add_fact')}>{(p) => <textarea {...p} className="field" required maxLength={2000} placeholder={say('ui.add_fact_hint')} value={fact} onChange={(e) => setFact(e.target.value)} />}</Labelled>
          {(agents.data?.length ?? 0) > 1 && <Labelled label={say('ui.for_whom')}>{(p) => <select {...p} className="field" value={agent} onChange={(e) => setAgent(e.target.value)}><option value="">{say('ui.every_agent')}</option>{agents.data!.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}</select>}</Labelled>}
          {problem}
          <button className="btn btn-main justify-self-start" disabled={busy || !fact.trim()}>{say('ui.remember')}</button>
        </form>
        {list('accepted').length > 0 ? <section><h2 className="mb-2">{say('ui.remembered')}</h2>{rows(list('accepted'))}</section> : <Empty title={say('ui.memory_none')} help={say('ui.memory_none_help')} />}
      </>}
    </Page>
  )
}

// ---- How you want to be treated ----

type Profile = { agent_id: string; call_me: string; about_me: string; tone: string; length: string; language: string; wishes: string }

function Treat({ agent }: { agent: string }) {
  const { data, error, load } = useLoad<Profile>(`/profile?agent=${agent}`)
  const [p, setP] = useState<Profile>()
  const [saved, setSaved] = useState(false)
  useEffect(() => { if (data) setP({ ...data, agent_id: agent }) }, [data, agent])
  const { act, busy, problem } = useAct(load)
  if (error) return <Problem error={error} retry={load} />
  if (!p) return <Loading />
  const set = (k: keyof Profile) => (e: { target: { value: string } }) => { setP({ ...p, [k]: e.target.value }); setSaved(false) }
  return (
    <form className="grid gap-5" onSubmit={async (e) => { e.preventDefault(); if (await act(() => api('PUT', '/profile', p))) setSaved(true) }}>
      <Labelled label={say('ui.call_me')}>{(x) => <input {...x} className="field" maxLength={60} value={p.call_me} onChange={set('call_me')} />}</Labelled>
      <Labelled label={say('ui.about_me')} help={say('ui.about_me_help')}>{(x) => <textarea {...x} className="field min-h-24" maxLength={3000} value={p.about_me} onChange={set('about_me')} />}</Labelled>
      <div className="grid sm:grid-cols-3 gap-4">
        <Labelled label={say('ui.tone')}>{(x) => <input {...x} className="field" maxLength={60} list="tones" value={p.tone} onChange={set('tone')} />}</Labelled>
        <Labelled label={say('ui.length')}>{(x) => <input {...x} className="field" maxLength={60} list="lengths" value={p.length} onChange={set('length')} />}</Labelled>
        <Labelled label={say('ui.answers_in')}>{(x) => <input {...x} className="field" maxLength={60} list="tongues" value={p.language} onChange={set('language')} />}</Labelled>
      </div>
      <datalist id="tones"><option value={say('ui.tone_1')} /><option value={say('ui.tone_2')} /><option value={say('ui.tone_3')} /><option value={say('ui.tone_4')} /></datalist>
      <datalist id="lengths"><option value={say('ui.length_1')} /><option value={say('ui.length_2')} /></datalist>
      <datalist id="tongues"><option value="English" /><option value="हिन्दी" /><option value="Hinglish" /></datalist>
      <Labelled label={say('ui.wishes')} help={say('ui.wishes_help')}>{(x) => <textarea {...x} className="field min-h-24" maxLength={3000} value={p.wishes} onChange={set('wishes')} />}</Labelled>
      {problem}
      <div className="flex items-center gap-3"><button className="btn btn-main" disabled={busy}>{say('ui.save')}</button><span role="status" className="text-good font-medium">{saved && '✓ ' + say('ui.saved')}</span></div>
    </form>
  )
}

type Device = { id: string; channel: string; label: string; linked_at: number }
export function You({ session, agent }: { session: Session; agent?: string }) {
  const agents = useLoad<Agent[]>('/agents')
  const [who, setWho] = useState(agent ?? '')
  const devices = useLoad<Device[]>('/identities', ['health.changed'])
  const [me, setMe] = useState({ name: session.person.name, language: session.person.language, time_zone: session.person.time_zone })
  const { act, busy, problem } = useAct(devices.load)
  const [saved, setSaved] = useState(false)
  return (
    <Page title={say('ui.about_you')}>
      <Tabs label={say('ui.agents')} list={agentTabs()} />
      <p className="text-soft mb-6">{say('ui.you_help')}</p>
      {(agents.data?.length ?? 0) > 1 && <div className="mb-6"><Labelled label={say('ui.for_whom')} help={say('ui.for_whom_help')}>{(p) => <select {...p} className="field" value={who} onChange={(e) => setWho(e.target.value)}><option value="">{say('ui.every_agent')}</option>{agents.data!.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}</select>}</Labelled></div>}
      <Treat key={who} agent={who} />
      <section className="mt-12"><h2 className="mb-3">{say('ui.your_details')}</h2>
        <form className="grid sm:grid-cols-3 gap-4 items-start" onSubmit={async (e) => { e.preventDefault(); if (await act(() => api('PATCH', '/me', me))) setSaved(true) }}>
          <Labelled label={say('ui.name')}>{(p) => <input {...p} className="field" required maxLength={60} value={me.name} onChange={(e) => setMe({ ...me, name: e.target.value })} />}</Labelled>
          <Labelled label={say('ui.page_language')}>{(p) => <select {...p} className="field" value={me.language} onChange={(e) => setMe({ ...me, language: e.target.value })}><option value="">{say('ui.as_settings')}</option><option value="en">English</option><option value="hi">हिन्दी</option></select>}</Labelled>
          <Labelled label={say('ui.time_zone')}>{(p) => <Zone {...p} value={me.time_zone} set={(time_zone) => setMe({ ...me, time_zone })} />}</Labelled>
          <div className="flex items-center gap-3 sm:col-span-3"><button className="btn" disabled={busy}>{say('ui.save')}</button><span role="status" className="text-good font-medium">{saved && '✓ ' + say('ui.saved_reload')}</span></div>
        </form></section>
      {problem}
      <section className="mt-12"><h2 className="mb-1">{say('ui.devices')}</h2><p className="text-soft mb-3">{say('ui.devices_help')}</p>
        <ul className="card divide-y divide-line">{devices.data?.map((d) => <li key={d.id} className="p-4 flex flex-wrap items-center justify-between gap-3"><span><span className="block font-medium break-words">{d.channel === 'telegram' ? 'Telegram' : d.channel === 'email' ? say('ui.email') : d.label || say('ui.browser')}{d.id === session.id && <span className="text-mark"> · {say('ui.this_one')}</span>}</span><span className="text-soft">{when(d.linked_at)}</span></span>
          {d.id !== session.id && <button className="btn" disabled={busy} onClick={() => act(() => api('DELETE', `/identities/${d.id}`))}>{say('ui.end')}</button>}</li>)}</ul></section>
    </Page>
  )
}

export function Zone({ value, set, ...rest }: { id: string; 'aria-describedby'?: string; value: string; set: (v: string) => void; disabled?: boolean }) {
  return <><input {...rest} className="field" list="zones" placeholder={Intl.DateTimeFormat().resolvedOptions().timeZone} value={value} onChange={(e) => set(e.target.value)} />
    <datalist id="zones">{Intl.supportedValuesOf('timeZone').map((z) => <option key={z} value={z} />)}</datalist></>
}
