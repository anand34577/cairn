import { useRef, useState } from 'react'
import { agentTabs } from './agents'
import { allows, api, useLoad, type Agent, type Session, type Skill } from './api'
import { Empty, Go, Labelled, Loading, Modal, Page, Problem, Sure, Switch, Tabs, Tick, useAct } from './parts'
import { count, say, sayName, when } from './text'

type File = { name: string; text: string }
type Warning = { code: string; detail?: string }
type Found = Skill & { body: string; files?: File[]; warnings: Warning[] }
type Words = { name: string; about: string; body: string; use: Skill['use']; files: File[]; everyone: boolean; shared: boolean; agents: string[] }

const empty: Words = { name: '', about: '', body: '', use: 'auto', files: [], everyone: true, shared: false, agents: [] }
/** Any name becomes one that can be typed after a stroke. */
const plain = (s: string) => s.toLowerCase().replace(/[^a-z0-9-]+/g, '-').slice(0, 40)

function Who({ agents, everyone, chosen, set }: { agents: Agent[]; everyone: boolean; chosen: string[]; set: (everyone: boolean, agents: string[]) => void }) {
  return (
    <fieldset><legend className="font-medium">{say('ui.skill_who')}</legend>
      <Tick label={say('ui.skill_everyone')} help={say('ui.skill_everyone_help')} on={everyone} set={(on) => set(on, chosen)} />
      {!everyone && <div className="ps-8">{agents.map((a) => <Tick key={a.id} label={a.name} on={chosen.includes(a.id)} set={(on) => set(false, on ? [...chosen, a.id] : chosen.filter((x) => x !== a.id))} />)}</div>}
    </fieldset>
  )
}

/** Writes a skill, or changes one. */
function Editor({ old, agents, session, done }: { old?: Skill & { body: string; files?: File[] }; agents: Agent[]; session: Session; done: () => void }) {
  const [k, setK] = useState<Words>(old ? { ...empty, name: old.name, about: old.about, body: old.body, use: old.use, files: old.files ?? [], shared: old.shared } : empty)
  const { act, busy, problem } = useAct(done)
  const { agents: chosen, everyone, ...words } = k
  const save = () => act(() => api(old ? 'PATCH' : 'POST', old ? `/skills/${old.id}` : '/skills', old ? words : { ...words, everyone, agents: everyone ? [] : chosen }))
  const file = (i: number, f: Partial<File>) => setK({ ...k, files: k.files.map((x, n) => (n === i ? { ...x, ...f } : x)) })
  return (
    <form className="grid gap-5" onSubmit={(e) => { e.preventDefault(); void save() }}>
      <Labelled label={say('ui.name')} help={say('ui.skill_name_help', { name: k.name || 'weekly-report' })}>{(p) => <input {...p} className="field" required maxLength={40} spellCheck={false} value={k.name} onChange={(e) => setK({ ...k, name: plain(e.target.value) })} />}</Labelled>
      <Labelled label={say('ui.skill_about')} help={say('ui.skill_about_help')}>{(p) => <textarea {...p} className="field" required maxLength={1000} value={k.about} onChange={(e) => setK({ ...k, about: e.target.value })} />}</Labelled>
      <Labelled label={say('ui.skill_body')} help={say('ui.skill_body_help')}>{(p) => <textarea {...p} className="field min-h-56" required maxLength={50000} value={k.body} onChange={(e) => setK({ ...k, body: e.target.value })} />}</Labelled>
      <Labelled label={say('ui.skill_when')} help={say(k.use === 'auto' ? 'ui.skill_auto_help' : 'ui.skill_asked_help')}>{(p) => <select {...p} className="field" value={k.use} onChange={(e) => setK({ ...k, use: e.target.value as Skill['use'] })}><option value="auto">{say('ui.skill_auto')}</option><option value="asked">{say('ui.skill_asked')}</option></select>}</Labelled>
      {!old && <Who agents={agents} everyone={everyone} chosen={chosen} set={(everyone, agents) => setK({ ...k, everyone, agents })} />}
      <details><summary className="link min-h-11 inline-flex items-center cursor-pointer">{say('ui.skill_files', { n: k.files.length })}</summary>
        <p className="text-sm text-soft mb-3">{say('ui.skill_files_help')}</p>
        {k.files.map((f, i) => <div key={i} className="border-s-2 border-line ps-3 mb-4 grid gap-2">
          <Labelled label={say('ui.file_name')}>{(p) => <input {...p} className="field" required maxLength={200} value={f.name} onChange={(e) => file(i, { name: e.target.value })} />}</Labelled>
          <Labelled label={say('ui.file_text')}>{(p) => <textarea {...p} className="field min-h-24" value={f.text} onChange={(e) => file(i, { text: e.target.value })} />}</Labelled>
          <button type="button" className="btn btn-quiet justify-self-start" onClick={() => setK({ ...k, files: k.files.filter((_, n) => n !== i) })}>{say('ui.remove')}</button></div>)}
        {k.files.length < 20 && <button type="button" className="btn" onClick={() => setK({ ...k, files: [...k.files, { name: `notes-${k.files.length + 1}.md`, text: '' }] })}>{say('ui.add_file')}</button>}
      </details>
      {(session.person.role === 'owner' || session.person.role === 'admin') && <Tick label={say('ui.skill_shared')} help={say('ui.skill_shared_help')} on={k.shared} set={(shared) => setK({ ...k, shared })} />}
      {problem}
      <div className="flex gap-2"><button className="btn btn-main" disabled={busy}>{say('ui.save')}</button><button type="button" className="btn" onClick={done}>{say('ui.cancel')}</button></div>
    </form>
  )
}

