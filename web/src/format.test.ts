import { describe as suite, expect, test } from 'vitest'
import { addDays, clock, describe, monday, money, parseMoney, parseTime, short, signed, weekRange, words } from './format'
import type { Agreement } from './types'

suite('parseTime', () => {
  test.each([
    ['1:30', 90],
    [':45', 45],
    ['0:05', 5],
    ['1.5', 90],
    ['1,5', 90],
    ['.25', 15],
    ['2', 120],
    ['2h', 120],
    ['90m', 90],
    ['45 mins', 45],
    ['1h 30m', 90],
    ['1h30', 90],
    ['1 hour 5 minutes', 65],
  ])('%s', (text, minutes) => expect(parseTime(text)).toBe(minutes))

  test.each(['', 'abc', '1:75', '-1', '1:3', '1h 75m'])('rejects "%s"', (text) => expect(parseTime(text)).toBeNull())
})

test('parseMoney', () => {
  expect(parseMoney('£1,000')).toBe(100000)
  expect(parseMoney('19.99')).toBe(1999)
  expect(parseMoney('0.1')).toBe(10)
  expect(parseMoney('1.999')).toBeNull()
  expect(parseMoney('')).toBeNull()
  expect(parseMoney('-5')).toBeNull()
})

test('lengths of time', () => {
  expect(clock(65)).toBe('1:05')
  expect(clock(-90)).toBe('−1:30')
  expect(short(600)).toBe('10')
  expect(short(-60)).toBe('−1')
  expect(signed(300)).toBe('+5')
  expect(signed(0)).toBe('0')
  expect(words(61)).toBe('1 hour 1 minute')
  expect(words(0)).toBe('0 minutes')
})

test('money', () => expect(money(144000)).toBe('£1,440.00'))

test('dates', () => {
  expect(addDays('2026-02-28', 1)).toBe('2026-03-01')
  expect(monday('2026-03-15')).toBe('2026-03-09') // a Sunday
  expect(monday('2026-03-09')).toBe('2026-03-09')
  expect(weekRange('2026-03-09')).toBe('9 to 15 March')
  expect(weekRange('2026-03-30')).toBe('30 March to 5 April')
})

test('describe uses the terms in force', () => {
  const terms = (from: string, allowanceMinutes: number) => ({ from, allowanceMinutes, monthlyFeePence: 0, overageRatePence: 0 })
  const a = { kind: 'averaged', windowMonths: 3, terms: [terms('2026-01-01', 600), terms('2026-04-01', 900)] } as Agreement
  expect(describe(a, '2026-03-31')).toBe('10 hours a month, averaged over 3 months')
  expect(describe(a, '2026-04-01')).toBe('15 hours a month, averaged over 3 months')
})
