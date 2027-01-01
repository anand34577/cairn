import { useEffect, useState } from 'react'
import { api, Failure, useLoad, type Abilities, type Model } from './api'
import { Loading, place, Problem, Sure, Working } from './parts'
import { count, say, sayCode, type Key } from './text'

type Server = { name: string; url: string; models: string[] }
type Kind = 'claude' | 'local' | 'other' | 'practice'

function Found({ test }: { test: Abilities }) {
  const line = (ok: boolean, k: Key) => <li className="flex gap-2"><span aria-hidden="true" className={ok ? 'text-good' : 'text-soft'}>{ok ? '✓' : '–'}</span><span>{say(k)}: {say(ok ? 'ui.yes' : 'ui.no')}</span></li>
  if (test.problem) return <p className="text-bad"><span aria-hidden="true">✕ </span>{sayCode('reason', test.problem)} <span className="text-sm text-soft">{test.detail}</span></p>
  return (
    <div>
      <p className="text-good font-medium"><span aria-hidden="true">✓ </span>{say('ui.test_ok', { seconds: (test.millis / 1000).toFixed(1) })}</p>
      <ul className="text-sm mt-1">
        {line(test.streaming, 'ui.can_streaming')}{line(test.tools, 'ui.can_tools')}{line(test.images, 'ui.can_images')}{line(!!test.thinking, 'ui.can_think')}
        <li className="ps-5">{test.space ? say('ui.can_space', { tokens: count(test.space) }) : say('ui.space_unknown')}</li>
      </ul>
    </div>
  )
}

/** Adds or changes a model, then tests it. */
export function ModelForm({ first, old, done }: { first?: boolean; old?: Model; done: () => void }) {
  const [kind, setKind] = useState<Kind | ''>(old ? (old.type === 'claude' ? 'claude' : old.type === 'practice' ? 'practice' : 'other') : '')
  const [model, setModel] = useState(old?.model ?? '')
  const [url, setURL] = useState(old?.url ?? '')
  const [key, setKey] = useState('')
  const [limit, setLimit] = useState('10')
  const [month, setMonth] = useState(old?.month ? String(old.month) : '')
  const [thinking, setThinking] = useState(old?.thinking ?? '')
  const [price, setPrice] = useState({ input: '', output: '' })
  const [servers, setServers] = useState<Server[]>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<Failure>()
  const [test, setTest] = useState<Abilities>()

  const look = async () => {
    setServers(undefined)
    const list = await api<Server[]>('GET', '/models-found').catch(() => [])
    setServers(list)
    if (list[0]) { setURL(list[0].url); setModel(list[0].models[0]) }
  }
  const pick = (k: Kind) => {
    setKind(k); setError(undefined); setTest(undefined)
    setModel(k === 'claude' ? 'claude-sonnet-5-6' : k === 'practice' ? 'practice' : '')
    setURL(k === 'other' ? 'https://api.openai.com/v1' : '')
    if (k === 'local') void look()
  }
  const save = async () => {
    setBusy(true); setError(undefined); setTest(undefined)
    try {
      let name = old?.name ?? { claude: 'claude', local: 'local', other: 'service', practice: 'practice' }[kind as Kind]
      if (!old && !first) {
        const had = (await api<Model[]>('GET', '/models')).map((m) => m.name)
        for (let n = 2, base = name; had.includes(name); n++) name = `${base}-${n}`
      }
      if (first && kind !== 'practice') {
        const s = await api<{ version: string }>('GET', '/settings')
        await api('PATCH', '/settings', { version: s.version, set: { 'limits.month': Number(limit) } })
      }
      await api('POST', `/models/${name}`, { type: kind === 'claude' || kind === 'practice' ? kind : 'openai-style', model, url: kind === 'claude' ? (old?.url ?? '') : url, key, use: !!first || !!old?.used, month: Number(month), thinking,
        price: price.input && price.output ? { input: Number(price.input), output: Number(price.output) } : undefined })
      setKey('')
      const t = await api<Abilities>('POST', `/models/${name}/test`)
      if (kind === 'practice' || !first && t.reply) return done()
      setTest(t)
    } catch (e) { setError(e as Failure) } finally { setBusy(false) }
  }

  const kinds: [Kind, Key, Key][] = [['claude', 'ui.kind_claude', 'ui.kind_claude_help'], ['local', 'ui.kind_local', 'ui.kind_local_help'], ['other', 'ui.kind_other', 'ui.kind_other_help'], ['practice', 'ui.kind_practice', 'ui.kind_practice_help']]
  const local = servers?.find((s) => s.url === url)
  return (
    <form className="grid gap-5" onSubmit={(e) => { e.preventDefault(); void save() }}>
      {!old && <fieldset className="grid gap-2"><legend className="sr-only">{say('ui.add_model')}</legend>
        {kinds.map(([k, title, help]) => (
          <label key={k} className={`card p-4 flex gap-3 cursor-pointer has-focus-visible:outline-3 outline-mark outline-offset-2 ${kind === k ? '!border-mark bg-mark-wash' : 'hover:border-edge'}`}>
            <input type="radio" name="kind" className="mt-1 size-4 accent-mark outline-none" checked={kind === k} disabled={busy} onChange={() => pick(k)} />
            <span><span className="block font-medium">{say(title)}</span><span className="block text-soft">{say(help)}</span></span>
          </label>
        ))}
      </fieldset>}

      {kind === 'claude' && <>
        <label className="grid gap-1"><span className="font-medium">{say('ui.model')}</span>
          <select className="field" value={model} onChange={(e) => setModel(e.target.value)}>
            <option value="claude-sonnet-5-6">{say('ui.sonnet')}</option><option value="claude-opus-5-6">{say('ui.opus')}</option><option value="claude-haiku-5-5">{say('ui.haiku')}</option>
            {!['claude-sonnet-5-6', 'claude-opus-5-6', 'claude-haiku-5-5'].includes(model) && <option value={model}>{model}</option>}
          </select></label>
      </>}
      {kind === 'local' && (!servers ? <p role="status" className="flex items-center gap-3 text-soft"><Working />{say('ui.looking')}</p>
        : servers.length === 0 ? <div className="card p-4"><p className="mb-3">{say('ui.found_none')}</p><div className="flex flex-wrap gap-2"><button type="button" className="btn" onClick={look}>{say('ui.look_again')}</button>
          <a className="btn btn-quiet" href="https://ollama.com/download" target="_blank" rel="noopener noreferrer">{say('ui.install_ollama')}</a></div></div>
        : <label className="grid gap-1"><span className="font-medium">{say('ui.model')}</span>
          <select className="field" value={url + '\n' + model} onChange={(e) => { const [u, m] = e.target.value.split('\n'); setURL(u); setModel(m) }}>
            {servers.map((s) => <optgroup key={s.url} label={s.name}>{s.models.map((m) => <option key={m} value={s.url + '\n' + m}>{m}</option>)}</optgroup>)}
          </select></label>)}
      {kind === 'other' && <>
        <label className="grid gap-1"><span className="font-medium">{say('ui.address')}</span><input className="field" type="url" required value={url} onChange={(e) => setURL(e.target.value)} /></label>
        <label className="grid gap-1"><span className="font-medium">{say('ui.model_name')}</span><input className="field" required value={model} spellCheck={false} onChange={(e) => setModel(e.target.value)} /></label>
      </>}
      {(kind === 'claude' || kind === 'other') && <div className="grid gap-1">
        <label htmlFor="key" className="font-medium">{say('ui.key')}</label>
        <input id="key" className="field font-mono" type="password" autoComplete="off" aria-describedby="key-help" required={kind === 'claude' && !old?.has_key} value={key} onChange={(e) => setKey(e.target.value)} />
        <p id="key-help" className="text-sm text-soft">{old?.has_key ? say('ui.key_keep') : kind === 'other' ? say('ui.key_optional') : ''} {say('ui.key_help')}</p>
        {kind === 'claude' && <a className="link justify-self-start min-h-11 inline-flex items-center" href="https://platform.claude.com/settings/keys" target="_blank" rel="noopener noreferrer">{say('ui.key_get')}</a>}
      </div>}
      {first && (kind === 'claude' || kind === 'other') && <label className="grid gap-1"><span className="font-medium">{say('ui.month_limit')}</span>
        <input className="field max-w-40 tabular-nums" type="number" min="0" step="any" required value={limit} onChange={(e) => setLimit(e.target.value)} /></label>}

      {!first && kind && kind !== 'practice' && <details><summary className="link min-h-11 inline-flex items-center cursor-pointer">{say('ui.price_and_limit')}</summary>
        <label className="grid gap-1 pt-2"><span className="font-medium">{say('ui.thinking_level')}</span><select className="field max-w-60" value={thinking} onChange={(e) => setThinking(e.target.value)}>{['', 'off', 'low', 'medium', 'high', 'max'].map((l) => <option key={l} value={l}>{say(`think.${l || 'usual'}` as Key)}</option>)}</select></label>
        <div className="flex flex-wrap gap-4 pt-2">
          <label className="grid gap-1"><span className="font-medium">{say('ui.model_month')}</span><input className="field max-w-40" type="number" min="0" step="any" value={month} onChange={(e) => setMonth(e.target.value)} /></label>
          <label className="grid gap-1"><span className="font-medium">{say('ui.price_in')}</span><input className="field max-w-40" type="number" min="0" step="any" value={price.input} onChange={(e) => setPrice({ ...price, input: e.target.value })} /></label>
          <label className="grid gap-1"><span className="font-medium">{say('ui.price_out')}</span><input className="field max-w-40" type="number" min="0" step="any" value={price.output} onChange={(e) => setPrice({ ...price, output: e.target.value })} /></label>
        </div></details>}

      {error && <Problem error={error} />}
      {test && <div className="card p-4" role="status"><Found test={test} /></div>}
      {busy && <p role="status" className="flex items-center gap-3 text-soft"><Working />{say('ui.testing')}</p>}
      {kind && <div className="flex flex-wrap gap-2">
        {test?.reply ? <button type="button" className="btn btn-main" onClick={done}>{say('ui.start_talking')}</button>
          : <button className="btn btn-main" disabled={busy || (kind === 'local' && !local)}>{say(kind === 'practice' ? 'ui.start_talking' : 'ui.save_test')}</button>}
        {!first && <button type="button" className="btn" onClick={done}>{say('ui.cancel')}</button>}
      </div>}
    </form>
  )
}

