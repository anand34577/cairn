import { useState } from 'react'
import { api, useLoad, type Agent, type Chat, type ChatOptions, type Model, type View } from './api'
import { Go, go, Labelled, Loading, Problem, Sure, Tick, useAct } from './parts'
import { count, say, sayName, type Key } from './text'

export const levels = ['off', 'low', 'medium', 'high', 'max'] as const
type State = { used: number; most: number; summary: string; hidden: number; model: string; can_think: boolean; can_stop: boolean; tidies: boolean; tidy_at: number }

function Space({ chat }: { chat: string }) {
  const { data: s, error, load } = useLoad<State>(`/chats/${chat}/state`, ['chat.updated', 'message.added'])
  const [focus, setFocus] = useState('')
  const [edit, setEdit] = useState<string>()
  const { act, busy, problem } = useAct(load)
  if (error) return <Problem error={error} retry={load} />
  if (!s) return <Loading />
  const percent = s.most ? Math.min(100, Math.round((s.used / s.most) * 100)) : 0
  return (
    <section className="border-t border-line pt-5"><h3 className="font-semibold">{say('ui.space')}</h3>
      <p className="text-sm text-soft">{say('ui.space_help')} {say(s.tidies ? 'ui.space_auto' : 'ui.space_manual', { n: s.tidy_at })}</p>
      <div role="meter" aria-label={say('ui.space')} aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent} className="h-3 rounded-full bg-sunk overflow-hidden my-2"><div className={`h-full ${percent >= 90 ? 'bg-warn' : 'bg-mark'}`} style={{ width: `${Math.max(percent, 1)}%` }} /></div>
      <p className="tabular-nums">{say('ui.space_now', { percent, used: count(s.used), most: count(s.most) })}{s.hidden > 0 && ` ${say('ui.space_hidden', { n: s.hidden })}`}</p>
      {s.summary && edit === undefined && <div className="border-s-2 border-line ps-3 my-3"><p className="font-medium">{say('ui.summary')}</p><p className="whitespace-pre-wrap break-words">{s.summary}</p><button type="button" className="link min-h-11" onClick={() => setEdit(s.summary)}>{say('ui.summary_change')}</button></div>}
      {edit !== undefined && <form className="grid gap-2 my-3" onSubmit={async (e) => { e.preventDefault(); if (await act(() => api('PUT', `/chats/${chat}/summary`, { text: edit }))) setEdit(undefined) }}>
        <Labelled label={say('ui.summary')} help={say('ui.summary_help')}>{(p) => <textarea {...p} className="field min-h-32" maxLength={20000} value={edit} onChange={(e) => setEdit(e.target.value)} />}</Labelled>
        <div className="flex gap-2"><button className="btn btn-main" disabled={busy}>{say('ui.save')}</button><button type="button" className="btn" onClick={() => setEdit(undefined)}>{say('ui.cancel')}</button></div></form>}
      <form className="grid gap-2 mt-3" onSubmit={async (e) => { e.preventDefault(); if (await act(() => api('POST', `/chats/${chat}/tidy`, { focus }))) setFocus('') }}>
        <Labelled label={say('ui.tidy_focus')}>{(p) => <input {...p} className="field" maxLength={500} placeholder={say('ui.tidy_hint')} value={focus} onChange={(e) => setFocus(e.target.value)} />}</Labelled>
        <button className="btn justify-self-start" disabled={busy}>{say('ui.tidy')}</button></form>
      {busy && <Loading />}{problem}
    </section>
  )
}

