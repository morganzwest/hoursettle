import { computed, ref } from 'vue'
import { api } from './api'
import { addDays, clock, dayMonth, monday, today, weekRange } from './format'
import { session } from './session'
import type { Meeting, Project, Session, TimeEntry, TimeFeatures, WeekPart, WeekRef, WeekView } from './types'

const none: TimeFeatures = { approval: false, expected: false, timer: false, calendar: false, approver: false }

/** Which ways to log and check time are on for this person. */
export const features = computed(() => session.value?.time ?? none)

export async function reloadFeatures() {
  session.value = await api.get<Session>('/session')
}

/** Weeks waiting for this person, for the menu. */
export const todo = ref({ mine: 0, approvals: 0 })
let counted = 0
export async function loadTodo() {
  counted = Date.now()
  if (!features.value.approval) {
    todo.value = { mine: 0, approvals: 0 }
    return
  }
  // The menu is no place for an error. Whatever is wrong shows on the page.
  await api.get<typeof todo.value>('/week/todo').then((t) => (todo.value = t), () => {})
}

/** Counts again after a while, for moving from page to page. */
export const refreshTodo = () => void (Date.now() - counted > 30_000 && loadTodo())

/** Goes up when time is logged from outside the page, by the timer. */
export const timeLogged = ref(0)

/** The parts of a week in a list that a button now would submit: all of it from its Friday on, and before that only a month that is ending. */
export function submittable(week: WeekView, now = today()): WeekPart[] {
  const asked = week.parts.filter((p) => p.asked)
  const friday = addDays(monday(week.parts[0]!.first), 4)
  return now >= friday ? asked : asked.slice(0, 1)
}

/** Whether a week is far enough on to say that time is missing. */
export const nearlyOver = (first: string, now = today()) => now >= addDays(monday(first), 4)

export const isPart = (w: WeekRef) => w.last !== addDays(w.first, 6)

/** The days of a week, or of the part of it in one month. */
export function range(w: { first: string; last: string }): string {
  if (w.first === w.last) return dayMonth(w.first)
  return w.first.slice(0, 7) === w.last.slice(0, 7) ? `${Number(w.first.slice(8))} to ${dayMonth(w.last)}` : weekRange(w.first)
}

/** What the form on the board holds. `old` is the entry being changed, or null for new time. */
export interface TimeForm {
  id: number
  old: TimeEntry | null
  date: string
  time: string
  description: string
  projectId: number
  billable: boolean
  meeting: string
}

export const formOf = (e: TimeEntry): TimeForm => ({
  id: e.id, old: e, date: e.workedOn, time: clock(e.minutes), description: e.description, projectId: e.projectId, billable: e.billable, meeting: '',
})

/** Whether two forms hold the same. */
export const sameForm = (a: TimeForm, b: TimeForm) =>
  (['id', 'date', 'time', 'description', 'projectId', 'billable', 'meeting'] as const).every((key) => a[key] === b[key])

/** Whether the form holds something that would be lost. New time starts empty, or as the meeting it is for. */
export function unsaved(form: TimeForm, meeting?: Meeting) {
  if (form.old) return !sameForm(form, formOf(form.old))
  return form.time !== (meeting ? clock(meeting.minutes) : '') || form.description !== (meeting?.description ?? '')
}

/** What was changed in the form, on top of the entry as it is now. The rest of it may have been saved differently since. */
export function changesOn(now: TimeEntry, form: TimeForm): TimeForm {
  const was = formOf(form.old!)
  const changed = Object.entries(form).filter(([key, value]) => value !== was[key as keyof TimeForm])
  return { ...formOf(now), ...Object.fromEntries(changed) }
}

/** What the form sends. Whether it is billable is what the box on screen says, even if nothing is known about the project. */
export const sentBy = (form: TimeForm, minutes: number) => ({
  projectId: form.projectId,
  workedOn: form.date,
  minutes,
  description: form.description,
  billable: form.billable,
  ...(form.meeting && { meeting: form.meeting }),
})

/**
 * The projects to choose from. The one that an entry is on is always there,
 * though the person may have left it, or the list may not have loaded.
 */
export function projectChoices(projects: Project[] | null, { old, projectId }: Pick<TimeForm, 'old' | 'projectId'>) {
  const choices = (projects ?? []).filter((p) => p.active || p.id === projectId).map((p) => ({ value: p.id, label: p.name, hint: p.clientName || 'Internal' }))
  if (old && !projects?.some((p) => p.id === old.projectId)) choices.unshift({ value: old.projectId, label: old.projectName, hint: old.clientName || 'Internal' })
  return choices
}

/** Whether time on the project in the form can be billed, as far as is known here. The server has the last word. */
export function canBill(projects: Project[] | null, { old, projectId }: Pick<TimeForm, 'old' | 'projectId'>) {
  const project = projects?.find((p) => p.id === projectId)
  return project ? !!project.agreementId : old?.projectId === projectId && !!old.clientId
}

export const timeZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone
