import { useEffect, useState } from 'react'
import { Zone } from './agents'
import { api, Failure, setToken, useLoad, type Person, type Session } from './api'
import { Copy, Empty, Go, Labelled, Loading, Modal, Page, Problem, Sure, Tabs, Tick, useAct } from './parts'
import { money, say, sayName, size, when, type Key } from './text'

type Value = string | number | boolean | string[]
type Field = { path: string; kind: string; choices?: string[]; min?: number; max?: number; group: string; title: string; help: string; value: Value; source: string; empty?: boolean }
type All = { version: string; fields: Field[]; instructions: string; models: string[]; folder: string; can_undo: boolean }
const names: Record<string, string> = { en: 'English', hi: 'हिन्दी' }

/** A key goes straight to the secure store. It is never shown again. */
export function KeyField({ path, title, help, has, disabled, done }: { path: string; title: string; help: string; has: boolean; disabled?: boolean; done: () => void }) {
  const [key, setKey] = useState('')
  const { act, busy, problem } = useAct(() => { setKey(''); done() })
  const save = (k: string) => act(() => api('POST', '/keys', { setting: path, key: k }))
  return (
    <div>
      <Labelled label={title} help={`${has ? say('ui.key_is_set') + ' ' : ''}${help} ${say('ui.key_help')}`}>{(p) => (
        <div className="flex gap-2"><input {...p} className="field font-mono" type="password" autoComplete="off" disabled={disabled} value={key} onChange={(e) => setKey(e.target.value)} onKeyDown={(e) => { if (e.key === 'Enter') { e.preventDefault(); if (key) void save(key) } }} />
          <button type="button" className="btn whitespace-nowrap" disabled={!key || busy} onClick={() => save(key)}>{say('ui.save_key')}</button>
          {has && <button type="button" className="btn btn-quiet" disabled={busy} onClick={() => save('')}>{say('ui.remove')}</button>}</div>)}</Labelled>
      {problem}
    </div>
  )
}

function Fields({ session }: { session: Session }) {
  const { data, error, load } = useLoad<All>('/settings')
  const [edits, setEdits] = useState<Record<string, Value>>({})
  const [text, setText] = useState<string>()
  const [problem, setProblem] = useState<Failure>()
  const [news, setNews] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => { if (news) { const t = setTimeout(() => setNews(''), 5000); return () => clearTimeout(t) } }, [news])
  if (error) return <Problem error={error} retry={load} />
  if (!data) return <Loading />
  const same = (a: Value, b: Value) => String(a) === String(b)
  const changed = Object.entries(edits).filter(([p, v]) => !same(data.fields.find((f) => f.path === p)!.value ?? '', v))
  const dirty = changed.length > 0 || (text !== undefined && text !== data.instructions)

  const run = async (fn: () => Promise<unknown>, done: Key) => {
    setBusy(true); setProblem(undefined)
    try { await fn(); setEdits({}); setText(undefined); await load(); setNews(say(done)) } catch (e) {
      setProblem(e as Failure)
      if ((e as Failure).code === 'settings_changed') await load()
    } finally { setBusy(false) }
  }
  const save = () => run(() => api('PATCH', '/settings', {
    version: data.version, instructions: text,
    set: Object.fromEntries(changed.map(([p, v]) => { const f = data.fields.find((x) => x.path === p)!; return [p, f.kind === 'whole' || f.kind === 'money' ? Number(v) : f.kind === 'list' ? (v as string[]).map((x) => x.trim()).filter(Boolean) : v] })),
  }), 'ui.saved')

  const field = (f: Field) => {
    const v = edits[f.path] ?? f.value ?? ''
    const set = (x: Value) => setEdits({ ...edits, [f.path]: x })
    const fixed = f.source === 'environment'
    const help = fixed ? say('ui.from_environment', { name: 'CAIRN_' + f.path.toUpperCase().replaceAll('.', '_') }) : f.help
    if (f.kind === 'key') return <KeyField key={f.path} path={f.path} title={f.title} help={help} has={!!f.value} disabled={fixed} done={load} />
    if (f.kind === 'switch') return <Tick key={f.path} label={f.title} help={help} on={v === true} set={set} disabled={fixed} />
    return <Labelled key={f.path} label={f.title} help={help}>{(p) => {
      const c = { ...p, disabled: fixed, className: 'field', value: String(v), onChange: (e: { target: { value: string } }) => set(e.target.value) }
      if (f.kind === 'choice' || f.kind === 'model') return <select {...c}>{f.kind === 'model' && <option value="">{say('ui.none_chosen')}</option>}{(f.choices ?? data.models).map((x) => <option key={x} value={x}>{names[x] ?? (f.path.endsWith('thinking') ? say(`think.${x}` as Key) : x)}</option>)}</select>
      if (f.kind === 'whole' || f.kind === 'money') return <input {...c} className="field max-w-44 tabular-nums" type="number" required min={f.min ?? 0} max={f.max} step={f.kind === 'whole' ? 1 : 'any'} />
      if (f.kind === 'list') return <textarea {...c} className="field min-h-24" value={(v as string[]).join?.('\n') ?? ''} onChange={(e) => set(e.target.value.split('\n'))} />
      if (f.kind === 'clock') return <input {...c} className="field max-w-44" type="time" />
      if (f.kind === 'zone') return <Zone {...p} disabled={fixed} value={String(v)} set={set} />
      return <input {...c} type={f.kind === 'url' ? 'url' : 'text'} required={!f.empty} maxLength={f.max || undefined} />
    }}</Labelled>
  }
  const groups = [...new Set(data.fields.map((f) => f.group))]
  return (
    <form noValidate onSubmit={(e) => { e.preventDefault(); void save() }}>
      {groups.map((g, i) => (
        <details key={g} open={i < 2} className="card mb-3">
          <summary className="p-4 font-semibold text-lg cursor-pointer min-h-11">{say(`ui.group_${g}` as Key)}</summary>
          <div className="grid gap-5 p-4 pt-0">
            {data.fields.filter((f) => f.group === g).map(field)}
            {g === 'general' && <Labelled label={say('ui.instructions')} help={say('ui.instructions_help')}>{(p) => <textarea {...p} className="field min-h-36" value={text ?? data.instructions} onChange={(e) => setText(e.target.value)} />}</Labelled>}
            {g === 'telegram' && <Go to="/connections/phone" className="link">{say('ui.link_phone')}</Go>}
          </div>
        </details>
      ))}
      {problem && <div className="mb-4"><Problem error={problem} /></div>}
      <div className="sticky bottom-0 bg-page py-3 flex flex-wrap items-center gap-2 border-t border-line">
        <button className="btn btn-main" disabled={!dirty || busy}>{say('ui.save')}</button>
        {data.can_undo && !dirty && <button type="button" className="btn" disabled={busy} onClick={() => run(() => api('POST', '/settings/undo'), 'ui.undone')}>{say('ui.undo_last')}</button>}
        {dirty && <button type="button" className="btn" onClick={() => { setEdits({}); setText(undefined); setProblem(undefined) }}>{say('ui.cancel')}</button>}
        <span role="status" className="text-good font-medium">{news && '✓ ' + news}</span>
      </div>
      <p className="mt-6 text-sm text-soft break-all">{say('ui.settings_folder', { path: data.folder })} · Cairn {session.version}</p>
    </form>
  )
}

// ---- People ----

