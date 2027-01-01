import { expect, test } from 'vitest'
import { difference, figuresFrom, figuresGiven, readTerms, replacing, typed } from './components/terms'
import { termsAfter } from './format'
import type { Agreement, OtherTerms } from './types'

const agreed: OtherTerms = {
  kind: 'averaged', windowMonths: 3, billOverage: true, carryUnused: true, carryCapMinutes: 300,
  monthlyFeePence: 100000, allowanceMinutes: 600, overageRatePence: 12000,
}

test.each<Partial<OtherTerms>>([
  {},
  { carryCapMinutes: 0 },
  { carryUnused: false, carryCapMinutes: null },
  { monthlyFeePence: 0, overageRatePence: 0, allowanceMinutes: 0 },
  { kind: 'rollover', windowMonths: 1, carryCapMinutes: null },
  { kind: 'payg', windowMonths: 1, carryUnused: false, carryCapMinutes: null, monthlyFeePence: 0, allowanceMinutes: 0 },
])('terms are read as they were filled in: %o', (t) => {
  const terms = { ...agreed, ...t }
  expect(readTerms(typed(terms))).toEqual(terms)
  expect(difference(terms, readTerms(typed(terms)))).toBe('none')
})

test('what it takes to change terms', () => {
  expect(difference(agreed, { ...agreed, allowanceMinutes: 720 })).toBe('figures')
  expect(difference(agreed, { ...agreed, windowMonths: 6 })).toBe('agreement')
})

const from = (date: string, monthlyFeePence: number, allowanceMinutes: number, overageRatePence = 12000) => ({ from: date, monthlyFeePence, allowanceMinutes, overageRatePence })
const changed = { kind: 'monthly', billOverage: true, start: '2026-01-01', end: null, terms: [from('2026-01-01', 100000, 600), from('2027-01-01', 120000, 480, 15000)] } as Agreement

test('new terms start from those in force on their date, not the latest', () => {
  expect(figuresFrom(changed, '2026-12-01', {})).toEqual({ fee: '1000.00', hours: '10', rate: '120.00' })
  expect(figuresFrom(changed, '2026-12-31', {})).toEqual({ fee: '1000.00', hours: '10', rate: '120.00' })
  expect(figuresFrom(changed, '2027-01-01', {})).toEqual({ fee: '1200.00', hours: '8', rate: '150.00' })
})

test('what was typed stays when the date changes, even if it is nothing', () => {
  expect(figuresFrom(changed, '2026-12-01', { hours: '12' })).toEqual({ fee: '1000.00', hours: '12', rate: '120.00' })
  expect(figuresFrom(changed, '2027-01-01', { hours: '12' })).toEqual({ fee: '1200.00', hours: '12', rate: '150.00' })
  expect(figuresFrom(changed, '2027-01-01', { hours: '10' }).hours).toBe('10')
  expect(figuresFrom(changed, '2027-01-01', { fee: '' }).fee).toBe('')
})

test('terms that were tried stay as given, and only where there is a field for them', () => {
  const tried = { ...agreed, kind: 'monthly', monthlyFeePence: 90000, allowanceMinutes: 90, overageRatePence: 11000 } as OtherTerms
  const given = figuresGiven(changed, tried)
  for (const date of ['2026-12-01', '2027-01-01']) expect(figuresFrom(changed, date, given)).toEqual({ fee: '900.00', hours: '1:30', rate: '110.00' })

  const absorbed = { ...changed, billOverage: false }
  expect(figuresFrom(absorbed, '2026-12-01', figuresGiven(absorbed, { ...tried, billOverage: false, overageRatePence: 0 }))).toEqual({ fee: '900.00', hours: '1:30', rate: '120.00' })
  const payg = { ...changed, kind: 'payg' } as Agreement
  expect(figuresGiven(payg, { ...tried, kind: 'payg' })).toEqual({ rate: '110.00' })
  const retainer = { ...changed, kind: 'retainer', billOverage: false } as Agreement
  expect(figuresGiven(retainer, { ...tried, kind: 'retainer' })).toEqual({ fee: '900.00' })
})

test('each figure that would change says what it replaces', () => {
  expect(replacing(changed, '2026-12-01', figuresFrom(changed, '2026-12-01', {}))).toEqual({})
  expect(replacing(changed, '2026-12-01', { fee: '1,000', hours: '10:00', rate: '£120' })).toEqual({})
  const typedIn = { fee: '1200', hours: '12', rate: '' }
  expect(replacing(changed, '2026-12-01', typedIn)).toEqual({ fee: 'Replaces £1,000.00.', hours: 'Replaces 10.', rate: 'Replaces £120.00.' })
  expect(replacing(changed, '2027-01-01', typedIn)).toEqual({ hours: 'Replaces 8.', rate: 'Replaces £150.00.' })
})

test('the terms that take over from new ones', () => {
  expect(termsAfter(changed, '2026-12-01')?.from).toBe('2027-01-01')
  expect(termsAfter(changed, '2027-01-01')).toBeUndefined() // those are replaced
  expect(termsAfter({ ...changed, end: '2026-12-31' }, '2026-12-01')).toBeUndefined() // they never begin
  expect(termsAfter({ ...changed, end: '2027-01-01' }, '2026-12-01')?.from).toBe('2027-01-01')
  const three = { ...changed, terms: [...changed.terms, from('2027-04-01', 130000, 480)] }
  expect(termsAfter(three, '2026-12-01')?.from).toBe('2027-01-01')
})
