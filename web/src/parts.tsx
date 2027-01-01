import * as Dialog from '@radix-ui/react-dialog'
import { useEffect, useId, useRef, useState, type MouseEvent, type ReactNode } from 'react'
import type { Failure, Proof as ProofName, Step, Task } from './api'
import { money, say, sayCode, sayName } from './text'

// ---- Moving between pages ----

export function go(to: string) {
  if (to !== location.pathname) history.pushState(null, '', to)
  dispatchEvent(new PopStateEvent('popstate'))
}
export function usePath() {
  const [path, setPath] = useState(location.pathname)
  useEffect(() => {
    const f = () => setPath(location.pathname)
    addEventListener('popstate', f)
    return () => removeEventListener('popstate', f)
  }, [])
  return path
}
export function Go({ to, children, ...rest }: { to: string; children: ReactNode; className?: string; 'aria-current'?: 'page' }) {
  const click = (e: MouseEvent) => {
    if (e.ctrlKey || e.metaKey || e.shiftKey || e.button !== 0) return
    e.preventDefault()
    go(to)
  }
  return <a href={to} onClick={click} {...rest}>{children}</a>
}

// ---- The cairn: one stone for each step ----

export const took = (s: Step) => Math.max(0, (s.finished_at ?? Date.now()) - (s.started_at ?? Date.now()))
const paint: Record<Step['state'], string> = { proposed: 'var(--edge)', waiting: 'var(--edge)', done: 'var(--mark)', failed: 'var(--bad)', refused: 'var(--bad)', unknown: 'var(--warn)', starting: 'var(--edge)' }

/** Width shows the share of time, on a square-root scale so short steps stay visible. */
export function stoneWidth(step: Step, all: Step[], most: number) {
  const longest = Math.max(1, ...all.map(took))
  return Math.round(most * (0.35 + 0.65 * Math.sqrt(took(step) / longest)))
}
const open = (s: Step) => s.state === 'starting' || s.state === 'waiting' || s.state === 'proposed'
export function Stone({ step, width }: { step: Step; width: number }) {
  return (
    <svg width={width} height="22" viewBox={`0 0 ${width} 22`} aria-hidden="true" className={open(step) ? 'settle' : ''}>
      <rect x="1" y="1" width={width - 2} height="20" rx="10" fill={paint[step.state]} />
      {step.state !== 'done' && !open(step) && <path d={`M${width / 2 - 6} 14 l4 -6 l4 5 l4 -5`} fill="none" stroke="var(--card)" strokeWidth="2" />}
    </svg>
  )
}
export function Working() {
  return (
    <svg width="28" height="24" viewBox="0 0 28 24" aria-hidden="true" fill="var(--mark)">
      <rect className="settle" x="1" y="17" width="26" height="6" rx="3" />
      <rect className="settle" x="4" y="9" width="19" height="6" rx="3" />
      <rect className="settle" x="9" y="1" width="11" height="6" rx="3" />
    </svg>
  )
}

// ---- Words for results ----

export function Outcome({ task }: { task: Task }) {
  const [mark, word, tone] =
    task.state === 'queued' ? ['○', say('ui.state_queued'), 'text-soft']
    : task.state === 'working' ? ['◌', say('ui.state_working'), 'text-mark']
    : task.state === 'waiting' ? ['◔', say('ui.state_waiting'), 'text-warn']
    : task.outcome === 'done' ? ['✓', say('ui.outcome_done'), 'text-good']
    : task.outcome === 'partly_done' ? ['◐', say('ui.outcome_partly_done'), 'text-warn']
    : task.outcome === 'stopped' ? ['■', say('ui.outcome_stopped'), 'text-soft']
    : ['✕', say('ui.outcome_failed'), 'text-bad']
  return <span className={`${tone} font-medium whitespace-nowrap`}><span aria-hidden="true">{mark} </span>{word}</span>
}
const proofs: Record<ProofName, [string, string]> = { checked: ['✓', 'text-good'], confirmed: ['✓', 'text-good'], not_checked: ['?', 'text-warn'], did_not_work: ['✕', 'text-bad'], unknown: ['!', 'text-warn'] }
export function Proof({ proof }: { proof: ProofName }) {
  return <span className={`${proofs[proof][1]} font-medium whitespace-nowrap`}><span aria-hidden="true">{proofs[proof][0]} </span>{sayName('proof', proof)}</span>
}
export function cost(t: Task): string {
  if (!t.price_known) return say('ui.price_unknown')
  if (t.cost === 0) return t.state === 'finished' && t.outcome === 'done' ? say('ui.free') : money(0)
  return t.cost_is_most ? say('ui.up_to', { amount: money(t.cost) }) : money(t.cost)
}
export const place = (d: string) => (d === 'local' ? say('ui.data_local') : d)