function Card({ m, admin, changed }: { m: Model; admin: boolean; changed: () => void }) {
  const [edit, setEdit] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<Failure>()
  const act = async (fn: () => Promise<unknown>) => {
    setBusy(true); setError(undefined)
    try { await fn(); changed() } catch (e) { setError(e as Failure) } finally { setBusy(false) }
  }
  const use = async () => {
    const s = await api<{ version: string }>('GET', '/settings')
    await api('PATCH', '/settings', { version: s.version, set: { 'use.tasks': m.name } })
  }
  return (
    <li className="card p-4 sm:p-5">
      <div className="flex flex-wrap items-baseline gap-x-3">
        <h3 className="font-semibold text-lg break-all">{m.model}</h3>
        {m.used && <span className="text-mark font-medium">● {say('ui.in_use')}</span>}{m.fallback && <span className="text-soft">{say('ui.second_choice')}</span>}
      </div>
      <p className="text-soft mb-3">{say('ui.sends_to', { place: place(m.destination) })} · {m.free ? say('ui.free') : !m.price_known && say('ui.price_unknown')}{m.thinking && m.thinking !== 'usual' && ` · ${say('ui.thinking_level')}: ${say(`think.${m.thinking}` as Key)}`}</p>
      {edit ? <ModelForm old={m} done={() => { setEdit(false); changed() }} /> : <>
        {m.test ? <Found test={m.test} /> : <p className="text-soft">{say('ui.test_untested')}</p>}
        {error && <div className="mt-3"><Problem error={error} /></div>}
        {busy && <p role="status" className="flex items-center gap-3 text-soft mt-3"><Working />{say('ui.testing')}</p>}
        {admin && <div className="flex flex-wrap gap-2 mt-4">
          {!m.used && <button className="btn" disabled={busy} onClick={() => act(use)}>{say('ui.use_this')}</button>}
          <button className="btn" disabled={busy} onClick={() => act(() => api('POST', `/models/${m.name}/test`))}>{say('ui.test_again')}</button>
          {m.type !== 'practice' && <button className="btn" disabled={busy} onClick={() => setEdit(true)}>{say('ui.change')}</button>}
          <Sure quiet disabled={busy} label={say('ui.remove')} title={say('ui.remove_title', { name: m.model })} help={say('ui.remove_help')} yes={() => act(() => api('DELETE', `/models/${m.name}`))} />
        </div>}
      </>}
    </li>
  )
}

export function ModelsPage({ admin }: { admin: boolean }) {
  const { data, error, load } = useLoad<Model[]>('/models', ['settings.changed'])
  const [adding, setAdding] = useState(false)
  useEffect(() => { if (data?.length === 0 && admin) setAdding(true) }, [data?.length, admin])
  return <>
    {error && <Problem error={error} retry={load} />}
    {!data && !error && <Loading />}
    {data && <>
      {data.length === 0 ? <p className="text-soft mb-4">{say('ui.models_none')}</p> : <ul className="grid gap-3 mb-6">{data.map((m) => <Card key={m.name} m={m} admin={admin} changed={load} />)}</ul>}
      {adding ? <section className="card p-4 sm:p-5"><h2 className="mb-4">{say('ui.add_model')}</h2><ModelForm done={() => { setAdding(false); void load() }} /></section>
        : admin && <button className="btn" onClick={() => setAdding(true)}>{say('ui.add_model')}</button>}
    </>}
  </>
}
