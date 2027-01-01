import { useState } from 'react'
import { api, useLoad, type Approval } from './api'
import { Go, Labelled, place, useAct } from './parts'
import { clock, language, say, sayName, when } from './text'

export const useApprovals = () => useLoad<Approval[]>('/approvals', ['approval.asked', 'approval.closed'])

const nameOf = (f: string) => (f.startsWith('=') ? f.slice(1) : sayName('field', f))

/** The question is drawn from what will really be done, never from the model's words about it. */
export function Fields({ card }: { card: NonNullable<Approval['card']> }) {
  // Values from strangers come first.
  const fields = [...(card.fields ?? [])].sort((a, b) => Number(b.origin === 'outside') - Number(a.origin === 'outside'))
  return (
    <dl className="grid gap-2">
      {fields.map((f, i) => (
        <div key={i} className="grid sm:grid-cols-[7rem_1fr] gap-x-3">
          <dt className="text-soft">{nameOf(f.name)}</dt>
          <dd className="min-w-0"><span className="whitespace-pre-wrap break-words">{f.value}</span>{f.origin && <span className={`block text-sm ${f.origin === 'outside' ? 'text-warn font-medium' : 'text-soft'}`}>{sayName('origin', f.origin)}</span>}</dd>
        </div>
      ))}
      {card.destination && <div className="grid sm:grid-cols-[7rem_1fr] gap-x-3"><dt className="text-soft">{say('card.destination')}</dt><dd className="break-all">{place(card.destination)}</dd></div>}
      {card.why && <div className="grid sm:grid-cols-[7rem_1fr] gap-x-3"><dt className="text-soft">{say('card.why')}</dt><dd className="break-words">{say('ui.because')} {card.why}</dd></div>}
    </dl>
  )
}

export function ApprovalCard({ approval: a, elsewhere, done }: { approval: Approval; elsewhere?: boolean; done: () => void }) {
  const [mode, setMode] = useState<'' | 'change' | 'always'>('')
  const [change, setChange] = useState('')
  const [phrase, setPhrase] = useState('')
  const [perDay, setPerDay] = useState('3')
  const [until, setUntil] = useState(() => new Date(Date.now() + 30 * 864e5).toISOString().slice(0, 10))
  const { act, busy, problem } = useAct(done)
  const c = a.card
  const answer = (body: object) => act(() => api('POST', `/approvals/${a.id}`, body))
  const yes = c && 'button.yes.' + c.ability
  const title = c ? sayName('ability', c.ability) : ''
  if (!c) return null
  return (
    <section aria-label={say('card.title', { ability: title })} className="card !border-warn p-4 sm:p-5">
      <h3 className="font-semibold text-lg mb-3">{say('card.title', { ability: title })}</h3>
      {c.outside && <p className="mb-3 border-s-4 border-warn ps-3 font-medium">{say('card.outside')}</p>}
      {c.rule === 'marked_private' && <p className="mb-3">{say('card.marked_private')}</p>}
      {c.rule === 'doubt' && <p className="mb-3">{say('card.doubt')}</p>}
      <Fields card={c} />
      {c.kind === 'careful' && <p className="text-sm text-soft mt-3">{say('card.careful')}</p>}
      <p className="text-sm text-soft mt-1">{say('ui.answer_by', { time: when(a.expires_at) })}{elsewhere && <> · <Go to={`/chat/${a.chat_id}`} className="link">{say('ui.open_chat')}</Go></>}</p>
      {c.phrase && <div className="mt-4"><Labelled label={say('ui.type_phrase', { phrase: c.phrase })}>{(p) => <input {...p} className="field font-mono" autoComplete="off" spellCheck={false} value={phrase} onChange={(e) => setPhrase(e.target.value)} />}</Labelled></div>}
      {problem}
      {mode === 'change' && (
        <form className="grid gap-3 mt-4" onSubmit={(e) => { e.preventDefault(); void answer({ say: 'change', change }) }}>
          <Labelled label={say('phone.change')}>{(p) => <textarea {...p} autoFocus required className="field min-h-24" value={change} onChange={(e) => setChange(e.target.value)} />}</Labelled>
          <div className="flex gap-2"><button className="btn btn-main" disabled={busy || !change.trim()}>{say('ui.send')}</button><button type="button" className="btn" onClick={() => setMode('')}>{say('ui.cancel')}</button></div>
        </form>)}
      {mode === 'always' && (
        <form className="grid gap-3 mt-4" onSubmit={(e) => { e.preventDefault(); void answer({ say: 'yes', per_day: Number(perDay), until: new Date(until + 'T23:59:59').getTime() }) }}>
          <p>{say('ui.always_help', { place: place(c.destination ?? 'local') })}</p>
          <div className="flex flex-wrap gap-4">
            <Labelled label={say('ui.per_day')}>{(p) => <input {...p} type="number" min="1" max="100" required className="field max-w-32" value={perDay} onChange={(e) => setPerDay(e.target.value)} />}</Labelled>
            <Labelled label={say('ui.until')}>{(p) => <input {...p} type="date" lang={language} required className="field" value={until} onChange={(e) => setUntil(e.target.value)} />}</Labelled>
          </div>
          <div className="flex gap-2"><button className="btn btn-main" disabled={busy}>{say('ui.always_yes')}</button><button type="button" className="btn" onClick={() => setMode('')}>{say('ui.cancel')}</button></div>
        </form>)}
      {!mode && (
        <div className="flex flex-wrap gap-2 mt-4">
          <button className="btn btn-main" disabled={busy || (!!c.phrase && phrase !== c.phrase)} onClick={() => answer({ say: 'yes', phrase })}>{yes === 'button.yes.email.send' || yes === 'button.yes.file.delete' || yes === 'button.yes.shell.run' ? say(yes) : say('button.yes')}</button>
          <button className="btn" disabled={busy} onClick={() => answer({ say: 'no' })}>{say('button.no')}</button>
          <button className="btn" disabled={busy} onClick={() => setMode('change')}>{say('button.change')}</button>
          {c.whole_task && <button className="btn" disabled={busy} onClick={() => answer({ say: 'yes_task' })}>{say('button.whole_task')}</button>}
          {c.standing && <button className="btn btn-quiet" disabled={busy} onClick={() => setMode('always')}>{say('ui.always')}</button>}
        </div>)}
    </section>
  )
}

