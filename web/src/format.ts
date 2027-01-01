import type { Agreement, Forecast, Kind, NoAnswer, Part, SentEmail } from './types'

const pounds = new Intl.NumberFormat('en-GB', { style: 'currency', currency: 'GBP' })

const wholePounds = new Intl.NumberFormat('en-GB', { style: 'currency', currency: 'GBP', maximumFractionDigits: 0 })

export const money = (pence: number) => pounds.format(pence / 100).replace('-', '−')

/** An amount in the smallest unit of any currency, such as usd. */
export function amountIn(amount: number, currency: string): string {
  const format = new Intl.NumberFormat('en-GB', { style: 'currency', currency })
  return format.format(amount / 10 ** (format.resolvedOptions().maximumFractionDigits ?? 2))
}

/** Without pennies, for totals at a glance. */
export const roughMoney = (pence: number) => wholePounds.format(pence / 100)

/** Whole minutes as a clock: 90 is 1:30. */
export function clock(minutes: number): string {
  const m = Math.abs(minutes)
  return `${minutes < 0 ? '−' : ''}${Math.floor(m / 60)}:${String(m % 60).padStart(2, '0')}`
}

/** As few characters as possible, for tables and charts: 600 is 10, 90 is 1:30. */
export function short(minutes: number): string {
  return minutes % 60 === 0 ? String(minutes / 60).replace('-', '−') : clock(minutes)
}

/** With a sign, for differences: 300 is +5. */
export const signed = (minutes: number) => (minutes > 0 ? '+' : '') + short(minutes)

/** In words: 90 is 1 hour 30 minutes. */
export function words(minutes: number): string {
  const count = (n: number, unit: string) => `${n.toLocaleString('en-GB')} ${unit}${n === 1 ? '' : 's'}`
  const h = Math.floor(minutes / 60)
  const m = minutes % 60
  if (h === 0) return count(m, 'minute')
  return count(h, 'hour') + (m ? ' ' + count(m, 'minute') : '')
}

/** Hours that could be a thousand or so, or one and a bit: 1,250. */
const unclear = /^([1-9]\d{0,2}),(\d{3})(?:\s*h(?:rs?|ours?)?)?$/

/**
 * Reads a length of time the way people type it: 1:30, 1.5, 1,5, 1h 30m, 90m, 2.
 * Returns whole minutes, or null if it makes no sense or could mean two things.
 * The import reads commas the same way, in internal/csvfile.
 */
export function parseTime(text: string): number | null {
  let t = text.trim().toLowerCase()
  if (unclear.test(t)) return null
  // Beside a dot, or another comma, it can only separate thousands.
  t = /^[1-9]\d{0,2}(,\d{3})+(\.\d+)?\s*(h(rs?|ours?)?)?$/.test(t) ? t.replaceAll(',', '') : t.replace(',', '.')
  let minutes: number
  let m: RegExpMatchArray | null
  if ((m = t.match(/^(\d*):([0-5]\d)$/))) minutes = Number(m[1]) * 60 + Number(m[2])
  else if ((m = t.match(/^(\d+)\s*m(?:ins?|inutes?)?$/))) minutes = Number(m[1])
  else if ((m = t.match(/^(\d*\.?\d+)\s*(?:h(?:rs?|ours?)?)?$/))) minutes = Number(m[1]) * 60
  else if ((m = t.match(/^(\d+)\s*h(?:rs?|ours?)?\s*([0-5]?\d)\s*(?:m(?:ins?|inutes?)?)?$/)))
    minutes = Number(m[1]) * 60 + Number(m[2])
  else return null
  return Math.round(minutes)
}

/** What to add to a message about a time, if it could mean two things. */
export function timeHint(text: string): string {
  const t = text.trim()
  const m = t.toLowerCase().match(unclear)
  return m ? ` ${t} could mean ${m[1]}${m[2]} or ${Number(`${m[1]}.${m[2]}`)}. Write the one you mean, without a comma.` : ''
}

/**
 * Reads pounds as typed, with or without £, and with commas or spaces only
 * where they separate thousands. Returns pence or null.
 */
export function parseMoney(text: string): number | null {
  const t = text.trim().replace(/^£\s*|\s*£$/g, '')
  if (!/^(\d+|[1-9]\d{0,2}((,\d{3})+|(\s\d{3})+))(\.\d{1,2})?$/.test(t)) return null
  return Math.round(Number(t.replace(/[,\s]/g, '')) * 100)
}

/** What to add to a message about money, if it was refused for its commas, dots or spaces. */
export const moneyHint = (text: string) =>
  parseMoney(text) === null && /[.,\s]\d|\d£\d/.test(text.trim()) ? ' Use commas only between thousands, and a dot before the pence, like 1,234.56.' : ''

// Dates stay as text, and are only ever handled in UTC, so that no time zone
// can move one to a different day.