type Member = Person & { spent: number; joined: boolean }
function People({ session }: { session: Session }) {
  const { data, error, load } = useLoad<Member[]>('/people')
  const [name, setName] = useState('')
  const [role, setRole] = useState('member')
  const [link, setLink] = useState('')
  const { act, busy, problem } = useAct(load)
  const owner = session.person.role === 'owner'
  const invite = (id: string) => act(async () => setLink((await api<{ link: string }>('POST', `/people/${id}/invite`)).link))
  const roles = owner ? ['admin', 'member', 'viewer'] : ['member', 'viewer']
  if (error) return <Problem error={error} retry={load} />
  if (!data) return <Loading />
  return <>
    <p className="text-soft mb-4">{say('ui.people_help')}</p>
    {problem}
    <ul className="grid gap-3 mb-8">{data.map((p) => (
      <li key={p.id} className="card p-4">
        <p className="font-semibold text-lg break-words">{p.name}</p>
        <p className="text-soft mb-2">{sayName('role', p.role)} · {say('ui.spent_person', { amount: money(p.spent) })}{!p.joined && ` · ${say('ui.not_joined')}`}</p>
        {p.role !== 'owner' && (owner || p.role !== 'admin') && <div className="flex flex-wrap items-end gap-3">
          <Labelled label={say('ui.role')}>{(x) => <select {...x} className="field" disabled={busy} value={p.role} onChange={(e) => act(() => api('PATCH', `/people/${p.id}`, { role: e.target.value }))}>{[...new Set([...roles, p.role])].map((r) => <option key={r} value={r}>{sayName('role', r)}</option>)}</select>}</Labelled>
          <Labelled label={say('ui.person_limit')}>{(x) => <input {...x} key={String(p.month_limit)} className="field max-w-36" type="number" min="0" step="any" placeholder={say('ui.no_limit')} defaultValue={p.month_limit === null ? '' : p.month_limit / 1e6}
            onBlur={(e) => { const v = e.target.value === '' ? -1 : Number(e.target.value); if (v !== (p.month_limit === null ? -1 : p.month_limit / 1e6)) void act(() => api('PATCH', `/people/${p.id}`, { month_limit: v })) }} />}</Labelled>
          {(owner || !p.joined) && <button className="btn" disabled={busy} onClick={() => invite(p.id)}>{say('ui.invite')}</button>}
          <Sure quiet label={say('ui.remove')} title={say('ui.remove_title', { name: p.name })} help={say('ui.person_remove_help')} yes={() => act(() => api('DELETE', `/people/${p.id}`))} />
        </div>}
      </li>))}</ul>
    <form className="card p-4 flex flex-wrap items-end gap-3" onSubmit={(e) => { e.preventDefault(); void act(async () => { const p = await api<Person>('POST', '/people', { name, role }); setName(''); setLink((await api<{ link: string }>('POST', `/people/${p.id}/invite`)).link) }) }}>
      <h2 className="w-full">{say('ui.add_person')}</h2>
      <Labelled label={say('ui.name')}>{(p) => <input {...p} className="field" required maxLength={60} value={name} onChange={(e) => setName(e.target.value)} />}</Labelled>
      <Labelled label={say('ui.role')}>{(p) => <select {...p} className="field" value={role} onChange={(e) => setRole(e.target.value)}>{roles.map((r) => <option key={r} value={r}>{sayName('role', r)}</option>)}</select>}</Labelled>
      <button className="btn btn-main" disabled={busy}>{say('ui.add')}</button>
      <ul className="w-full text-sm text-soft">{roles.map((r) => <li key={r}><strong>{sayName('role', r)}:</strong> {say(`role.${r}.help` as Key)}</li>)}</ul>
    </form>
    <Modal open={!!link} close={() => setLink('')} title={say('ui.invite')} help={say('ui.invite_help')}><p className="font-mono text-sm break-all bg-sunk rounded-[10px] p-3 mb-4">{link}</p><Copy text={link} /></Modal>
  </>
}

// ---- Folders ----