const Warnings = ({ list }: { list: Warning[] }) => !list.length ? null : (
  <ul className="text-warn my-2">{list.map((w, i) => <li key={i} className="break-words"><span aria-hidden="true">! </span>{sayName('skill_warn', w.code)}{w.detail && w.code !== 'taken' && <span className="text-soft"> {w.detail}</span>}</li>)}</ul>
)

/** One skill before it is added: everything it says, and what stands out. */
function Look({ found, agents, source, done }: { found: Found; agents: Agent[]; source: string; done: () => void }) {
  const [name, setName] = useState(found.name)
  const [who, setWho] = useState({ everyone: true, agents: [] as string[] })
  const [added, setAdded] = useState(false)
  const { act, busy, problem } = useAct(done)
  const { about, body, files, use, needs } = found
  return (
    <li className="card p-4">
      <h3 className="font-semibold text-lg break-words">{found.name || say('ui.skill_no_name')}</h3>
      <p className="break-words">{about}</p>
      <Warnings list={found.warnings} />
      <details><summary className="link min-h-11 inline-flex items-center cursor-pointer">{say('ui.skill_read')}</summary>
        <pre className="font-mono text-sm whitespace-pre-wrap break-words bg-sunk rounded-[10px] p-3 max-h-96 overflow-y-auto" tabIndex={0}>{body}</pre>
        {files?.map((f) => <details key={f.name} className="mt-2"><summary className="min-h-11 inline-flex items-center cursor-pointer break-all">{f.name}</summary><pre className="font-mono text-sm whitespace-pre-wrap break-words bg-sunk rounded-[10px] p-3 max-h-96 overflow-y-auto" tabIndex={0}>{f.text}</pre></details>)}
      </details>
      {added ? <p role="status" className="text-good font-medium">✓ {say('ui.added')}</p> : <form className="grid gap-3 mt-2" onSubmit={async (e) => {
        e.preventDefault()
        if (await act(() => api('POST', '/skills', { name, about, body, files: files ?? [], use, needs, source, everyone: who.everyone, agents: who.everyone ? [] : who.agents }))) setAdded(true)
      }}>
        <Labelled label={say('ui.name')}>{(p) => <input {...p} className="field" required maxLength={40} value={name} onChange={(e) => setName(plain(e.target.value))} />}</Labelled>
        <Who agents={agents} {...{ everyone: who.everyone, chosen: who.agents }} set={(everyone, agents) => setWho({ everyone, agents })} />
        {problem}
        <button className="btn btn-main justify-self-start" disabled={busy}>{say('ui.add')}</button>
      </form>}
    </li>
  )
}