// ---- States every page has ----

export function Loading() {
  return <p role="status" className="flex items-center gap-3 text-soft p-6"><Working />{say('ui.loading')}</p>
}
export function Problem({ error, retry }: { error: Failure; retry?: () => void }) {
  return (
    <div role="alert" className="card p-4 border-s-4 border-s-bad">
      <p className="font-medium">{error.message || sayCode('error', error.code)}</p>
      <p className="text-soft">{error.next || sayCode('error', error.code + '.next')}</p>
      {error.details && <p className="text-sm text-soft font-mono mt-1 break-all">{error.details}</p>}
      {retry && <button className="btn mt-3" onClick={retry}>{say('ui.try_again')}</button>}
    </div>
  )
}
/** Runs one change at a time and keeps its problem. */
export function useAct(then?: () => unknown) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<Failure>()
  const act = async (fn: () => Promise<unknown>) => {
    setBusy(true); setError(undefined)
    try { await fn(); await then?.(); return true } catch (e) { setError(e as Failure); return false } finally { setBusy(false) }
  }
  return { act, busy, error, problem: error && <div className="my-3"><Problem error={error} /></div>, setError }
}
export function Modal({ open, close, title, help, wide, children }: { open: boolean; close: () => void; title: string; help?: string; wide?: boolean; children: ReactNode }) {
  return (
    <Dialog.Root open={open} onOpenChange={(o) => { if (!o) close() }}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 bg-black/50 z-10" />
        <Dialog.Content {...(help ? {} : { 'aria-describedby': undefined })} className={`fixed z-20 inset-x-3 top-1/2 -translate-y-1/2 max-h-[92dvh] mx-auto card p-4 sm:p-6 overflow-y-auto ${wide ? 'max-w-3xl' : 'max-w-lg'}`}>
          <div className="flex items-start justify-between gap-4 mb-4">
            <div><Dialog.Title className="text-xl font-semibold">{title}</Dialog.Title>{help && <Dialog.Description className="text-soft">{help}</Dialog.Description>}</div>
            <Dialog.Close className="btn">{say('ui.close')}</Dialog.Close>
          </div>
          {children}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
/** A button that asks once more before something that cannot be taken back. */
export function Sure({ label, title, help, yes, quiet, disabled }: { label: string; title: string; help: string; yes: () => unknown; quiet?: boolean; disabled?: boolean }) {
  const [open, setOpen] = useState(false)
  return <>
    <button type="button" className={quiet ? 'btn btn-quiet' : 'btn'} disabled={disabled} onClick={() => setOpen(true)}>{label}</button>
    <Modal open={open} close={() => setOpen(false)} title={title} help={help}>
      <div className="flex gap-2"><button className="btn btn-main" onClick={() => { setOpen(false); void yes() }}>{label}</button><button className="btn" onClick={() => setOpen(false)}>{say('ui.cancel')}</button></div>
    </Modal>
  </>
}
export function Tabs({ list, label }: { list: [path: string, name: string][]; label: string }) {
  const path = usePath()
  const bar = useRef<HTMLElement>(null)
  useEffect(() => { // on a phone the chosen tab may be out of sight
    const now = bar.current?.querySelector<HTMLElement>('[aria-current]')
    if (now) bar.current!.scrollLeft = now.offsetLeft - bar.current!.offsetLeft - 40
  }, [path])
  return (
    <nav ref={bar} aria-label={label} className="flex gap-1 border-b border-line mb-6 overflow-x-auto overflow-y-hidden">
      {list.map(([to, name]) => <Go key={to} to={to} aria-current={path === to ? 'page' : undefined}
        className={`min-h-11 px-3 inline-flex items-center whitespace-nowrap border-b-2 -mb-px ${path === to ? 'border-mark font-semibold' : 'border-transparent text-soft hover:text-ink'}`}>{name}</Go>)}
    </nav>
  )
}
export function Labelled({ label, help, children }: { label: string; help?: string; children: (props: { id: string; 'aria-describedby'?: string }) => ReactNode }) {
  const id = useId()
  return (
    <div className="grid gap-1">
      <label className="font-medium" htmlFor={id}>{label}</label>
      {children({ id, 'aria-describedby': help ? id + 'h' : undefined })}
      {help && <p className="text-sm text-soft" id={id + 'h'}>{help}</p>}
    </div>
  )
}
/** Shows a choice at once, also while the server still saves it. */
function useSoon(on: boolean, set: (on: boolean) => unknown) {
  const [soon, setSoon] = useState<boolean>()
  return { checked: soon ?? on, onChange: async (e: { target: { checked: boolean } }) => {
    const saving = set(e.target.checked)
    if (!(saving instanceof Promise)) return
    setSoon(e.target.checked)
    try { await saving } finally { setSoon(undefined) }
  } }
}
export function Switch({ on, set, name, disabled }: { on: boolean; set: (on: boolean) => unknown; name: string; disabled?: boolean }) {
  const c = useSoon(on, set)
  return <label className="flex items-center gap-2 min-h-11 shrink-0 cursor-pointer"><input type="checkbox" className="size-5 accent-mark" aria-label={say('ui.switch_on', { name })} disabled={disabled} {...c} />{say(c.checked ? 'ui.is_on' : 'ui.is_off')}</label>
}
export function Tick({ on, set, label, help, disabled }: { on: boolean; set: (on: boolean) => unknown; label: string; help?: string; disabled?: boolean }) {
  const c = useSoon(on, set)
  return (
    <label className="flex gap-3 py-1.5 min-h-11 cursor-pointer">
      <input type="checkbox" className="mt-1 size-5 shrink-0 accent-mark" disabled={disabled} {...c} />
      <span className="min-w-0"><span className="block font-medium break-words">{label}</span>{help && <span className="block text-sm text-soft">{help}</span>}</span>
    </label>
  )
}
export function Empty({ title, help, children }: { title: string; help: string; children?: ReactNode }) {
  return <div className="py-6"><p className="font-semibold text-lg">{title}</p><p className="text-soft mb-4">{help}</p>{children}</div>
}
export function Copy({ text, label }: { text: string; label?: string }) {
  const [done, setDone] = useState(false)
  return <button type="button" className="btn" onClick={async () => { await navigator.clipboard.writeText(text); setDone(true); setTimeout(() => setDone(false), 2000) }}>{done ? say('ui.copied') : label ?? say('ui.copy')}</button>
}
export function Page({ title, children, action }: { title: string; children: ReactNode; action?: ReactNode }) {
  useEffect(() => { document.title = `${title} · Cairn` }, [title])
  return (
    <div className="mx-auto w-full max-w-[720px] px-4 sm:px-6 py-6 sm:py-10">
      <div className="flex flex-wrap items-center justify-between gap-3 mb-6"><h1>{title}</h1>{action}</div>
      {children}
    </div>
  )
}