type Shared = { id: string; path: string; can_change: boolean }
type Inside = { path: string; parent: string; inside: string[]; separator: string }
export function Chooser({ people, done }: { people: Person[]; done: (path: string) => void }) {
  const [at, setAt] = useState<Inside>()
  const [change, setChange] = useState(false)
  const [person, setPerson] = useState('')
  const { act, busy, problem } = useAct()
  const open = (path: string) => act(async () => setAt(await api<Inside>('POST', '/folders/look', { path })))
  useEffect(() => { void open('') }, [])
  if (!at) return problem ?? <Loading />
  return (
    <div className="grid gap-4">
      <p className="font-mono text-sm break-all">{at.path}</p>
      <ul className="border border-line rounded-[10px] max-h-64 overflow-y-auto divide-y divide-line">
        {at.parent !== at.path && <li><button className="w-full text-start px-3 min-h-11 hover:bg-sunk" onClick={() => open(at.parent)}>↑ {say('ui.folder_up')}</button></li>}
        {at.inside.map((d) => <li key={d}><button className="w-full text-start px-3 min-h-11 hover:bg-sunk break-all" disabled={busy} onClick={() => open(at.path.endsWith(at.separator) ? at.path + d : at.path + at.separator + d)}>{d}</button></li>)}
      </ul>
      <Tick label={say('ui.may_change')} help={say('ui.may_change_help')} on={change} set={setChange} />
      {people.length > 1 && <Labelled label={say('ui.for_person')}>{(p) => <select {...p} className="field" value={person} onChange={(e) => setPerson(e.target.value)}>{people.map((x) => <option key={x.id} value={x.role === 'owner' ? '' : x.id}>{x.name}</option>)}</select>}</Labelled>}
      {problem}
      <button className="btn btn-main justify-self-start" disabled={busy} onClick={async () => { if (await act(() => api('POST', '/folders', { path: at.path, can_change: change, person }))) done(at.path) }}>{say('ui.share_this')}</button>
    </div>
  )
}
function Folders({ session }: { session: Session }) {
  const { data, error, load } = useLoad<Shared[]>('/folders')
  const owner = session.person.role === 'owner'
  const people = useLoad<Person[]>(owner ? '/people' : null)
  const [adding, setAdding] = useState(false)
  const { act, problem } = useAct(load)
  const add = <button className="btn btn-main" onClick={() => setAdding(true)}>{say('ui.share_folder')}</button>
  return <>
    <p className="text-soft mb-4">{say('ui.folders_help')}</p>
    {error && <Problem error={error} retry={load} />}{problem}{!data && !error && <Loading />}
    {data && (data.length ? <><ul className="card divide-y divide-line mb-4">{data.map((f) => <li key={f.id} className="p-4 flex flex-wrap items-center justify-between gap-3"><span className="min-w-0"><span className="block font-mono text-sm break-all">{f.path}</span><span className="text-soft">{f.can_change ? say('ui.may_change') : say('ui.only_read')}</span></span>
      <button className="btn" onClick={() => act(() => api('DELETE', `/folders/${f.id}`))}>{say('ui.stop_sharing')}</button></li>)}</ul>{owner && add}</> : <Empty title={say('ui.no_folders')} help={owner ? say('ui.no_folders_help') : say('ui.ask_owner_folder')}>{owner && add}</Empty>)}
    <Modal open={adding} close={() => setAdding(false)} title={say('ui.share_folder')}><Chooser people={people.data ?? []} done={() => { setAdding(false); void load() }} /></Modal>
  </>
}

// ---- Backups, history, updates, other programs ----

type Backups = { list: { name: string; size: number; made_at: number }[] | null; folder: string; used: number; database: string }
function Data() {
  const { data, error, load } = useLoad<Backups>('/backups')
  const [checked, setChecked] = useState('')
  const { act, busy, problem } = useAct(load)
  const back = (fn: () => Promise<{ link: string }>) => act(async () => { const { link } = await fn(); location.href = link; location.reload() })
  if (error) return <Problem error={error} retry={load} />
  if (!data) return <Loading />
  return <>
    <h2 className="mb-1">{say('ui.backups')}</h2>
    <p className="text-soft mb-1">{say('ui.backups_help')}</p>
    <p className="text-sm text-soft break-all mb-4">{data.folder} · {data.database} · {size(data.used)}</p>
    {problem}
    <div className="flex flex-wrap gap-2 mb-4">
      <button className="btn btn-main" disabled={busy} onClick={() => act(() => api('POST', '/backups'))}>{busy ? say('ui.please_wait') : say('ui.backup_now')}</button>
      <label className="btn cursor-pointer has-focus-visible:outline-3 outline-mark">{say('ui.import')}<input type="file" accept=".zip,.cairn" className="sr-only" disabled={busy} onChange={(e) => { const f = e.target.files?.[0]; if (f && confirm(say('ui.restore_help'))) void back(() => api('POST', '/import', f)); e.target.value = '' }} /></label>
    </div>
    {data.list?.length ? <ul className="card divide-y divide-line">{data.list.map((b) => <li key={b.name} className="p-4 flex flex-wrap items-center justify-between gap-3"><span><span className="block font-medium">{when(b.made_at)}</span><span className="text-soft">{size(b.size)}</span></span>
      <span className="flex flex-wrap gap-2"><a className="btn" href={`/api/v1/backups/${b.name}`} download>{say('ui.download')}</a><Sure label={say('ui.restore')} title={say('ui.restore')} help={say('ui.restore_help')} disabled={busy} yes={() => back(() => api('POST', `/backups/${b.name}/restore`))} /></span></li>)}</ul> : <p className="text-soft">{say('health.backup_none')} {say('health.backup_none.fix')}</p>}
    <h2 className="mt-10 mb-1">{say('ui.whole_history')}</h2>
    <p className="text-soft mb-3">{say('ui.whole_history_help')}</p>
    <div className="flex flex-wrap items-center gap-2"><a className="btn" href="/api/v1/history" download>{say('ui.download')}</a>
      <button className="btn" disabled={busy} onClick={() => act(async () => { const r = await api<{ ok: boolean; line: number }>('GET', '/history/check'); setChecked(r.ok ? '✓ ' + say('ui.history_ok') : say('health.history_changed', { line: r.line })) })}>{say('ui.history_check')}</button>
      <span role="status">{checked}</span></div>
  </>
}

