import { lazy, StrictMode, Suspense, useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { api, Failure, listen, on, setToken, useLoad, type Approval, type Chat, type Session } from './api'
import { ChatPage } from './chat'
import { Go, Loading, Problem, usePath } from './parts'
import './style.css'
import { say, setRegion, speak } from './text'

// Only the chat is needed at once. Other pages are fetched when they are opened.
const AgentsPage = lazy(() => import('./agents').then((m) => ({ default: m.AgentsPage })))
const MemoryPage = lazy(() => import('./agents').then((m) => ({ default: m.MemoryPage })))
const You = lazy(() => import('./agents').then((m) => ({ default: m.You })))
const SkillsPage = lazy(() => import('./skills').then((m) => ({ default: m.SkillsPage })))
const ToolsPage = lazy(() => import('./tools').then((m) => ({ default: m.ToolsPage })))
const SeesPage = lazy(() => import('./tools').then((m) => ({ default: m.SeesPage })))
const ConnectionsPage = lazy(() => import('./services').then((m) => ({ default: m.ConnectionsPage })))
const SettingsPage = lazy(() => import('./settings').then((m) => ({ default: m.SettingsPage })))
const StoryPage = lazy(() => import('./story').then((m) => ({ default: m.StoryPage })))
const TodayPage = lazy(() => import('./today').then((m) => ({ default: m.TodayPage })))

const icons = {
  chat: 'M4 5h16v11H10l-4 4v-4H4z',
  today: 'M4 6h16v14H4zM4 10h16M8 3v4M16 3v4',
  agents: 'M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4 21a8 8 0 0 1 16 0',
  connections: 'M9 7V3M15 7V3M6 7h12v5a6 6 0 0 1-12 0zM12 18v3',
  settings: 'M4 7h9M17 7h3M4 17h3M11 17h9M15 5v4M9 15v4',
}

function App({ session }: { session: Session }) {
  const path = usePath()
  const [online, setOnline] = useState(true)
  const chats = useLoad<Chat[]>('/chats?limit=30', ['message.added', 'chat.updated'])
  const waiting = useLoad<Approval[]>('/approvals', ['approval.asked', 'approval.closed']).data?.length ?? 0
  useEffect(() => listen(setOnline), [])
  const at = (p: string) => (p === '/' ? path === '/' || path.startsWith('/chat/') || path.startsWith('/new/') : path.startsWith(p) || (p === '/today' && path.startsWith('/task/')) || (p === '/agents' && /^\/(memory|you|skills|tools|sees)/.test(path)))
  const nav = [['/', 'chat'], ['/today', 'today'], ['/agents', 'agents'], ['/connections', 'connections'], ['/settings', 'settings']] as const
  const part = path.split('/')
  return (
    <div className="h-full flex flex-col md:flex-row">
      <a href="#main" className="sr-only focus:not-sr-only focus:absolute focus:z-20 focus:m-2 btn">{say('ui.skip')}</a>
      <aside className="order-last md:order-first md:w-60 shrink-0 md:h-full flex md:flex-col border-t md:border-t-0 md:border-e border-line bg-card md:bg-transparent md:p-3">
        <p className="hidden md:flex items-center gap-2.5 px-3 pt-2 pb-5 text-lg font-semibold">
          <img src="/icon.svg" alt="" width="26" height="26" />{session.helper}
        </p>
        <nav aria-label={say('ui.nav')} className="flex md:flex-col flex-1 md:flex-none md:gap-0.5">
          {nav.map(([to, name]) => (
            <Go key={to} to={to} aria-current={at(to) ? 'page' : undefined}
              className={`flex-1 md:flex-none flex flex-col md:flex-row items-center gap-0.5 md:gap-3 justify-center md:justify-start min-h-14 md:min-h-11 md:px-3 md:rounded-[10px] text-xs md:text-base min-w-0 ${at(to) ? 'text-mark font-semibold md:bg-mark-wash' : 'text-soft hover:text-ink'}`}>
              <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinejoin="round" strokeLinecap="round" aria-hidden="true"><path d={icons[name]} /></svg>
              <span>{say(`ui.${name}`)}{name === 'today' && waiting > 0 && <span className="ms-1.5 rounded-full bg-warn text-card px-1.5 text-xs font-semibold">{waiting}<span className="sr-only"> {say('ui.needs_you')}</span></span>}</span>
            </Go>
          ))}
        </nav>
        {!!chats.data?.length && (
          <section aria-label={say('ui.earlier_chats')} className="hidden md:block mt-6 min-h-0 flex-1 overflow-y-auto">
            <h2 className="px-3 text-sm text-soft font-medium pb-1">{say('ui.earlier_chats')}</h2>
            {chats.data.map((c) => (
              <Go key={c.id} to={`/chat/${c.id}`} aria-current={path === `/chat/${c.id}` ? 'page' : undefined}
                className={`block truncate rounded-[10px] px-3 py-2 ${path === `/chat/${c.id}` ? 'bg-card font-medium' : 'text-soft hover:text-ink'}`}>{c.pinned && <><span aria-hidden="true">▲ </span><span className="sr-only">{say('ui.pinned')}: </span></>}{c.title}</Go>
            ))}
          </section>
        )}
      </aside>
      <div className="flex-1 min-w-0 min-h-0 flex flex-col">
        {!online && <p role="status" className="bg-warn text-card px-4 py-2 text-center font-medium">{say('ui.reconnecting')}</p>}
        <main id="main" tabIndex={-1} className="flex-1 min-h-0 overflow-y-auto outline-none">
          <Suspense fallback={<Loading />}>{part[1] === 'today' ? <TodayPage tab={part[2]} />
            : part[1] === 'task' && part[2] ? <StoryPage key={part[2]} id={part[2]} />
            : part[1] === 'agents' ? <AgentsPage session={session} />
            : part[1] === 'skills' ? <SkillsPage session={session} />
            : part[1] === 'tools' ? <ToolsPage session={session} />
            : part[1] === 'sees' && part[2] ? <SeesPage key={path} id={part[2]} />
            : part[1] === 'memory' ? <MemoryPage />
            : part[1] === 'you' ? <You key={part[2]} session={session} agent={part[2]} />
            : part[1] === 'connections' ? <ConnectionsPage session={session} tab={part[2]} />
            : part[1] === 'settings' ? <SettingsPage session={session} tab={part[2]} />
            : <ChatPage key={part[1] === 'chat' ? part[2] : 'new' + (part[2] ?? '')} id={part[1] === 'chat' ? part[2] : undefined} agent={part[1] === 'new' ? part[2] : undefined} session={session} chats={chats.data} />}</Suspense>
        </main>
      </div>
    </div>
  )
}

function SignedOut({ error }: { error?: Failure }) {
  return (
    <main className="min-h-full grid place-items-center p-6">
      <div className="max-w-md">
        <img src="/icon.svg" alt="" width="48" height="48" className="mb-5" />
        <h1 className="mb-2">{say('ui.signin_title')}</h1>
        <p className="text-soft mb-4">{say('ui.signin_help')}</p>
        {error && <Problem error={error} />}
      </div>
    </main>
  )
}

function Root() {
  const [session, setSession] = useState<Session>()
  const [error, setError] = useState<Failure>()
  useEffect(() => {
    let signInError: Failure | undefined
    const load = async () => {
      try {
        const s = await api<Session>('GET', '/session')
        setToken(s.token)
        setRegion(s.time_zone, s.currency)
        await speak(s.language)
        setSession(s); setError(undefined)
      } catch (e) {
        setError(signInError ?? (e as Failure))
        if ((e as Failure).status === 401) setSession(undefined)
      }
    }
    const start = async () => {
      if (navigator.language.startsWith('hi')) await speak('hi')
      const link = new URLSearchParams(location.hash.slice(1)).get('sign-in')
      if (link) {
        history.replaceState(null, '', location.pathname)
        await api('POST', '/session', { link }).catch((e) => { signInError = e })
      }
      await load()
      signInError = undefined
    }
    void start()
    const stops = [on('settings.changed', load), on('reload', load)]
    return () => stops.forEach((s) => s())
  }, [])
  if (session) return <App key={session.language} session={session} />
  if (!error) return <Loading />
  return <SignedOut error={error.code === 'sign_in' ? undefined : error} />
}

createRoot(document.getElementById('root')!).render(<StrictMode><Root /></StrictMode>)