const utc = (date: string) => new Date(`${date.length === 7 ? date + '-01' : date}T00:00:00Z`)
const show = (date: string, options: Intl.DateTimeFormatOptions) =>
  new Intl.DateTimeFormat('en-GB', { ...options, timeZone: 'UTC' }).format(utc(date))

export const longDate = (d: string) => show(d, { day: 'numeric', month: 'long', year: 'numeric' })
export const mediumDate = (d: string) => show(d, { day: 'numeric', month: 'short', year: 'numeric' })
export const dayMonth = (d: string) => show(d, { day: 'numeric', month: 'long' })
export const dayNumber = (d: string) => Number(d.slice(8))
export const weekday = (d: string) => show(d, { weekday: 'long' })
export const shortDate = (d: string) => show(d, { day: 'numeric', month: 'short' })
export const shortWeekday = (d: string) => show(d, { weekday: 'short' })
export const longMonth = (m: string) => show(m, { month: 'long', year: 'numeric' })
export const monthName = (m: string) => show(m, { month: 'long' })
export const shortMonth = (m: string) => show(m, { month: 'short' })

export function addDays(date: string, n: number): string {
  const d = utc(date)
  d.setUTCDate(d.getUTCDate() + n)
  return d.toISOString().slice(0, 10)
}

/** The same day some months away, or the last day of that month if it is shorter. */
export function addMonths(date: string, n: number): string {
  const last = monthRange(date, n)[1]
  return last.slice(0, 8) + (date.slice(8) < last.slice(8) ? date.slice(8) : last.slice(8))
}

/** The Monday of the week containing a date. */
/** The last of a number of months from a date. Three months from 31 August end on 30 November. */
export function lastsUntil(from: string, months: number): string {
  const until = addMonths(from, months)
  return until.slice(8) === from.slice(8) ? addDays(until, -1) : until
}

export const monday = (date: string) => addDays(date, -((utc(date).getUTCDay() + 6) % 7))

/** The first and last days of the month a date is in, or of one some months away. */
export function monthRange(date: string, away = 0, length = 1): [string, string] {
  const [year, month] = date.split('-').map(Number) as [number, number]
  const day = (m: number, d: number) => new Date(Date.UTC(year, m, d)).toISOString().slice(0, 10)
  return [day(month - 1 + away, 1), day(month - 1 + away + length, 0)]
}

const clockTime = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit' })

/** A moment in the reader's own time, such as "today at 10:42" or "3 March". */
export function moment(at: string, now = new Date()): string {
  const then = new Date(at)
  const days = Math.round((new Date(now).setHours(0, 0, 0, 0) - new Date(then).setHours(0, 0, 0, 0)) / 86_400_000)
  const time = clockTime.format(then)
  if (days === 0) return `today at ${time}`
  if (days === 1) return `yesterday at ${time}`
  if (days === -1) return `tomorrow at ${time}`
  return then.toLocaleDateString('en-GB', { day: 'numeric', month: 'long', ...(then.getFullYear() !== now.getFullYear() && { year: 'numeric' }) })
}

/** Like moment, but always with the time, for a record of what happened. */
export const exactly = (at: string, now = new Date()) => {
  const said = moment(at, now)
  return said.includes(' at ') ? said : `${said} at ${clockTime.format(new Date(at))}`
}

/** Some months in a row, such as "January to March 2026". */
export function period(first: string, last: string): string {
  if (first === last) return longMonth(first)
  return `${first.slice(0, 4) === last.slice(0, 4) ? monthName(first) : longMonth(first)} to ${longMonth(last)}`
}

/** Hours beyond those included: "8 extra hours", or "1 hour 30 minutes extra". */
export const extra = (minutes: number) => (minutes % 60 ? `${words(minutes)} extra` : words(minutes).replace(' ', ' extra '))

/** What is left to bill once some time is waived. The hours nobody agreed to go first. */
export function waive(parts: Part[], minutes: number): Part[] {
  const out = [...parts].reverse().map((p) => {
    const off = Math.min(minutes, p.minutes)
    minutes -= off
    return off ? { ...p, minutes: p.minutes - off, amountPence: Math.floor(((p.minutes - off) * p.ratePence + 30) / 60) } : p
  })
  return out.reverse().filter((p) => p.minutes)
}

