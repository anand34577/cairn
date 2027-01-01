import en from '../../internal/text/en.json'

export type Key = keyof typeof en
let words: Record<string, string> = en
export let language = 'en'

export async function speak(lang: string) {
  words = lang === 'hi' ? { ...en, ...(await import('../../internal/text/hi.json')).default } : en
  language = lang
  document.documentElement.lang = lang
}

export function say(key: Key, args: Record<string, string | number> = {}): string {
  return words[key].replace(/\{(\w+)\}/g, (all, k: string) => (k in args ? String(args[k]) : all))
}

/** For codes that come from the server. */
export function sayCode(group: 'reason' | 'error', code: string): string {
  return words[`${group}.${code}`] ?? words[`${group}.internal`]
}

/** For names that may be unknown here, such as an ability of a connected service. */
export function sayName(group: 'ability' | 'field' | 'proof' | 'rule' | 'answer' | 'role' | 'origin' | 'skill_warn' | 'part' | 'purpose', name: string): string {
  return words[`${group}.${name}`] ?? name
}

let zone: string | undefined
let currency = 'USD'
export function setRegion(timeZone: string, money: string) {
  zone = timeZone || undefined
  currency = money
}

const locale = () => (language === 'hi' ? 'hi-IN' : navigator.language.startsWith('en') ? navigator.language : 'en')

/** Amounts are millionths. Small ones keep enough digits to never look like zero. */
export function money(micros: number): string {
  const v = micros / 1e6
  const digits = v === 0 || v >= 0.1 ? 2 : v >= 0.001 ? 3 : 5
  return new Intl.NumberFormat(locale(), { style: 'currency', currency, minimumFractionDigits: 2, maximumFractionDigits: digits }).format(v)
}
export const count = (n: number) => new Intl.NumberFormat(locale()).format(n)
export function seconds(ms: number): string {
  if (ms >= 60_000) return new Intl.NumberFormat(locale(), { style: 'unit', unit: 'minute', maximumFractionDigits: 1 }).format(ms / 60_000)
  return new Intl.NumberFormat(locale(), { style: 'unit', unit: 'second', maximumFractionDigits: ms < 10_000 ? 1 : 0 }).format(ms / 1000)
}
export const clock = (ms: number) => new Intl.DateTimeFormat(locale(), { timeStyle: 'short', timeZone: zone }).format(ms)
export const size = (bytes: number) => new Intl.NumberFormat(locale(), { style: 'unit', unit: bytes < 1e6 ? 'kilobyte' : 'megabyte', maximumFractionDigits: bytes < 1e7 && bytes >= 1e6 ? 1 : 0 }).format(Math.max(1, bytes / (bytes < 1e6 ? 1e3 : 1e6)))
export function when(ms: number): string {
  const day = (t: number) => new Intl.DateTimeFormat('en-CA', { timeZone: zone }).format(t)
  if (day(ms) === day(Date.now())) return clock(ms)
  return new Intl.DateTimeFormat(locale(), { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit', timeZone: zone }).format(ms)
}
