import { describe, expect, test } from 'vitest'
import { canBill, changesOn, formOf, nearlyOver, projectChoices, range, sentBy, submittable, unsaved, type TimeForm } from './time'
import type { Meeting, Project, TimeEntry, WeekPart, WeekView } from './types'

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

describe('changing an entry', () => {
  const entry = (changes: Partial<TimeEntry> = {}): TimeEntry => ({
    id: 5, userId: 2, userName: 'Sam', projectId: 7, projectName: 'Website', clientId: 3, clientName: 'Harbour', agreementName: 'Support',
    workedOn: '2026-03-10', countsIn: '2026-03', minutes: 120, description: 'Wrok', billable: true, locked: false, ...changes,
  })
  const project = (changes: Partial<Project> = {}): Project => ({
    id: 7, name: 'Website', clientId: 3, clientName: 'Harbour', agreementId: 4, agreementName: 'Support', active: true, memberIds: [2], ...changes,
  })
  const elsewhere = project({ id: 8, name: 'Research', clientId: null, clientName: '', agreementId: null, agreementName: '' })

  test('what is sent matches the box, whatever is known of the project', () => {
    for (const billable of [true, false]) {
      const form = { ...formOf(entry({ billable })), description: 'Work' }
      expect(sentBy(form, 120)).toEqual({ projectId: 7, workedOn: '2026-03-10', minutes: 120, description: 'Work', billable })
    }
  })
  test('the page sends nothing else', () => {
    const page = Object.values(import.meta.glob<string>('./pages/WeekPage.vue', { query: '?raw', import: 'default', eager: true }))[0]!
    expect(page).toContain('const body = sentBy(form, minutes)')
  })
  test('its project is named, though it is not in the list or there is no list', () => {
    const website = { value: 7, label: 'Website', hint: 'Harbour' }
    const research = { value: 8, label: 'Research', hint: 'Internal' }
    const form = formOf(entry())
    expect(projectChoices(null, form)).toEqual([website])
    expect(projectChoices([elsewhere], form)).toEqual([website, research])
    expect(projectChoices([elsewhere], { ...form, projectId: 8 })).toEqual([website, research])
    expect(projectChoices([project(), elsewhere], form)).toEqual([website, research])
    expect(projectChoices([elsewhere], { old: null, projectId: 0 })).toEqual([research])
  })
  test('an archived project is there only while it is chosen', () => {
    const archived = project({ active: false })
    expect(projectChoices([archived], formOf(entry())).map((c) => c.value)).toEqual([7])
    expect(projectChoices([archived, elsewhere], { old: null, projectId: 8 }).map((c) => c.value)).toEqual([8])
  })
  test('time for a client can be made billable again after leaving the project', () => {
    const form = formOf(entry({ billable: false, agreementName: '' }))
    expect(canBill([elsewhere], form)).toBe(true)
    expect(canBill([project({ agreementId: null })], form)).toBe(false)
    expect(canBill([], formOf(entry({ clientId: null, billable: false })))).toBe(false)
    expect(canBill([elsewhere], { ...form, projectId: 8 })).toBe(false)
    expect(canBill(null, { old: null, projectId: 0 })).toBe(false)
  })
  test('any change to it counts as unsaved', () => {
    const form = formOf(entry())
    expect(unsaved(form)).toBe(false)
    const changes: Partial<TimeForm>[] = [{ time: '1:30' }, { description: 'Work' }, { projectId: 8 }, { date: '2026-03-11' }, { billable: false }]
    for (const change of changes) expect(unsaved({ ...form, ...change }), JSON.stringify(change)).toBe(true)
  })
  test('new time is unsaved once there is a time or a description, other than those of its meeting', () => {
    const empty: TimeForm = { id: 0, old: null, date: '2026-03-10', time: '', description: '', projectId: 7, billable: true, meeting: '' }
    expect(unsaved(empty)).toBe(false)
    expect(unsaved({ ...empty, date: '2026-03-11', projectId: 8, billable: false })).toBe(false)
    expect(unsaved({ ...empty, time: '1' })).toBe(true)
    expect(unsaved({ ...empty, description: 'Work' })).toBe(true)
    const meeting = { key: 'a', minutes: 30, description: 'Review' } as Meeting
    const form = { ...empty, time: '0:30', description: 'Review', meeting: 'a' }
    expect(unsaved(form, meeting)).toBe(false)
    expect(unsaved({ ...form, time: '0:45' }, meeting)).toBe(true)
  })
  test('changes go on top of what was saved since', () => {
    const now = entry({ workedOn: '2026-03-12', minutes: 60 })
    expect(changesOn(now, { ...formOf(entry()), description: 'Work' })).toEqual({ ...formOf(now), description: 'Work' })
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
