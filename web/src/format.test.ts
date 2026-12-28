import { describe as suite, expect, test } from 'vitest'
import {
  addDays, addMonths, clock, describe, exactly, extra, forecast, lastsUntil, listed, moment, monday, money, parseMoney, parseTime, period, sendings, short, signed, waive, weekRange, words,
} from './format'
import type { Agreement, Forecast, SentEmail } from './types'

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

  test('reads what it shows', () => {
    for (const minutes of [0, 30, 90, 6030, 60000]) expect(parseTime(short(minutes))).toBe(minutes)
  })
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

test('moments are close or dated', () => {
  const now = new Date(2026, 0, 2, 9, 0)
  expect(moment(new Date(2026, 0, 2, 8, 5).toISOString(), now)).toBe('today at 08:05')
  expect(moment(new Date(2026, 0, 1, 23, 59).toISOString(), now)).toBe('yesterday at 23:59')
  expect(moment(new Date(2026, 0, 3, 0, 1).toISOString(), now)).toBe('tomorrow at 00:01')
  expect(moment(new Date(2025, 11, 31, 12, 0).toISOString(), now)).toBe('31 December 2025')
  expect(moment(new Date(2026, 0, 9, 12, 0).toISOString(), now)).toBe('9 January')
})

test('a record always has the time', () => {
  const now = new Date(2026, 0, 2, 9, 0)
  expect(exactly(new Date(2026, 0, 2, 8, 5).toISOString(), now)).toBe('today at 08:05')
  expect(exactly(new Date(2025, 11, 3, 10, 42).toISOString(), now)).toBe('3 December 2025 at 10:42')
})

test('periods and extra hours in words', () => {
  expect([period('2026-03', '2026-03'), period('2026-01', '2026-03'), period('2025-11', '2026-01')]).toEqual(['March 2026', 'January to March 2026', 'November 2025 to January 2026'])
  expect([60, 480, 90, 30].map(extra)).toEqual(['1 extra hour', '8 extra hours', '1 hour 30 minutes extra', '30 minutes extra'])
})

test('hours nobody agreed to are waived first', () => {
  const part = (minutes: number, ratePence: number, agreed: boolean) => ({ minutes, ratePence, amountPence: (minutes * ratePence) / 60, agreed })
  const parts = [part(480, 10000, true), part(120, 12000, false)]
  expect(waive(parts, 0)).toEqual(parts)
  expect(waive(parts, 60)).toEqual([parts[0], part(60, 12000, false)])
  expect(waive(parts, 180)).toEqual([part(420, 10000, true)])
  expect(waive(parts, 9999)).toEqual([])
  expect(waive([part(60, 9999, false)], 50)[0]!.amountPence).toBe(1667) // 1666.5
})

test('lists read as a sentence', () => {
  expect([[], ['a'], ['a', 'b'], ['a', 'b', 'c']].map(listed)).toEqual(['', 'a', 'a and b', 'a, b and c'])
})

test('emails sent together are shown together', () => {
  const email = (id: number, at: string, to: string, status: SentEmail['status'], copy = false): SentEmail => ({ id, at, to, status, copy, kind: 'invoice', sentAt: null })
  const history = [email(5, 'late', 'books@us', 'sent', true), email(4, 'late', 'b', 'sent'), email(3, 'late', 'a', 'failed'), email(1, 'early', 'a', 'sent')]
  const [late, early, ...rest] = sendings(history)
  expect(rest).toEqual([])
  expect([late!.sent, late!.failed, early!.sent].map((l) => l.map((e) => e.to))).toEqual([['b'], ['a'], ['a']])
})

test('addMonths stops at the end of a shorter month', () => {
  expect(addMonths('2026-01-31', 1)).toBe('2026-02-28')
  expect(addMonths('2026-05-01', 12)).toBe('2027-05-01')
})

test('how long hours last', () => {
  expect(lastsUntil('2026-01-01', 3)).toBe('2026-03-31')
  expect(lastsUntil('2026-08-31', 3)).toBe('2026-11-30')
  expect(lastsUntil('2026-08-30', 6)).toBe('2027-02-28')
  expect(lastsUntil('2026-02-28', 12)).toBe('2027-02-27')
})

suite('forecast', () => {
  const say = (f: Partial<Forecast>) => forecast({ state: 'over', minutes: 0, already: false, workedMinutes: 0, days: 0, ...f }, '2026-06-01')
  test.each<[Partial<Forecast>, string]>([
    [{ minutes: 360, until: '2026-06-30' }, 'At this pace, about 6 hours over by the end of June.'],
    [{ state: 'agreed', minutes: 360, extraMinutes: 480, until: '2026-06-30' }, 'At this pace, about 6 hours of the 8 extra hours agreed will be used by the end of June.'],
    [{ minutes: 120, extraMinutes: 480, until: '2026-06-30' }, 'At this pace, about 2 hours over by the end of June, besides the 8 extra hours agreed.'],
    [{ minutes: 60, until: '2026-06-12' }, 'At this pace, about 1 hour over by 12 June.'],
    [{ minutes: 600, already: true, until: '2026-06-30' }, 'Already over. At this pace, about 10 hours over in all by the end of June.'],
    [{ minutes: 600, already: true, extraMinutes: 360, until: '2026-06-30' }, 'Already over. At this pace, about 10 hours over by the end of June, besides the 6 extra hours agreed.'],
    [{ state: 'spare', minutes: 120, until: '2026-06-30' }, 'At this pace, about 2 hours to spare by the end of June.'],
    [{ state: 'target', until: '2026-06-30' }, 'At this pace, close to the hours agreed by the end of June.'],
    [{ state: 'early', from: '2026-06-09' }, 'Too early to say. Look again from 9 June.'],
    [{ state: 'little' }, 'Too little work so far to say where this is heading.'],
    [{ state: 'lasts', until: '2027-01-14' }, 'At this pace, they last until about 14 January 2027.'],
    [{ state: 'expires', minutes: 300, until: '2026-12-31' }, 'At this pace, about 5 hours will not be used by 31 December, when they expire.'],
    [{ state: 'long' }, 'At this pace, they last more than a year.'],
  ])('%o', (f, text) => expect(say(f)).toBe(text))
})
