import { useState } from 'react'
import { agentTabs } from './agents'
import { api, useLoad, type Agent, type Session, type View } from './api'
import { Go, Labelled, Loading, Page, Problem, Switch, Tabs, useAct } from './parts'
import { count, say, sayName, type Key } from './text'

type Tool = { name: string; about: string; kind: string; enabled: boolean; service?: string; blocked: boolean; agents: string[] }
const risk = (kind: string) => say(`ui.risk_${kind}` as Key)
const tone: Record<string, string> = { look: 'text-good', undoable: 'text-good', careful: 'text-warn', never: 'text-bad' }

/** Every ability: how risky it is, and who has it. */
export function ToolsPage({ session }: { session: Session }) {
  const { data, error, load } = useLoad<Tool[]>('/tools', ['agents.changed', 'settings.changed', 'connections.changed'])
  const agents = useLoad<Agent[]>('/agents', ['agents.changed'])
  const [find, setFind] = useState('')
  const { act, busy, problem } = useAct(async () => { await agents.load(); await load() })
  const owner = session.person.role === 'owner'
  const groupOf = (t: Tool) => t.service ?? t.name.split('.')[0]
  const words = find.toLowerCase()
  const list = (data ?? []).filter((t) => !words || (t.name + sayName('ability', t.name) + t.about).toLowerCase().includes(words))
  const give = (t: Tool, a: Agent, on: boolean) => act(() => {
    const names = data!.filter((x) => x.agents.includes(a.id)).map((x) => x.name)
    return api('PATCH', `/agents/${a.id}`, { abilities: on ? [...names, t.name] : names.filter((n) => n !== t.name) })
  })
  return (
    <Page title={say('ui.tools')}>
      <Tabs label={say('ui.agents')} list={agentTabs()} />
      <p className="text-soft mb-4">{say('ui.tools_help')}</p>
      {error && <Problem error={error} retry={load} />}{problem}
      {!data && !error && <Loading />}
      {data && <>
        <div className="mb-6"><Labelled label={say('ui.tools_find')}>{(p) => <input {...p} className="field" type="search" value={find} onChange={(e) => setFind(e.target.value)} />}</Labelled></div>
        {[...new Set(list.map(groupOf))].map((g) => <ul key={g} className="card divide-y divide-line mb-4">{list.filter((t) => groupOf(t) === g).map((t) => {
          const off = t.blocked || !t.enabled
          return <li key={t.name} className="p-4">
            <div className="flex flex-wrap justify-between items-start gap-x-4">
              <h2 className="break-words min-w-0">{sayName('ability', t.name)}</h2>
              {owner && t.enabled && <div className="-my-2"><Switch name={sayName('ability', t.name)} on={!t.blocked} disabled={busy} set={(on) => act(() => api('POST', `/tools/${encodeURIComponent(t.name)}/block`, { on: !on }))} /></div>}
            </div>
            <p className={tone[t.kind]}>{risk(t.kind)}</p>
            <p className="text-sm text-soft break-words">{t.about}</p>
            {off ? <p className="mt-1">{say(t.blocked ? 'ui.tool_blocked' : 'ui.tool_off')} {!t.enabled && <Go to="/connections" className="link">{say('ui.connections')}</Go>}</p>
              : <div role="group" aria-label={say('ui.tool_who')} className="flex flex-wrap gap-2 mt-2">{agents.data?.map((a) => { const on = t.agents.includes(a.id); return (
                <button key={a.id} className={`btn !font-normal ${on ? '!border-mark bg-mark-wash' : 'text-soft'}`} aria-pressed={on} disabled={busy || !a.mine || session.person.role === 'viewer'} onClick={() => give(t, a, !on)}><span aria-hidden="true">{on ? '✓' : '–'}</span>{a.name}</button>) })}</div>}
          </li>
        })}</ul>)}
      </>}
    </Page>
  )
}

const states: Record<string, Key> = { off: 'ui.tool_state_off', blocked: 'ui.tool_state_blocked', not_given: 'ui.tool_state_not_given', not_here: 'ui.tool_state_not_here' }

/** What one agent is told and can do, before the first word of a chat. */
export function SeesPage({ id }: { id: string }) {
  const chat = new URLSearchParams(location.search).get('chat')
  const { data: v, error, load } = useLoad<View>(`/agents/${id}/sees${chat ? `?chat=${encodeURIComponent(chat)}` : ''}`, ['agents.changed', 'skills.changed', 'settings.changed'])
  if (error) return <Page title={say('ui.sees')}><Problem error={error} retry={load} /></Page>
  if (!v) return <Loading />
  const has = v.tools.filter((t) => t.state === 'has')
  const names = (l: string[]) => l.length ? l.join(', ') : say('ui.none_chosen')
  return (
    <Page title={say('ui.sees_title', { name: v.agent })}>
      <p className="text-soft mb-6">{say('ui.sees_help')}</p>
      <dl className="card p-4 grid grid-cols-[auto_1fr] gap-x-5 gap-y-2 mb-8">
        <dt className="text-soft">{say('ui.model')}</dt><dd className="break-all">{v.model}</dd>
        <dt className="text-soft">{say('ui.thinking_level')}</dt><dd>{v.can_think ? say(`think.${v.thinking || 'usual'}` as Key) : say('ui.cannot_think')}</dd>
        <dt className="text-soft">{say('ui.sees_size')}</dt><dd className="tabular-nums">{say('ui.about_tokens', { n: count(v.tokens) })}</dd>
        <dt className="text-soft">{say('ui.skills')}</dt><dd className="break-words">{names(v.skills)}</dd>
        {v.asked.length > 0 && <><dt className="text-soft">{say('ui.skill_asked')}</dt><dd className="break-words">{names(v.asked.map((x) => '/' + x))}</dd></>}
      </dl>
      <section className="mb-8"><h2 className="mb-2">{say('ui.sees_words')}</h2>
        {v.parts.map((p, i) => <details key={i} className="card mb-2"><summary className="p-3 min-h-11 cursor-pointer font-medium break-words">{sayName('part', p.name)} <span className="text-soft font-normal tabular-nums">· {say('ui.about_tokens', { n: count(p.tokens) })}</span></summary><p className="whitespace-pre-wrap break-words p-4 pt-0">{p.text}</p></details>)}</section>
      <section className="mb-8"><h2 className="mb-2">{say('ui.sees_can', { n: has.length })}</h2>
        <ul className="card divide-y divide-line">{has.map((t) => <li key={t.name} className="px-4 py-2 flex flex-wrap justify-between gap-x-4"><span className="break-words min-w-0">{sayName('ability', t.name)}</span><span className={`text-sm ${tone[t.kind] ?? ''}`}>{risk(t.kind)}</span></li>)}</ul></section>
      {has.length < v.tools.length && <section className="mb-8"><h2 className="mb-2">{say('ui.sees_cannot', { n: v.tools.length - has.length })}</h2>
        <ul className="card divide-y divide-line">{v.tools.filter((t) => t.state !== 'has').map((t) => <li key={t.name} className="px-4 py-2 flex flex-wrap justify-between gap-x-4"><span className="break-words min-w-0">{sayName('ability', t.name)}</span><span className="text-sm text-soft">{say(states[t.state])}</span></li>)}</ul></section>}
      <div className="flex flex-wrap gap-2"><Go to="/agents" className="btn">{say('ui.agents')}</Go><Go to="/skills" className="btn">{say('ui.skills')}</Go><Go to="/tools" className="btn">{say('ui.tools')}</Go></div>
    </Page>
  )
}