/** Today where the person is, not in UTC. */
export function today(): string {
  const d = new Date()
  const two = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`
}

export function weekRange(from: string): string {
  const to = addDays(from, 6)
  if (from.slice(0, 7) === to.slice(0, 7)) return `${dayNumber(from)} to ${dayMonth(to)}`
  return `${dayMonth(from)} to ${dayMonth(to)}`
}

/** The same, where there is little room. */
export function shortWeekRange(from: string): string {
  const to = addDays(from, 6)
  return `${from.slice(0, 7) === to.slice(0, 7) ? dayNumber(from) : shortDate(from)} to ${shortDate(to)}`
}

export const invoiceNumber = (n: number) => String(n).padStart(4, '0')

/** Basis points as 20% or 12.5%. */
export const percent = (basisPoints: number) => `${basisPoints / 100}%`

/** Reads a percentage as typed. Returns basis points or null. */
export function parsePercent(text: string): number | null {
  const t = text.trim().replace(/\s*%$/, '')
  return /^\d+(\.\d{1,2})?$/.test(t) ? Math.round(Number(t) * 100) : null
}

/** Everything sent about an invoice in one go, newest first. Copies for the company are left out. */
export function sendings(emails: SentEmail[]) {
  const times = [...new Set(emails.filter((e) => !e.copy).map((e) => e.at))]
  return times.map((at) => {
    const all = emails.filter((e) => e.at === at && !e.copy).reverse()
    const those = (status: SentEmail['status']) => all.filter((e) => e.status === status)
    return { at, kind: all[0]!.kind, sent: those('sent'), waiting: those('waiting'), failed: those('failed') }
  })
}

/** Words in a row: "a, b and c". */
export const listed = (words: string[]) => (words.length < 2 ? words.join('') : `${words.slice(0, -1).join(', ')} and ${words.at(-1)}`)

/** A date to come, with its year only if that is another one. */
export const comingDate = (d: string, now = today()) => (d.slice(0, 4) === now.slice(0, 4) ? dayMonth(d) : longDate(d))

/** What a forecast says. It is only ever about right, and says so. */
export function forecast(f: Forecast, now = today()): string {
  const by = f.until && (f.until === monthRange(f.until)[1] && f.state !== 'expires' && f.state !== 'lasts' ? `the end of ${monthName(f.until)}` : comingDate(f.until, now))
  switch (f.state) {
    case 'early':
      return `Too early to say. Look again from ${comingDate(f.from!, now)}.`
    case 'little':
      return 'Too little work so far to say where this is heading.'
    case 'agreed':
      return `At this pace, about ${words(f.minutes)} of the ${extra(f.extraMinutes!)} agreed will be used by ${by}.`
    case 'over':
      if (f.extraMinutes) return `${f.already ? 'Already over. ' : ''}At this pace, about ${words(f.minutes)} over by ${by}, besides the ${extra(f.extraMinutes)} agreed.`
      return f.already ? `Already over. At this pace, about ${words(f.minutes)} over in all by ${by}.` : `At this pace, about ${words(f.minutes)} over by ${by}.`
    case 'spare':
      return `At this pace, about ${words(f.minutes)} to spare by ${by}.`
    case 'target':
      return `At this pace, close to the hours agreed by ${by}.`
    case 'lasts':
      return `At this pace, they last until about ${by}.`
    case 'expires':
      return `At this pace, about ${words(f.minutes)} will not be used by ${by}, when they expire.`
    case 'long':
      return 'At this pace, they last more than a year.'
  }
}

/** The terms in force on a date. */
export const termsOn = (a: Agreement, date: string) => a.terms.findLast((t) => t.from <= date) ?? a.terms[0]!

/** The terms that take over from those in force on a date, unless the agreement ends first. */
export const termsAfter = (a: Agreement, date: string) => a.terms.find((t) => t.from > date && (!a.end || t.from <= a.end))

/** An agreement in one line, such as "10 hours a month, averaged over 3 months". */
export const describe = (a: Agreement, on = today()) => describeKind({ ...a, allowanceMinutes: termsOn(a, on).allowanceMinutes })

export function describeKind(a: { kind: Kind; allowanceMinutes: number; windowMonths: number }): string {
  const allowance = `${words(a.allowanceMinutes)} a month`
  switch (a.kind) {
    case 'payg':
      return 'Pay as you go'
    case 'retainer':
      return 'Fixed retainer'
    case 'monthly':
      return allowance
    case 'rollover':
      return `${allowance}, unused hours carry`
    case 'averaged':
      return `${allowance}, averaged over ${a.windowMonths} months`
    case 'fixed':
      return 'Fixed price'
    case 'prepaid':
      return 'Prepaid hours'
  }
}

/** Whether the agreement has an allowance to be over or under. */
export const hasAllowance = (a: Agreement) =>
  a.kind === 'monthly' || a.kind === 'rollover' || a.kind === 'averaged'

/** Up to two letters to stand for a person or a company. */
export const initials = (name: string) =>
  name
    .split(/\s+/)
    .filter(Boolean)
    .map((w) => w[0]!)
    .filter((_, i, all) => i === 0 || i === all.length - 1)
    .join('')
    .toUpperCase()

/** Why a client cannot answer a request for extra hours. */
export const noAnswer = (client: string, why: NoAnswer) =>
  ({
    company: 'The client portal is off',
    client: `The client portal is off for ${client}`,
    nobody: `Nobody at ${client} is invited to the client portal`,
    invited: `Nobody at ${client} has accepted their invite to the client portal`,
  })[why] + ', so nobody can answer.'