function Import({ agents, load, done }: { agents: Agent[]; load: () => void; done: () => void }) {
  const [address, setAddress] = useState('')
  const [text, setText] = useState('')
  const [got, setGot] = useState<{ found: Found[]; source: string; n: number }>()
  const { act, busy, problem } = useAct()
  const pick = useRef<HTMLInputElement>(null)
  const look = (body: unknown) => act(async () => setGot({ ...(await api<{ found: Found[]; source: string }>('POST', '/skills/look', body)), n: Date.now() }))
  return (
    <div className="grid gap-5">
      <p className="text-soft">{say('ui.import_help')}</p>
      <div><input ref={pick} type="file" hidden accept=".md,.txt,.zip,.skill,.yaml,.yml" aria-label={say('ui.import_file')} onChange={(e) => { const f = e.target.files?.[0]; if (f) void look(f); e.target.value = '' }} />
        <button type="button" className="btn" disabled={busy} onClick={() => pick.current!.click()}>{say('ui.import_file')}</button></div>
      <form className="flex flex-wrap items-end gap-2" onSubmit={(e) => { e.preventDefault(); void look({ address }) }}>
        <div className="flex-1 min-w-52"><Labelled label={say('ui.import_address')}>{(p) => <input {...p} className="field" required inputMode="url" placeholder="https://github.com/…" value={address} onChange={(e) => setAddress(e.target.value)} />}</Labelled></div>
        <button className="btn" disabled={busy}>{say('ui.import_look')}</button></form>
      <details><summary className="link min-h-11 inline-flex items-center cursor-pointer">{say('ui.import_paste')}</summary>
        <form className="grid gap-2" onSubmit={(e) => { e.preventDefault(); void look({ text }) }}>
          <Labelled label={say('ui.import_text')}>{(p) => <textarea {...p} className="field min-h-32 font-mono" required value={text} onChange={(e) => setText(e.target.value)} />}</Labelled>
          <button className="btn justify-self-start" disabled={busy}>{say('ui.import_look')}</button></form></details>
      {busy && <Loading />}{problem}
      {got && <div role="status"><h2 className="mb-1">{say('ui.import_found', { n: got.found.length })}</h2><p className="text-soft mb-3">{say('ui.import_careful')}</p></div>}
      {got && <ul className="grid gap-3" key={got.n}>{got.found.map((f, i) => <Look key={i} found={f} agents={agents} source={got.source} done={load} />)}</ul>}
      <button type="button" className="btn justify-self-start" onClick={done}>{say('ui.close')}</button>
    </div>
  )
}

function Ready({ had, agents, load, done }: { had: Skill[]; agents: Agent[]; load: () => void; done: () => void }) {
  const { data, error } = useLoad<Found[]>('/skills/ready')
  const left = data?.filter((f) => !had.some((k) => k.mine && k.name === f.name))
  const [first, setFirst] = useState<Found[]>()
  if (left && !first) setFirst(left) // one that was just added stays, with its tick
  return <div className="grid gap-4">{error && <Problem error={error} />}{!data && !error && <Loading />}
    {first && (first.length ? <ul className="grid gap-3">{first.map((f) => <Look key={f.name} found={f} agents={agents} source="" done={load} />)}</ul> : <p>{say('ui.ready_all')}</p>)}
    <button type="button" className="btn justify-self-start" onClick={done}>{say('ui.close')}</button></div>
}

function Card({ k, agents, session, load }: { k: Skill; agents: Agent[]; session: Session; load: () => void }) {
  const [edit, setEdit] = useState(false)
  const [read, setRead] = useState(false)
  const [who, setWho] = useState(false)
  const whole = useLoad<Skill & { body: string; files?: File[] }>(edit || read ? `/skills/${k.id}` : null)
  const { act, busy, problem } = useAct(load)
  const change = (x: object) => act(() => api('PATCH', `/skills/${k.id}`, x))
  const plugin = k.source?.startsWith('plugin:')
  const mine = k.mine && !plugin && session.person.role !== 'viewer'
  const used = k.choices?.[''] !== false
  const having = agents.filter((a) => allows(k, a.id))
  if (edit) return <li className="card p-4 sm:p-6">{whole.error && <Problem error={whole.error} />}{whole.data ? <Editor old={whole.data} agents={agents} session={session} done={() => { setEdit(false); load() }} /> : <Loading />}</li>
  return (
    <li className="card p-4 sm:p-5">
      <div className="flex justify-between gap-4">
        <h3 className="font-semibold text-lg break-words min-w-0">{k.name}</h3>
        {k.state !== 'suggested' && (mine ? <Switch name={k.name} on={k.state === 'on'} disabled={busy} set={(on) => change({ state: on ? 'on' : 'off' })} />
          : <Switch name={k.name} on={used} disabled={busy} set={(on) => act(() => api('POST', `/skills/${k.id}/choose`, { agent: '', allowed: on ? null : false }))} />)}
      </div>
      <p className="break-words">{k.about}</p>
      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 my-3">
        {k.state !== 'suggested' && <><dt className="text-soft">{say('ui.skill_had')}</dt><dd className="break-words">{k.state === 'off' || !having.length ? say('ui.skill_nobody') : having.length === agents.length ? say('ui.every_agent') : having.map((a) => a.name).join(', ')}</dd></>}
        <dt className="text-soft">{say('ui.skill_when')}</dt><dd>{k.use === 'auto' ? say('ui.skill_auto') : `${say('ui.skill_asked')}: /${k.name}`}</dd>
        <dt className="text-soft">{say('ui.skill_from')}</dt><dd className="break-all">{plugin ? say('ui.from_plugin') + ' ' + k.source!.slice(7) : !k.mine ? say('ui.not_mine') : k.source || sayName('origin', k.origin)}{k.shared && k.mine && ` · ${say('ui.shared_short')}`} · {when(k.updated_at)}</dd>
      </dl>
      {problem}
      <div className="flex flex-wrap gap-2">
        {k.state === 'suggested' ? <><button className="btn btn-main" disabled={busy} onClick={() => change({ state: 'on' })}>{say('ui.skill_accept')}</button></>
          : <button className="btn" onClick={() => setWho(true)}>{say('ui.skill_who')}</button>}
        <button className="btn" onClick={() => setRead(true)}>{say('ui.skill_read')}</button>
        {mine && <button className="btn" onClick={() => setEdit(true)}>{say('ui.change')}</button>}
        {mine && k.state !== 'suggested' && <button className="btn btn-quiet" disabled={busy} onClick={() => act(() => api('POST', `/skills/${k.id}/undo`))}>{say('ui.earlier_version')}</button>}
        <a className="btn btn-quiet" href={`/api/v1/skills/${k.id}/file`} download>{say('ui.download')}</a>
        {k.source_task_id && <Go to={`/task/${k.source_task_id}`} className="btn btn-quiet">{say('ui.where_from')}</Go>}
        {mine && <Sure quiet label={say('ui.remove')} title={say('ui.remove_title', { name: k.name })} help={say('ui.skill_remove_help')} yes={() => act(() => api('DELETE', `/skills/${k.id}`))} />}
      </div>
      <Modal open={read} close={() => setRead(false)} wide title={k.name} help={k.about}>
        {whole.error && <Problem error={whole.error} />}{!whole.data ? <Loading /> : <>
          <p className="text-sm text-soft mb-2">{say('ui.skill_size', { n: count(Math.ceil(k.size / 4)) })}</p>
          <pre className="font-mono text-sm whitespace-pre-wrap break-words bg-sunk rounded-[10px] p-3">{whole.data.body}</pre>
          {whole.data.files?.map((f) => <section key={f.name} className="mt-4"><h3 className="font-semibold break-all">{f.name}</h3><pre className="font-mono text-sm whitespace-pre-wrap break-words bg-sunk rounded-[10px] p-3">{f.text}</pre></section>)}</>}
      </Modal>
      <Modal open={who} close={() => setWho(false)} title={say('ui.skill_who')} help={k.name}>
        {problem}
        {mine && <Tick label={say('ui.skill_everyone')} help={say('ui.skill_everyone_help')} on={k.everyone} disabled={busy} set={(everyone) => change({ everyone })} />}
        {agents.map((a) => <Tick key={a.id} label={a.name} help={a.about} on={allows(k, a.id)} disabled={busy || !used} set={(allowed) => act(() => api('POST', `/skills/${k.id}/choose`, { agent: a.id, allowed }))} />)}
      </Modal>
    </li>
  )
}

