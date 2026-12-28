import { computed, ref } from 'vue'
import { api } from './api'
import { addDays, dayMonth, monday, today, weekRange } from './format'
import { session } from './session'
import type { Session, TimeFeatures, WeekPart, WeekRef, WeekView } from './types'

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

export const timeZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone
