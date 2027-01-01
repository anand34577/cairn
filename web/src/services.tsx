import { useState } from 'react'
import { api, useLoad, type Check, type Session } from './api'
import { ModelsPage } from './models'
import { Empty, Go, Labelled, Loading, Modal, Page, Problem, Sure, Tabs, Tick, useAct } from './parts'
import { KeyField } from './settings'
import { say, sayCode, sayName, type Key } from './text'

type Ability = { name: string; about: string; schema: unknown; hash: string; kind: 'look' | 'undoable' | 'careful' | 'never'; check_with: string; enabled: boolean; changed: boolean }
type Service = { id: string; name: string; kind: 'address' | 'program'; address: string; program: string[] | null; variables: Record<string, string> | null; sign_in: 'none' | 'key' | 'oauth'; source: string; enabled: boolean; problem: string; has_key: boolean; abilities: Ability[] }
type Known = { name: string; title: string; about: string; address?: string; program?: string[]; sign_in: string; variables?: string[]; website: string }
type New = { name: string; kind: 'address' | 'program'; address: string; program: string; sign_in: string; key: string; variables: string }

/** Every ability is looked at before it can be used. */
function Review({ s, done }: { s: Service; done: () => void }) {
  const [list, setList] = useState(() => s.abilities.map((a) => ({ ...a, enabled: a.enabled && !a.changed })))
  const { act, busy, problem } = useAct(done)
  const set = (i: number, x: Partial<Ability>) => setList(list.map((a, j) => (j === i ? { ...a, ...x } : a)))
  const looks = list.filter((a) => a.kind === 'look' && a.enabled)
  return (
    <form onSubmit={(e) => { e.preventDefault(); void act(() => api('POST', `/connections/${s.id}/abilities`, list.map((a) => ({ name: a.name, hash: a.hash, kind: a.kind, check_with: a.check_with, enabled: a.enabled })))) }}>
      <p className="text-soft mb-3">{say('ui.review_help')}</p>
      <div className="flex gap-2 mb-3"><button type="button" className="btn" onClick={() => setList(list.map((a) => ({ ...a, enabled: true })))}>{say('ui.all_on')}</button><button type="button" className="btn" onClick={() => setList(list.map((a) => ({ ...a, enabled: false })))}>{say('ui.all_off')}</button></div>
      <ul className="divide-y divide-line border-y border-line">{list.map((a, i) => (
        <li key={a.name} className="py-3">
          <Tick label={a.name} help={a.about.slice(0, 400)} on={a.enabled} set={(enabled) => set(i, { enabled })} />
          {a.changed && <p className="text-warn font-medium ps-8">{say('ui.ability_changed')}</p>}
          <div className="ps-8 flex flex-wrap gap-4 mt-1">
            <Labelled label={say('ui.what_it_does')}>{(p) => <select {...p} className="field" value={a.kind === 'undoable' ? 'careful' : a.kind} onChange={(e) => set(i, { kind: e.target.value as Ability['kind'] })}><option value="look">{say('ui.kind_look')}</option><option value="careful">{say('ui.kind_careful')}</option><option value="never">{say('ui.kind_never')}</option></select>}</Labelled>
            {a.kind === 'careful' && looks.length > 0 && <Labelled label={say('ui.check_with')}>{(p) => <select {...p} className="field" value={a.check_with} onChange={(e) => set(i, { check_with: e.target.value })}><option value="">{say('ui.no_check')}</option>{looks.map((l) => <option key={l.name}>{l.name}</option>)}</select>}</Labelled>}
          </div>
        </li>))}</ul>
      {problem}
      <div className="flex gap-2 mt-4"><button className="btn btn-main" disabled={busy}>{say('ui.save')}</button><button type="button" className="btn" onClick={done}>{say('ui.cancel')}</button></div>
    </form>
  )
}

function ServiceCard({ s, load }: { s: Service; load: () => void }) {
  const [review, setReview] = useState(false)
  const [key, setKey] = useState('')
  const { act, busy, problem } = useAct(load)
  const on = s.abilities.filter((a) => a.enabled && !a.changed).length
  const signIn = () => act(async () => { const { address } = await api<{ address: string }>('POST', `/connections/${s.id}/sign-in`); if (address) open(address, '_blank', 'noopener') })
  return (
    <li className="card p-4 sm:p-5">
      <h3 className="font-semibold text-lg break-words">{s.name}</h3>
      <p className="text-soft font-mono text-sm break-all">{s.kind === 'program' ? s.program?.join(' ') : s.address}</p>
      <p className="mt-1">{!s.enabled ? say('ui.switched_off') : s.problem ? <span className="text-bad font-medium">{sayCode('reason', s.problem)}</span> : s.abilities.length ? say('ui.abilities_on', { n: on, all: s.abilities.length }) : say('ui.not_tested')}{s.source && ` · ${say('ui.from_plugin')}`}</p>
      {s.abilities.some((a) => a.changed) && <p className="text-warn font-medium">{say('health.service_changed', { name: s.name })} {say('health.service_changed.fix')}</p>}
      {s.sign_in === 'key' && !s.has_key && <form className="flex items-end gap-2 mt-3" onSubmit={(e) => { e.preventDefault(); void act(() => api('PATCH', `/connections/${s.id}`, { key })) }}><Labelled label={say('ui.key')}>{(p) => <input {...p} type="password" autoComplete="off" className="field font-mono" value={key} onChange={(e) => setKey(e.target.value)} />}</Labelled><button className="btn" disabled={!key || busy}>{say('ui.save_key')}</button></form>}
      {problem}
      {!review && <div className="flex flex-wrap gap-2 mt-3">
        {s.sign_in === 'oauth' && <button className={`btn ${s.problem === 'sign_in' || !s.abilities.length ? 'btn-main' : ''}`} disabled={busy} onClick={signIn}>{say('ui.sign_in')}</button>}
        <button className="btn" disabled={busy} onClick={() => act(() => api('POST', `/connections/${s.id}/test`))}>{busy ? say('ui.please_wait') : say('ui.test_service')}</button>
        {s.abilities.length > 0 && <button className={`btn ${on ? '' : 'btn-main'}`} onClick={() => setReview(true)}>{say('ui.review')}</button>}
        <button className="btn" disabled={busy} onClick={() => act(() => api('PATCH', `/connections/${s.id}`, { enabled: !s.enabled }))}>{s.enabled ? say('ui.switch_off') : say('ui.switch_on')}</button>
        <Sure quiet label={say('ui.remove')} title={say('ui.remove_title', { name: s.name })} help={say('ui.remove_help')} yes={() => act(() => api('DELETE', `/connections/${s.id}`))} />
      </div>}
      {review && <div className="mt-4"><Review s={s} done={() => { setReview(false); load() }} /></div>}
    </li>
  )
}

const blank: New = { name: '', kind: 'address', address: '', program: '', sign_in: 'none', key: '', variables: '' }

/** One option on each line, so that spaces need no quotes. */
const lines = (s: string) => s.split('\n').map((x) => x.trim()).filter(Boolean)

function AddService({ start, owner, done }: { start: New; owner: boolean; done: () => void }) {
  const [f, setF] = useState(start)
  const { act, busy, problem } = useAct()
  const save = () => act(async () => {
    const variables = Object.fromEntries(lines(f.variables).map((l) => { const i = l.indexOf('='); return [l.slice(0, i), l.slice(i + 1)] }))
    const s = await api<Service>('POST', '/connections', { name: f.name, address: f.kind === 'address' ? f.address : '', program: f.kind === 'program' ? lines(f.program) : [], sign_in: f.kind === 'program' ? 'none' : f.sign_in, key: f.key, variables })
    if (s.sign_in !== 'oauth') await api('POST', `/connections/${s.id}/test`).catch(() => {}) // its card shows the problem
    done()
  })
  return (
    <form className="grid gap-4" onSubmit={(e) => { e.preventDefault(); void save() }}>
      <Labelled label={say('ui.name')} help={say('error.connection_name.next')}>{(p) => <input {...p} className="field" required value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} />}</Labelled>
      {owner && <Labelled label={say('ui.where_runs')}>{(p) => <select {...p} className="field" value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value as New['kind'] })}><option value="address">{say('ui.at_address')}</option><option value="program">{say('ui.as_program')}</option></select>}</Labelled>}
      {f.kind === 'address' ? <>
        <Labelled label={say('ui.address')}>{(p) => <input {...p} className="field" type="url" required value={f.address} onChange={(e) => setF({ ...f, address: e.target.value })} />}</Labelled>
        <Labelled label={say('ui.how_sign_in')}>{(p) => <select {...p} className="field" value={f.sign_in} onChange={(e) => setF({ ...f, sign_in: e.target.value })}><option value="none">{say('ui.sign_none')}</option><option value="oauth">{say('ui.sign_oauth')}</option><option value="key">{say('ui.sign_key')}</option></select>}</Labelled>
        {f.sign_in === 'key' && <Labelled label={say('ui.key')} help={say('ui.key_help')}>{(p) => <input {...p} className="field font-mono" type="password" autoComplete="off" required value={f.key} onChange={(e) => setF({ ...f, key: e.target.value })} />}</Labelled>}
      </> : <>
        <p className="border-s-4 border-warn ps-3">{say('ui.program_warning')}</p>
        <Labelled label={say('ui.program_lines')} help={say('ui.program_lines_help')}>{(p) => <textarea {...p} className="field font-mono min-h-28" required value={f.program} onChange={(e) => setF({ ...f, program: e.target.value })} />}</Labelled>
        <Labelled label={say('ui.variables')} help={say('ui.variables_help')}>{(p) => <textarea {...p} className="field font-mono" value={f.variables} onChange={(e) => setF({ ...f, variables: e.target.value })} />}</Labelled>
      </>}
      {problem}
      <button className="btn btn-main justify-self-start" disabled={busy}>{busy ? say('ui.please_wait') : say('ui.add')}</button>
    </form>
  )
}

function Services({ owner, viewer }: { owner: boolean; viewer: boolean }) {
  const { data, error, load } = useLoad<Service[]>('/connections', ['connections.changed'])
  const known = useLoad<Known[]>('/connections-known')
  const [adding, setAdding] = useState<New>()
  const [pasting, setPasting] = useState(false)
  const [text, setText] = useState('')
  const [found, setFound] = useState<{ name: string; address?: string; program?: string[]; variables?: Record<string, string>; sign_in: string; problem?: string }[]>()
  const { act, busy, problem } = useAct()
  const close = () => { setAdding(undefined); void load() }
  const rest = known.data?.filter((k) => (owner || !k.program) && !data?.some((s) => s.name === k.name)) ?? []
  return <>
    <p className="text-soft mb-4">{say('ui.services_help')}</p>
    {error && <Problem error={error} retry={load} />}{!data && !error && <Loading />}
    {data && <>
      {data.length > 0 ? <ul className="grid gap-3 mb-6">{data.map((s) => <ServiceCard key={s.id} s={s} load={load} />)}</ul> : <Empty title={say('ui.no_services')} help={say('ui.no_services_help')} />}
      {!viewer && <>
        <div className="flex flex-wrap gap-2 mb-8"><button className="btn btn-main" onClick={() => setAdding(blank)}>{say('ui.add_service')}</button><button className="btn" onClick={() => { setPasting(true); setFound(undefined) }}>{say('ui.paste')}</button></div>
        {rest.length > 0 && <section><h2 className="mb-2">{say('ui.recommended')}</h2><ul className="card divide-y divide-line">{rest.map((k) => <li key={k.name} className="p-4 flex flex-wrap items-center justify-between gap-3">
          <span className="min-w-0 flex-1 basis-60"><span className="block font-medium">{k.title}</span><span className="block text-soft">{say(k.about as Key)}</span><a className="link text-sm" href={k.website} target="_blank" rel="noopener noreferrer">{say('ui.about_service')}</a></span>
          <button className="btn" onClick={() => setAdding({ ...blank, name: k.name, kind: k.program ? 'program' : 'address', address: k.address ?? '', program: k.program?.join('\n') ?? '', sign_in: k.sign_in })}>{say('ui.add')}</button></li>)}</ul></section>}
      </>}
    </>}
    <Modal open={!!adding} close={() => setAdding(undefined)} title={say('ui.add_service')}>{adding && <AddService start={adding} owner={owner} done={close} />}</Modal>
    <Modal open={pasting} close={() => setPasting(false)} title={say('ui.paste')} help={say('ui.paste_help')}>
      {!found ? <form className="grid gap-3" onSubmit={(e) => { e.preventDefault(); void act(async () => setFound(await api('POST', '/connections/paste', { text }))) }}>
        <Labelled label={say('ui.paste_text')}>{(p) => <textarea {...p} className="field font-mono min-h-40" required value={text} onChange={(e) => setText(e.target.value)} />}</Labelled>{problem}<button className="btn btn-main justify-self-start" disabled={busy}>{say('ui.paste_read')}</button></form>
        : <ul className="divide-y divide-line">{found.map((x) => <li key={x.name} className="py-3 flex flex-wrap items-center justify-between gap-3"><span className="min-w-0"><span className="block font-medium">{x.name}</span><span className="block font-mono text-sm text-soft break-all">{x.program?.join(' ') ?? x.address}</span>{x.problem && <span className="text-bad">{x.problem === 'headers' ? say('ui.paste_headers') : sayCode('error', x.problem)}</span>}</span>
          {!x.problem && <button className="btn" onClick={() => { setPasting(false); setAdding({ ...blank, name: x.name, kind: x.program ? 'program' : 'address', address: x.address ?? '', program: x.program?.join('\n') ?? '', sign_in: x.sign_in, key: x.variables?.key && !x.program ? x.variables.key : '', variables: x.program ? Object.entries(x.variables ?? {}).map(([k, v]) => `${k}=${v}`).join('\n') : '' }) }}>{say('ui.add')}</button>}</li>)}</ul>}
    </Modal>
  </>
}

function Phone({ owner }: { owner: boolean }) {
  const health = useLoad<{ checks: Check[] }>('/health', ['health.changed', 'settings.changed'])
  const settings = useLoad<{ fields: { path: string; title: string; help: string; value: unknown }[] }>(owner ? '/settings' : null, ['settings.changed'])
  const [link, setLink] = useState<{ code: string; bot: string; address: string }>()
  const [mail, setMail] = useState({ address: '', word: '' })
  const [sent, setSent] = useState('')
  const { act, busy, problem } = useAct(health.load)
  const phone = health.data?.checks.find((c) => c.place === '/connections/phone')
  const key = settings.data?.fields.find((f) => f.path === 'telegram.key')
  const linked = phone?.state === 'ok'
  return <>
    <h2 className="mb-1">Telegram</h2>
    <p className="text-soft mb-4">{say('ui.phone_help')}</p>
    {phone && <p className="mb-4"><strong>{phone.say}</strong> {phone.fix}</p>}
    {key && <div className="mb-5"><KeyField path={key.path} title={key.title} help={key.help} has={!!key.value} done={settings.load} /></div>}
    {problem}
    <div className="flex flex-wrap gap-2 mb-3">
      <button className={`btn ${linked ? '' : 'btn-main'}`} disabled={busy} onClick={() => act(async () => setLink(await api('POST', '/links')))}>{say('ui.link_phone')}</button>
      {linked && <button className="btn" disabled={busy} onClick={() => act(async () => { await api('POST', '/links/test'); setSent(say('ui.test_sent')) })}>{say('ui.test_phone')}</button>}
      <Go to="/you" className="btn btn-quiet">{say('ui.devices')}</Go>
    </div>
    <p role="status" className="text-good font-medium">{sent}</p>
    {link && !linked && <div className="card p-4 mt-3"><p className="mb-2">{say('ui.link_steps', { bot: '@' + link.bot })}</p><p className="font-mono text-2xl tracking-widest mb-3 select-all">{link.code}</p><a className="link break-all" href={link.address} target="_blank" rel="noopener noreferrer">{link.address}</a></div>}
    <h2 className="mt-10 mb-1">{say('ui.email')}</h2>
    <p className="text-soft mb-4">{say('ui.email_help')} {owner && <Go to="/settings" className="link">{say('ui.email_setup')}</Go>}</p>
    <form className="grid sm:grid-cols-2 gap-4" onSubmit={(e) => { e.preventDefault(); void act(async () => { await api('POST', '/links/email', mail); setSent(say('ui.email_linked')) }) }}>
      <Labelled label={say('ui.email_from')}>{(p) => <input {...p} className="field" type="email" required value={mail.address} onChange={(e) => setMail({ ...mail, address: e.target.value })} />}</Labelled>
      <Labelled label={say('ui.email_word')} help={say('error.email_word.next')}>{(p) => <input {...p} className="field" required minLength={8} autoComplete="off" value={mail.word} onChange={(e) => setMail({ ...mail, word: e.target.value })} />}</Labelled>
      <button className="btn justify-self-start" disabled={busy}>{say('ui.email_allow')}</button>
    </form>
  </>
}

