import { describe, expect, test } from 'vitest'
import { nearlyOver, range, submittable } from './time'
import type { WeekPart, WeekView } from './types'

const part = (first: string, last: string, asked = true): WeekPart => ({
  first, last, asked, needed: true, closed: false, status: 'open', minutes: 0, changed: false, note: '', reason: '', by: '', approvers: [],
})
const week = (...parts: WeekPart[]): WeekView => ({
  approval: true, parts, minutes: 0, expectedMinutes: null, nudged: false, overdue: [],
})
const firsts = (parts: WeekPart[]) => parts.map((p) => p.first)

describe('submittable', () => {
  // Monday 30 March 2026 to Sunday 5 April.
  const both = week(part('2026-03-30', '2026-03-31'), part('2026-04-01', '2026-04-05'))
  test('only the month that is ending, before Friday', () => {
    expect(firsts(submittable(both, '2026-04-02'))).toEqual(['2026-03-30'])
  })
  test('all of it from Friday', () => {
    expect(firsts(submittable(both, '2026-04-03'))).toEqual(['2026-03-30', '2026-04-01'])
  })
  test('nothing that is not asked for', () => {
    expect(submittable(week(part('2026-03-02', '2026-03-08', false)), '2026-03-09')).toEqual([])
  })
})

test('nearlyOver is from Friday, whichever part of the week it is', () => {
  expect(nearlyOver('2026-04-01', '2026-04-02')).toBe(false)
  expect(nearlyOver('2026-04-01', '2026-04-03')).toBe(true)
})

test('range', () => {
  expect(range({ first: '2026-03-02', last: '2026-03-08' })).toBe('2 to 8 March')
  expect(range({ first: '2026-02-23', last: '2026-03-01' })).toBe('23 February to 1 March')
  expect(range({ first: '2026-03-30', last: '2026-03-31' })).toBe('30 to 31 March')
  expect(range({ first: '2026-08-31', last: '2026-08-31' })).toBe('31 August')
})