type Property = { type?: string; title?: string; description?: string; enum?: string[]; default?: unknown }
type Question = { id: string; connection: string; message: string; url?: string; schema?: { properties?: Record<string, Property>; required?: string[] } }

/** A question that a connected service asks while it works. */
export function ServiceQuestions() {
  const { data, load } = useLoad<Question[]>('/questions', ['service.asked', 'task.updated'])
  return <>{data?.map((q) => <ServiceQuestion key={q.id} q={q} done={load} />)}</>
}
function ServiceQuestion({ q, done }: { q: Question; done: () => void }) {
  const fields = Object.entries(q.schema?.properties ?? {})
  const [values, setValues] = useState<Record<string, unknown>>(() => Object.fromEntries(fields.map(([k, f]) => [k, f.default ?? (f.type === 'boolean' ? false : '')])))
  const { act, busy, problem } = useAct(done)
  const send = (accept: boolean) => act(() => api('POST', `/questions/${q.id}`, { accept, content: accept ? Object.fromEntries(fields.filter(([k]) => values[k] !== '').map(([k, f]) => [k, f.type === 'number' || f.type === 'integer' ? Number(values[k]) : values[k]])) : undefined }))
  return (
    <form className="card !border-warn p-4 sm:p-5 grid gap-4" onSubmit={(e) => { e.preventDefault(); void send(true) }}>
      <div><h3 className="font-semibold text-lg">{say('ui.service_asks', { name: q.connection })}</h3><p className="text-sm text-soft">{say('ui.service_asks_help')}</p></div>
      <p className="whitespace-pre-wrap break-words">{q.message}</p>
      {q.url && <a className="link break-all" href={q.url} target="_blank" rel="noopener noreferrer nofollow">{q.url}</a>}
      {fields.map(([k, f]) => f.type === 'boolean'
        ? <label key={k} className="flex gap-3 min-h-11 items-center"><input type="checkbox" className="size-5 accent-mark" checked={!!values[k]} onChange={(e) => setValues({ ...values, [k]: e.target.checked })} />{f.title ?? k}</label>
        : <Labelled key={k} label={f.title ?? k} help={f.description}>{(p) => f.enum
          ? <select {...p} className="field" required={q.schema?.required?.includes(k)} value={String(values[k])} onChange={(e) => setValues({ ...values, [k]: e.target.value })}><option value="" />{f.enum.map((x) => <option key={x}>{x}</option>)}</select>
          : <input {...p} className="field" type={f.type === 'number' || f.type === 'integer' ? 'number' : 'text'} step="any" required={q.schema?.required?.includes(k)} value={String(values[k])} onChange={(e) => setValues({ ...values, [k]: e.target.value })} />}</Labelled>)}
      {problem}
      <div className="flex gap-2"><button className="btn btn-main" disabled={busy}>{say('ui.answer')}</button><button type="button" className="btn" disabled={busy} onClick={() => send(false)}>{say('ui.dont_answer')}</button></div>
    </form>
  )
}
export const answered = (a: Approval) => `${sayName('answer', a.answer ?? '')} ${a.answered_at ? clock(a.answered_at) : ''}`