export function SkillsPage({ session }: { session: Session }) {
  const { data, error, load } = useLoad<Skill[]>('/skills', ['skills.changed'])
  const agents = useLoad<Agent[]>('/agents', ['agents.changed'])
  const [doing, setDoing] = useState<'' | 'write' | 'import' | 'ready'>('')
  const done = () => { setDoing(''); void load() }
  const all = agents.data ?? []
  const cards = (l: Skill[]) => <ul className="grid gap-3">{l.map((k) => <Card key={k.id} k={k} agents={all} session={session} load={load} />)}</ul>
  const wait = data?.filter((k) => k.state === 'suggested') ?? []
  const rest = data?.filter((k) => k.state !== 'suggested') ?? []
  return (
    <Page title={say('ui.skills')}>
      <Tabs label={say('ui.agents')} list={agentTabs()} />
      <p className="text-soft mb-4">{say('ui.skills_help')}</p>
      {error && <Problem error={error} retry={load} />}
      {!data && !error && <Loading />}
      {data && <>
        {session.person.role !== 'viewer' && (doing === '' ? <div className="flex flex-wrap gap-2 mb-8">
          <button className="btn btn-main" onClick={() => setDoing('ready')}>{say('ui.skill_ready')}</button>
          <button className="btn" onClick={() => setDoing('import')}>{say('ui.skill_import')}</button>
          <button className="btn" onClick={() => setDoing('write')}>{say('ui.skill_write')}</button></div>
          : <section className="card p-4 sm:p-6 mb-8"><h2 className="mb-3">{say(`ui.skill_${doing}`)}</h2>
            {doing === 'write' ? <Editor agents={all} session={session} done={done} /> : doing === 'import' ? <Import agents={all} load={load} done={done} /> : <Ready had={data} agents={all} load={load} done={done} />}</section>)}
        {wait.length > 0 && <section className="mb-8"><h2 className="mb-1">{say('ui.skills_suggested')}</h2><p className="text-soft mb-3">{say('ui.skills_suggested_help')}</p>{cards(wait)}</section>}
        {rest.length ? cards(rest) : !wait.length && !doing && <Empty title={say('ui.skills_none')} help={say('ui.skills_none_help')} />}
      </>}
    </Page>
  )
}
