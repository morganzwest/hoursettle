import { expect, test } from 'vitest'
import { difference, readTerms, typed } from './components/terms'
import type { OtherTerms } from './types'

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