type Plugin = { id: string; name: string; version: string; hash: string; enabled: boolean; brings: { about: string; author?: string; website?: string; instructions?: string; agents?: { name: string; about: string; soul: string; work: string; abilities?: string[] }[]; recipes?: { name: string; ask: string }[]; connections?: { name: string; address?: string; program?: string[] }[] } }
function Plugins() {
  const { data, error, load } = useLoad<Plugin[]>('/plugins', ['agents.changed'])
  const { act, busy, problem } = useAct(load)
  const part = (title: string, lines: string[]) => lines.length > 0 && <section><h4 className="font-medium">{title}</h4><ul className="border-s-2 border-line ps-3">{lines.map((l, i) => <li key={i} className="whitespace-pre-wrap break-words">{l}</li>)}</ul></section>
  return <>
    <p className="text-soft mb-4">{say('ui.plugins_help')}</p>
    <label className="btn btn-main cursor-pointer mb-6 has-focus-visible:outline-3 outline-mark outline-offset-2">{say('ui.add_plugin')}<input type="file" accept=".yaml,.yml,.zip" className="sr-only" disabled={busy} onChange={(e) => { const f = e.target.files?.[0]; if (f) void act(() => api('POST', '/plugins', f)); e.target.value = '' }} /></label>
    {problem}{error && <Problem error={error} retry={load} />}{!data && !error && <Loading />}
    {data && (data.length ? <ul className="grid gap-3">{data.map((p) => (
      <li key={p.id} className="card p-4 sm:p-5"><h3 className="font-semibold text-lg">{p.name} <span className="font-normal text-soft">{p.version}</span></h3>
        <p>{p.brings.about}</p><p className="text-soft">{[p.brings.author, p.enabled ? say('ui.switched_on') : say('ui.switched_off')].filter(Boolean).join(' · ')}</p>
        <details className="my-2" open={!p.enabled}><summary className="link min-h-11 inline-flex items-center cursor-pointer">{say('ui.plugin_brings')}</summary><div className="grid gap-3 text-sm">
          {part(say('ui.instructions'), p.brings.instructions ? [p.brings.instructions] : [])}
          {part(say('ui.agents'), (p.brings.agents ?? []).map((a) => [a.name + ': ' + a.about, a.soul, a.work, (a.abilities ?? []).map((x) => sayName('ability', x)).join(', ')].filter(Boolean).join('\n')))}
          {part(say('ui.recipes'), (p.brings.recipes ?? []).map((r) => `${r.name}: ${r.ask}`))}
          {part(say('ui.services'), (p.brings.connections ?? []).map((c) => `${c.name}: ${c.address ?? c.program?.join(' ')}`))}</div></details>
        <div className="flex gap-2"><button className={`btn ${p.enabled ? '' : 'btn-main'}`} disabled={busy} onClick={() => act(() => api('PATCH', `/plugins/${p.id}`, { hash: p.hash, on: !p.enabled }))}>{p.enabled ? say('ui.switch_off') : say('ui.switch_on')}</button>
          <Sure quiet label={say('ui.remove')} title={say('ui.remove_title', { name: p.name })} help={say('ui.plugin_remove_help')} yes={() => act(() => api('DELETE', `/plugins/${p.id}`))} /></div></li>))}</ul>
      : <Empty title={say('ui.no_plugins')} help={say('ui.no_plugins_help')} />)}
  </>
}

function Health() {
  const { data, error, load } = useLoad<{ checks: Check[] }>('/health', ['health.changed', 'settings.changed', 'connections.changed'])
  const mark = { ok: ['✓', 'text-good'], off: ['○', 'text-soft'], bad: ['✕', 'text-bad'] }
  if (error) return <Problem error={error} retry={load} />
  if (!data) return <Loading />
  return <ul className="card divide-y divide-line">{data.checks.map((c, i) => <li key={i} className="p-4 flex flex-wrap items-center justify-between gap-3">
    <span className="min-w-0 flex-1 basis-60"><span className="block font-medium"><span aria-hidden="true" className={mark[c.state][1]}>{mark[c.state][0]} </span>{c.name}<span className="sr-only">: {say(`ui.check_${c.state}`)}</span></span><span className="block break-words">{c.say} <span className="text-soft">{c.fix}</span></span></span>
    {c.state !== 'ok' && c.place && c.place !== location.pathname && <Go to={c.place} className="btn">{c.state === 'bad' ? say('ui.fix') : say('ui.set_up')}</Go>}</li>)}</ul>
}

export function ConnectionsPage({ session, tab }: { session: Session; tab?: string }) {
  const role = session.person.role
  const owner = role === 'owner'
  const tabs: [string, string][] = [['/connections', say('ui.models_title')], ['/connections/services', say('ui.services')], ['/connections/phone', say('ui.phone')], ...(owner ? [['/connections/plugins', say('ui.plugins')]] as [string, string][] : []), ['/connections/health', say('ui.health')]]
  return (
    <Page title={say('ui.connections')}>
      <Tabs label={say('ui.connections')} list={tabs} />
      {tab === 'services' ? <Services owner={owner} viewer={role === 'viewer'} /> : tab === 'phone' ? <Phone owner={owner} /> : tab === 'plugins' ? <Plugins /> : tab === 'health' ? <Health /> : <ModelsPage admin={owner || role === 'admin'} />}
    </Page>
  )
}