type Update = { current: string; version?: string; notes?: string; state: string }
function Program({ session }: { session: Session }) {
  const owner = session.person.role === 'owner'
  const computer = useLoad<{ start: boolean; system: string }>(owner ? '/computer' : null)
  const [update, setUpdate] = useState<Update>()
  const [name, setName] = useState('')
  const [key, setKey] = useState('')
  const { act, busy, problem } = useAct()
  return <>
    {problem}
    {owner && <section className="mb-10"><h2 className="mb-2">{say('ui.this_computer')}</h2>
      {computer.data && <Tick label={say('ui.start_with')} on={computer.data.start} set={(start) => act(async () => { await api('POST', '/computer', { start }); await computer.load() })} />}
      <p className="mt-3 mb-2">Cairn {session.version}</p>
      {update && <p role="status" className="mb-2">{update.version ? say('ui.update_ready', { version: update.version }) : update.state === 'update_none' ? say('ui.update_none') : say('ui.update_off')}{update.notes && <span className="block text-soft whitespace-pre-wrap">{update.notes}</span>}</p>}
      {update?.version ? <button className="btn btn-main" disabled={busy} onClick={() => act(async () => { await api('POST', '/updates'); setTimeout(() => location.reload(), 6000) })}>{say('ui.update_install')}</button>
        : <button className="btn" disabled={busy} onClick={() => act(async () => setUpdate(await api<Update>('GET', '/updates')))}>{say('ui.update_look')}</button>}
    </section>}
    <section><h2 className="mb-1">{say('ui.access_keys')}</h2><p className="text-soft mb-3">{say('ui.access_keys_help', { address: location.origin + '/api/v1' })}</p>
      <form className="flex flex-wrap items-end gap-3" onSubmit={(e) => { e.preventDefault(); void act(async () => { setKey((await api<{ key: string }>('POST', '/access-keys', { name })).key); setName('') }) }}>
        <Labelled label={say('ui.key_for')}>{(p) => <input {...p} className="field" required maxLength={60} value={name} onChange={(e) => setName(e.target.value)} />}</Labelled><button className="btn" disabled={busy}>{say('ui.make_key')}</button></form>
      <p className="mt-3 flex flex-wrap gap-x-5"><Go to="/you" className="link min-h-11 inline-flex items-center">{say('ui.see_keys')}</Go><a className="link min-h-11 inline-flex items-center" href="/api/v1/openapi.json" target="_blank" rel="noreferrer">{say('ui.api_description')}</a></p>
    </section>
    <Modal open={!!key} close={() => setKey('')} title={say('ui.make_key')} help={say('ui.key_once')}><p className="font-mono text-sm break-all bg-sunk rounded-[10px] p-3 mb-4">{key}</p><Copy text={key} /></Modal>
  </>
}

export function SettingsPage({ session, tab }: { session: Session; tab?: string }) {
  const [problem, setProblem] = useState<Failure>()
  const owner = session.person.role === 'owner'
  const admin = owner || session.person.role === 'admin'
  const tabs: [string, string][] = [...(admin ? [['/settings', say('ui.how_it_works')], ['/settings/people', say('ui.people')]] as [string, string][] : []), ['/settings/folders', say('ui.folders')], ...(owner ? [['/settings/data', say('ui.data')]] as [string, string][] : []), ['/settings/program', say('ui.program')]]
  const at = tab ?? (admin ? '' : 'folders')
  return (
    <Page title={say('ui.settings')} action={<button className="btn" onClick={() => api('DELETE', '/session').then(() => { setToken(''); location.href = '/' }, setProblem)}>{say('ui.sign_out')}</button>}>
      <Tabs label={say('ui.settings')} list={tabs} />
      {problem && <Problem error={problem} />}
      {at === 'people' ? <People session={session} /> : at === 'folders' ? <Folders session={session} /> : at === 'data' ? <Data /> : at === 'program' ? <Program session={session} /> : <Fields session={session} />}
    </Page>
  )
}
