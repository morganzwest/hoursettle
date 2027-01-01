import { ApiError } from '../api'
import { money, moneyHint, parseMoney, parseTime, short, termsOn, timeHint, today } from '../format'
import type { Agreement, Kind, OtherTerms, Terms } from '../types'
import type { Option } from './options'

// Monthly terms as they are typed, for a new agreement and for trying others.

export interface TermsForm {
  kind: Kind
  hours: string
  fee: string
  rate: string
  windowMonths: number
  billOverage: boolean
  unused: 'expire' | 'carry' | 'cap'
  cap: string
}

export const kinds: { kind: Kind; name: string; about: string }[] = [
  { kind: 'averaged', name: 'Averaged hours', about: 'Busy and quiet months cancel out, and only the difference is billed.' },
  { kind: 'monthly', name: 'Monthly hours', about: 'A set number of hours. Each month stands alone.' },
  { kind: 'rollover', name: 'Rollover hours', about: 'Unused hours move into the next month.' },
  { kind: 'prepaid', name: 'Prepaid hours', about: 'Bought up front, and used until they run out.' },
  { kind: 'payg', name: 'Pay as you go', about: 'Every hour is billed.' },
  { kind: 'retainer', name: 'Fixed retainer', about: 'The same fee every month, however long it takes.' },
]

/** How long prepaid hours can last. */
export const lasting: Option<number | null>[] = [{ value: null, label: 'No limit' }, ...[3, 6, 12, 24].map((n) => ({ value: n, label: `${n} months` }))]

/** Whether a kind of monthly terms has a number of hours. */
const limited = (kind: Kind) => ['averaged', 'monthly', 'rollover'].includes(kind)

/** Which fields a kind of agreement has. */
export function fieldsOf(f: Pick<TermsForm, 'kind' | 'billOverage'>) {
  const hours = limited(f.kind)
  return {
    hours,
    fee: hours || f.kind === 'retainer',
    rate: f.kind === 'payg' || (hours && f.billOverage),
    carry: f.kind === 'averaged' || f.kind === 'rollover',
  }
}

/** Reads a field, or stops with a message about it. */
export function need(value: number | null, message: string): number {
  if (value === null) throw new ApiError(0, message)
  return value
}

export function readTerms(f: TermsForm): OtherTerms {
  const has = fieldsOf(f)
  const carrying = f.kind === 'rollover' || (f.kind === 'averaged' && f.unused !== 'expire')
  return {
    kind: f.kind,
    windowMonths: f.kind === 'averaged' ? f.windowMonths : 1,
    billOverage: f.billOverage,
    carryUnused: carrying,
    carryCapMinutes: carrying && f.unused === 'cap' ? need(parseTime(f.cap), 'Enter the cap in hours, like 5.' + timeHint(f.cap)) : null,
    monthlyFeePence: has.fee ? need(parseMoney(f.fee), 'Enter the monthly fee in pounds, like 1000.' + moneyHint(f.fee)) : 0,
    allowanceMinutes: has.hours ? need(parseTime(f.hours), 'Enter the hours a month, like 10.' + timeHint(f.hours)) : 0,
    overageRatePence: has.rate ? need(parseMoney(f.rate), 'Enter the hourly rate in pounds, like 100.' + moneyHint(f.rate)) : 0,
  }
}

export const poundsTyped = (pence: number) => (pence / 100).toFixed(2)

/** Fills the form in. What does not apply to this kind is left ready for others. */
export const typed = (t: OtherTerms): TermsForm => ({
  kind: t.kind,
  hours: t.allowanceMinutes || limited(t.kind) ? short(t.allowanceMinutes) : '10',
  fee: t.monthlyFeePence || t.kind !== 'payg' ? poundsTyped(t.monthlyFeePence) : '',
  rate: t.overageRatePence || t.kind === 'payg' || (t.billOverage && limited(t.kind)) ? poundsTyped(t.overageRatePence) : '',
  windowMonths: t.windowMonths > 1 ? t.windowMonths : 3,
  billOverage: t.billOverage || !limited(t.kind),
  unused: !t.carryUnused ? 'expire' : t.carryCapMinutes === null ? 'carry' : 'cap',
  cap: short(t.carryCapMinutes ?? 300),
})

/** The figures that can change during an agreement, as they are typed. */
export type Figures = Pick<TermsForm, 'fee' | 'hours' | 'rate'>

const figures = (t: Omit<Terms, 'from'>): Figures => ({ fee: poundsTyped(t.monthlyFeePence), hours: short(t.allowanceMinutes), rate: poundsTyped(t.overageRatePence) })

/** Those of some terms that an agreement has a field for. The rest stay as they are. */
export function figuresGiven(a: Agreement, t: OtherTerms): Partial<Figures> {
  const has = fieldsOf(a)
  const { fee, hours, rate } = figures(t)
  return { ...(has.fee && { fee }), ...(has.hours && { hours }), ...(has.rate && { rate }) }
}

/** New terms from a date: what was typed or given, and otherwise what is in force on that date. */
export const figuresFrom = (a: Agreement, date: string, own: Partial<Figures>): Figures => ({ ...figures(termsOn(a, date)), ...own })

/** What to say beside each figure that differs from the one in force on a date. */
export function replacing(a: Agreement, date: string, f: Figures): Partial<Figures> {
  const now = termsOn(a, date)
  return {
    fee: parseMoney(f.fee) === now.monthlyFeePence ? undefined : `Replaces ${money(now.monthlyFeePence)}.`,
    hours: parseTime(f.hours) === now.allowanceMinutes ? undefined : `Replaces ${short(now.allowanceMinutes)}.`,
    rate: parseMoney(f.rate) === now.overageRatePence ? undefined : `Replaces ${money(now.overageRatePence)}.`,
  }
}

/** An agreement's terms as they are now. */
export function agreedTerms(a: Agreement): OtherTerms {
  const { monthlyFeePence, allowanceMinutes, overageRatePence } = termsOn(a, today())
  const { kind, windowMonths, billOverage, carryUnused, carryCapMinutes } = a
  return { kind, windowMonths, billOverage, carryUnused, carryCapMinutes, monthlyFeePence, allowanceMinutes, overageRatePence }
}

/**
 * What it takes to move from one set of terms to another. The fee, hours and
 * rate can change during an agreement, and the rest cannot.
 */
export function difference(from: OtherTerms, to: OtherTerms): 'none' | 'figures' | 'agreement' {
  const hours = limited(to.kind)
  const fixed: (keyof OtherTerms)[] = ['kind', 'windowMonths', 'carryUnused', 'carryCapMinutes']
  if (hours) fixed.push('billOverage')
  if (fixed.some((k) => from[k] !== to[k])) return 'agreement'
  const figures: (keyof OtherTerms)[] = ['monthlyFeePence', 'allowanceMinutes', 'overageRatePence']
  return figures.some((k) => from[k] !== to[k]) ? 'figures' : 'none'
}
