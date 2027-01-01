import { useState } from 'react'
import type { Session } from './api'
import { ModelForm } from './models'
import { Chooser } from './settings'
import { say, type Key } from './text'

/** The first start: which AI, the most it may spend, and what it may touch. */
export function Setup({ session, done }: { session: Session; done: () => void }) {
  const [step, setStep] = useState(1)
  const [folder, setFolder] = useState(false)
  const [shared, setShared] = useState('')
  // Only the owner can share folders.
  const next = () => (session.person.role === 'owner' ? setStep(2) : done())
  return (
    <div className="mx-auto w-full max-w-[720px] px-4 sm:px-6 py-10">
      <h1 className="mb-2">{say('ui.setup_title')}</h1>
      <p className="text-soft mb-6">{say('ui.setup_help')}</p>
      <p className="text-sm text-soft" role="status">{say('ui.setup_step', { n: step })}</p>
      {step === 1 ? <>
        <h2 className="mb-1">{say('ui.setup_ai')}</h2>
        <details className="mb-3"><summary className="link min-h-11 inline-flex items-center cursor-pointer">{say('ui.setup_unsure')}</summary>
          <ul className="list-disc ps-5 grid gap-1">{(['ui.setup_unsure_cloud', 'ui.setup_unsure_local', 'ui.setup_unsure_practice'] as Key[]).map((k) => <li key={k}>{say(k)}</li>)}</ul></details>
        <ModelForm first done={next} />
      </> : <>
        <h2 className="mb-3" id="touch">{say('ui.setup_touch')}</h2>
        {shared ? <p role="status" className="card p-4 mb-5 text-good break-all"><span aria-hidden="true">✓ </span>{say('ui.setup_shared', { path: shared })}</p>
          : <div role="radiogroup" aria-labelledby="touch" className="grid gap-2 mb-5">{([[false, 'ui.setup_web', 'ui.setup_web_help'], [true, 'ui.setup_folder', 'ui.setup_folder_help']] as [boolean, Key, Key][]).map(([v, title, help]) => (
            <label key={title} className={`card p-4 flex gap-3 cursor-pointer has-focus-visible:outline-3 outline-mark outline-offset-2 ${folder === v ? '!border-mark bg-mark-wash' : 'hover:border-edge'}`}>
              <input type="radio" name="touch" className="mt-1 size-4 accent-mark outline-none" checked={folder === v} onChange={() => setFolder(v)} />
              <span><span className="block font-medium">{say(title)}</span><span className="block text-soft">{say(help)}</span></span>
            </label>))}</div>}
        {folder && !shared && <div className="card p-4 mb-5"><Chooser people={[]} done={setShared} /></div>}
        <p className="text-soft mb-4">{say('ui.setup_more')}</p>
        {(!folder || shared) && <button className="btn btn-main" onClick={done}>{say('ui.start_talking')}</button>}
      </>}
    </div>
  )
}