/** Everything that can be chosen for one chat. Each choice counts from the next message on. */
export default function ChatPanel({ chat, agent, options, set, show, setShow, close }: { chat?: Chat; agent?: Agent; options: ChatOptions; set: (o: ChatOptions) => Promise<unknown>; show: string; setShow: (s: string) => void; close: () => void }) {
  const models = useLoad<Model[]>('/models')
  const view = useLoad<View>(agent ? `/agents/${agent.id}/sees${chat ? `?chat=${chat.id}` : ''}` : null, ['chat.updated', 'skills.changed'])
  const [title, setTitle] = useState(chat?.title ?? '')
  const { act, busy, problem } = useAct()
  const change = (o: Partial<ChatOptions>) => act(() => set({ ...options, ...o }))
  const off = options.off ?? []
  const fits = (p: string, n: string) => p === n || (p.endsWith('*') && n.startsWith(p.slice(0, -1)))
  const tools = (view.data?.tools ?? []).filter((t) => !t.always && (t.state === 'has' || t.state === 'not_here'))
  const canThink = options.model ? models.data?.find((m) => m.name === options.model)?.type === 'practice' || !!models.data?.find((m) => m.name === options.model)?.test?.thinking : view.data?.can_think
  return (
    <div className="grid gap-5">
      {problem}
      <Labelled label={say('ui.model')}>{(p) => <select {...p} className="field" disabled={busy} value={options.model ?? ''} onChange={(e) => change({ model: e.target.value })}><option value="">{say('ui.usual_model')}</option>{models.data?.map((m) => <option key={m.name} value={m.name}>{m.model}</option>)}</select>}</Labelled>
      <Labelled label={say('ui.thinking_level')} help={say(canThink === false ? 'ui.cannot_think' : 'ui.thinking_help')}>{(p) => <select {...p} className="field" disabled={busy || canThink === false} value={options.thinking ?? ''} onChange={(e) => change({ thinking: e.target.value })}><option value="">{say('think.usual')}</option>{levels.map((l) => <option key={l} value={l}>{say(`think.${l}`)}</option>)}</select>}</Labelled>
      <Tick label={say('ui.look_only')} help={say('ui.look_only_help')} on={!!options.look_only} disabled={busy} set={(look_only) => change({ look_only })} />
      <Labelled label={say('ui.show')}>{(p) => <select {...p} className="field" value={show} onChange={(e) => setShow(e.target.value)}>{['less', 'usual', 'all'].map((x) => <option key={x} value={x}>{say(`ui.show_${x}` as Key)}</option>)}</select>}</Labelled>
      <details><summary className="link min-h-11 inline-flex items-center cursor-pointer">{say('ui.chat_tools', { n: tools.filter((t) => t.state === 'has').length })}</summary>
        <p className="text-sm text-soft">{say('ui.chat_tools_help')}</p>
        {!view.data ? <Loading /> : tools.map((t) => <Tick key={t.name} label={sayName('ability', t.name)} help={say(`ui.risk_${t.kind}` as Key)} disabled={busy || (options.look_only && t.kind !== 'look')} on={t.state === 'has'}
          set={(on) => change({ off: on ? tools.map((x) => x.name).filter((n) => n !== t.name && off.some((o) => fits(o, n))) : [...off, t.name] })} />)}
      </details>
      <details><summary className="link min-h-11 inline-flex items-center cursor-pointer">{say('ui.chat_skills', { n: (view.data?.skills.length ?? 0) + (view.data?.asked.length ?? 0) })}</summary>
        <ul>{[...(view.data?.skills ?? []), ...(view.data?.asked ?? [])].map((s) => <li key={s} className="py-1">/{s}</li>)}</ul></details>
      <p className="flex flex-wrap gap-x-5"><Go to="/skills" className="link min-h-11 inline-flex items-center">{say('ui.choose_skills')}</Go>
        {agent && <button type="button" className="link min-h-11" onClick={() => { close(); history.pushState(null, '', `/sees/${agent.id}${chat ? `?chat=${chat.id}` : ''}`); go(`/sees/${agent.id}`) }}>{say('ui.sees')}</button>}</p>
      {chat && <Space chat={chat.id} />}
      {chat && <section className="border-t border-line pt-5 grid gap-3">
        <form className="flex items-end gap-2" onSubmit={(e) => { e.preventDefault(); void act(() => api('PATCH', `/chats/${chat.id}`, { title })) }}>
          <div className="flex-1 min-w-0"><Labelled label={say('ui.chat_name')}>{(p) => <input {...p} className="field" required maxLength={80} value={title} onChange={(e) => setTitle(e.target.value)} />}</Labelled></div><button className="btn" disabled={busy || title === chat.title}>{say('ui.rename')}</button></form>
        <div className="flex flex-wrap gap-2">
          <button type="button" className="btn" disabled={busy} aria-pressed={chat.pinned} onClick={() => act(() => api('PATCH', `/chats/${chat.id}`, { pinned: !chat.pinned }))}>{say(chat.pinned ? 'ui.unpin' : 'ui.pin')}</button>
          <a className="btn" href={`/api/v1/chats/${chat.id}/file`} download>{say('ui.download')}</a>
          <Sure quiet label={say('ui.delete_chat')} title={say('ui.delete_chat')} help={say('ui.delete_chat_help')} yes={async () => { if (await act(() => api('DELETE', `/chats/${chat.id}`))) { close(); go('/') } }} />
        </div></section>}
    </div>
  )
}
