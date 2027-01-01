<script setup lang="ts">
import { ChevronLeftIcon, ChevronRightIcon, LockIcon, PlusIcon } from '@lucide/vue'
import { useMediaQuery } from '@vueuse/core'
import { computed, nextTick, onBeforeUnmount, reactive, ref, useTemplateRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { api, keepFocus, useAction, useChoice, useLoad } from '../api'
import AppCombobox from '../components/AppCombobox.vue'
import DatePicker from '../components/DatePicker.vue'
import ErrorNote from '../components/ErrorNote.vue'
import ForecastLine from '../components/ForecastLine.vue'
import FormField from '../components/FormField.vue'
import HoursBar from '../components/HoursBar.vue'
import MeetingCard from '../components/MeetingCard.vue'
import { people as asOptions } from '../components/options'
import OverdueWeeks from '../components/OverdueWeeks.vue'
import PageHeader from '../components/PageHeader.vue'
import TextField from '../components/TextField.vue'
import WeekLine from '../components/WeekLine.vue'
import { addDays, clock, dayNumber, longDate, monday, monthName, parseTime, shortDate, shortMonth, shortWeekday, shortWeekRange, timeHint, today, weekRange } from '../format'
import { can, user } from '../session'
import { canBill, changesOn, features, formOf, loadTodo, nearlyOver, projectChoices, sameForm, sentBy, timeLogged, timeZone, unsaved, type TimeForm } from '../time'
import type { Meeting, Meetings, People, Project, Standing, TimeEntry, WeekView } from '../types'

const route = useRoute()
const router = useRouter()

const from = computed(() => {
  const q = route.query.week
  return monday(typeof q === 'string' && /^\d{4}-\d\d-\d\d$/.test(q) ? q : today())
})
const personId = computed(() => (can('billing') && Number(route.query.person)) || user.value!.id)
const own = computed(() => personId.value === user.value!.id)

const go = (week: string, person = personId.value) =>
  router.push({ query: { week, ...(person === user.value!.id ? {} : { person }) } })

// Four weeks earlier too, for the entries offered under "Log again".
const timeOf = (week: string, person: number) => api.get<TimeEntry[]>(`/time?from=${addDays(week, -28)}&to=${addDays(week, 6)}&user=${person}`)
const { data: loaded, shown, error: loadError, reload } = useChoice(() => ({ week: from.value, person: personId.value }), ({ week, person }) => timeOf(week, person))
/** Never somebody else's, while this person's load or if they cannot be. */
const entries = computed(() => (shown.value?.person === personId.value ? loaded.value : null))
/** Whether those are all there are for the week in view. Without them it only looks empty. */
const known = computed(() => !!entries.value && from.value <= shown.value!.week && from.value >= addDays(shown.value!.week, -28))
const { data: balances, reload: reloadBalances } = useLoad(() => api.get<Standing[]>('/balances'))
const { data: projects, error: projectsError } = useLoad(() => api.get<Project[]>('/projects'))
const { data: users } = useLoad(async () => (can('billing') ? (await api.get<People>('/people')).users : null))

// Where the week stands, and how many hours it should have.
const { data: weekInfo, reload: reloadWeek } = useLoad(async () =>
  own.value && (features.value.approval || features.value.expected) ? await api.get<WeekView>(`/week?day=${from.value}`) : null,
)
/** Not the last one that was in view, while the next one loads. */
const week = computed(() => (own.value && weekInfo.value && monday(weekInfo.value.parts[0]!.first) === from.value ? weekInfo.value : null))
// Meetings come after the board, which never waits for a calendar.
const { data: calendar, error: calendarError, reload: reloadMeetings } = useLoad(async () =>
  own.value && features.value.calendar ? await api.get<Meetings>(`/calendar/meetings?zone=${encodeURIComponent(timeZone())}`) : null,
)
const showIgnored = ref(false)
const phone = useMediaQuery('(max-width: 767px)')
const inView = computed(() => (calendar.value?.meetings ?? []).filter((m) => m.day >= from.value && m.day <= addDays(from.value, 6)))
const ignored = computed(() => inView.value.filter((m) => m.ignored).length)

const days = computed(() =>
  Array.from({ length: 7 }, (_, i) => {
    const date = addDays(from.value, i)
    const list = (entries.value ?? []).filter((e) => e.workedOn === date).reverse()
    const meetings = inView.value.filter((m) => m.day === date && (!m.ignored || showIgnored.value))
    // Weekends stay narrow unless there is something in them.
    const slim = i > 4 && !list.length && !meetings.length && date !== form.date
    return { date, list, meetings, slim, total: list.reduce((sum, e) => sum + e.minutes, 0) }
  }),
)
const hourHeight = 32 // pixels, so that longer work looks longer
const isLate = (e: TimeEntry) => e.countsIn !== e.workedOn.slice(0, 7)
const total = computed(() => days.value.reduce((sum, d) => sum + d.total, 0))
const columns = computed(() => days.value.map((d) => (d.slim ? '3.5rem' : 'minmax(0,1fr)')).join(' '))

const startOn = () => (today() >= from.value && today() <= addDays(from.value, 6) ? today() : from.value)
const form = reactive<TimeForm>({ id: 0, old: null, date: startOn(), time: '', description: '', projectId: 0, billable: true, meeting: '' })
const options = computed(() => (projects.value ?? []).filter((p) => p.active || p.id === form.projectId))
const project = computed(() => projects.value?.find((p) => p.id === form.projectId))
const projectOptions = computed(() => projectChoices(projects.value, form))
const billing = computed(() => canBill(projects.value, form))

watch([from, personId], ([week, person], [lastWeek, lastPerson]) => {
  offerUndo(lastWeek, lastPerson)
  void reloadWeek()
  if (person !== lastPerson) {
    void reloadMeetings()
    form.projectId = 0 // it may come from the last person's time
  }
  // The day of somebody's entry is not the one to log other time on.
  clear(week === lastWeek && !form.id ? form.date : startOn())
  if (week === lastWeek) return
  showIgnored.value = false
  keepFocus() // what opened it may be gone, such as a line about this week
})
// Start with the project used most recently, preferring billable work.
watch([projects, entries], suggestProject)
function suggestProject() {
  if (form.projectId || !entries.value) return
  const recent = entries.value.filter((e) => options.value.some((p) => p.id === e.projectId))
  form.projectId =
    (recent.find((e) => e.billable) ?? recent[0])?.projectId ??
    (options.value.find((p) => p.agreementId) ?? options.value[0])?.id ??
    0
  suggestBillable()
}
/** Time is billable by default whenever it can be. An entry on a project that is not in the list stays as it was. */
const suggestBillable = () => (form.billable = !project.value && form.old?.projectId === form.projectId ? form.old.billable : billing.value)

const again = computed(() => {
  const seen = new Set<string>()
  return (entries.value ?? [])
    .filter((e) => {
      const key = e.projectId + e.description
      return !seen.has(key) && seen.add(key) && options.value.some((p) => p.id === e.projectId)
    })
    .slice(0, 5)
})

const timeInput = useTemplateRef<HTMLInputElement>('timeInput')
const composer = useTemplateRef('composer')
async function focusTime() {
  await nextTick()
  composer.value?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
  timeInput.value?.focus({ preventScroll: true })
}

function clear(date = form.date) {
  Object.assign(form, { id: 0, old: null, date, time: '', description: '', meeting: '' })
  if (!project.value) form.projectId = 0 // new time cannot go there
  suggestBillable()
  suggestProject()
  error.value = ''
}
function cancel() {
  clear()
  void focusTime()
}
function addTo(date: string) {
  if (form.id || form.meeting) {
    offerUndo()
    clear(date)
  }
  form.date = date
  void focusTime()
}
function edit(e: TimeEntry) {
  offerUndo()
  Object.assign(form, formOf(e))
  error.value = ''
  void focusTime()
}
function repeat(e: TimeEntry) {
  if (form.id || form.meeting || form.description) offerUndo()
  Object.assign(form, { id: 0, old: null, meeting: '', description: e.description, projectId: e.projectId, billable: e.billable })
  void focusTime()
}

/** Someone who runs billing can log to every project, so show only the ones they have been using. */
const shownBalances = computed(() => {
  if (!can('billing')) return balances.value ?? []
  const used = new Set((entries.value ?? []).map((e) => e.projectId))
  return (balances.value ?? []).filter((b) => b.projectIds?.some((id) => used.has(id)))
})

const { busy, error, run } = useAction()
/** Waits for the meetings only if asked. A calendar can be slow, and the time is saved already. */
const refresh = async (meetingsToo = false) => {
  elsewhere.value = {}
  void loadTodo()
  const meetings = reloadMeetings()
  await Promise.all([reload(), reloadBalances(), reloadWeek(), meetingsToo && meetings])
}
watch(timeLogged, () => refresh())

// The timer links to what it added.
watch([entries, () => route.query.entry], () => {
  const entry = entries.value?.find((e) => String(e.id) === route.query.entry)
  if (!entry) return
  const { entry: _, ...query } = route.query
  void router.replace({ query })
  if (!entry.locked) edit(entry)
})

/** Changing time in an approved week sends it back, if somebody else approves it. */
const reopens = computed(() => own.value && [form.old?.workedOn, form.date].some((day) => day && approvedOn(day)))
function approvedOn(day: string) {
  const w = monday(day) === from.value ? week.value : elsewhere.value[monday(day)]
  return !!w?.parts.some((p) => p.status === 'approved' && p.first <= day && day <= p.last && p.approvers.length)
}
/** Weeks other than the one in view, that the form has a day in. */
const elsewhere = ref<Record<string, WeekView | null>>({})
watch([() => monday(form.date), elsewhere], async ([first]) => {
  if (!own.value || !features.value.approval || first === from.value || first in elsewhere.value) return
  const found = await api.get<WeekView>(`/week?day=${first}`).catch(() => null)
  elsewhere.value = { ...elsewhere.value, [first]: found }
})

const meetingProject = (m: Meeting) => projects.value?.find((p) => p.id === m.projectId)
const projectName = (m: Meeting) => {
  const p = meetingProject(m)
  return p && (p.clientName ? `${p.clientName}: ${p.name}` : p.name)
}
/** Before something takes the place of what is in the form, in case it was not saved. */
function offerUndo(week = from.value, person = personId.value) {
  if (!unsaved(form, calendar.value?.meetings.find((m) => m.key === form.meeting))) return
  const typed = { ...form }
  const id = toast('This replaced what you were typing', { duration: 10_000, action: { label: 'Undo', onClick: () => void putBack(typed, week, person) } })
  offered.set(id, typed)
}
/** What each message with an Undo would put back. */
const offered = new Map<string | number, TimeForm>()
let left = false
onBeforeUnmount(() => {
  left = true
  for (const id of offered.keys()) toast.dismiss(id) // there is no form to put it in
})
/** Puts it back where it was typed: in that week, and for that person. */
async function putBack(typed: TimeForm, week: string, person: number) {
  if (left) return // the message takes a moment to go
  if (typed.old) {
    // If this cannot be found out now, the server still refuses what it has to when it is saved.
    const list = await timeOf(week, person).catch(() => null)
    if (left) return
    const entry = list?.find((e) => e.id === typed.id)
    if (list && !entry) return void toast.error('That time was deleted or moved, so your changes to it cannot be put back.')
    if (entry?.locked) return void toast.error(`${monthName(entry.countsIn)} is closed, so your changes to that time cannot be put back.`)
    if (entry) typed = changesOn(entry, typed)
  }
  if (week !== from.value || person !== personId.value) {
    await go(week, person)
    await nextTick() // the form is emptied first
    if (week !== from.value || person !== personId.value) return
  }
  offerUndo()
  Object.assign(form, typed)
  error.value = ''
  void focusTime()
}
/** Puts a meeting in the form, to finish there. */
function changeMeeting(m: Meeting) {
  offerUndo()
  clear(m.day)
  Object.assign(form, { time: clock(m.minutes), description: m.description, meeting: m.key })
  if (m.projectId) Object.assign(form, { projectId: m.projectId, billable: m.billable })
  void focusTime()
}
const board = useTemplateRef<{ $el: HTMLElement }>('board')
const cards = () => [...(board.value?.$el.querySelectorAll<HTMLElement>('[data-meeting]') ?? [])]
const deciding = useAction()
/** What is done to a meeting on the board. Goes on to the next one, and says there what went wrong, as the form may be out of sight. */
async function decide(m: Meeting, action: () => Promise<unknown>) {
  const at = cards().findIndex((c) => c.dataset.meeting === m.key)
  const ok = await deciding.run(action)
  if (deciding.error.value) toast.error(deciding.error.value)
  if (!ok) return
  await nextTick()
  setTimeout(() => {
    if (document.activeElement && document.activeElement !== document.body) return
    const left = cards()
    ;(left[Math.min(at, left.length - 1)]?.querySelector<HTMLElement>('button') ?? document.querySelector<HTMLElement>('h1'))?.focus()
  }, 300) // once a menu has closed
}
const addMeeting = async (m: Meeting) => {
  if (!m.projectId || !m.description) return changeMeeting(m)
  await decide(m, async () => {
    await api.post('/time', { projectId: m.projectId, workedOn: m.day, minutes: m.minutes, description: m.description, billable: m.billable, meeting: m.key })
    await refresh(true)
  })
}
const restoreMeeting = (m: Meeting, series = m.ignored === 'series') =>
  decide(m, async () => {
    await api.post('/calendar/restore', { key: m.key, series })
    await reloadMeetings()
  })
const ignoreMeeting = (m: Meeting, series: boolean) =>
  decide(m, async () => {
    await api.post('/calendar/ignore', { key: m.key, series })
    if (form.meeting === m.key) clear()
    await reloadMeetings()
    toast(series ? 'You will not be asked about these again' : 'Meeting ignored', { duration: 10_000, action: { label: 'Undo', onClick: () => void restoreMeeting(m, series) } })
  })

const save = () => {
  const minutes = parseTime(form.time)
  if (!minutes) {
    error.value = 'Enter a time like 1:30, 1.5 or 45m.' + timeHint(form.time)
    timeInput.value?.focus()
    return
  }
  return run(async () => {
    const sent = { ...form }
    const body = sentBy(form, minutes)
    await (form.id ? api.put(`/time/${form.id}`, body) : api.post('/time', body))
    // They may have gone on to something else meanwhile. That stays, and this is not offered back, to be saved twice.
    for (const [id, typed] of offered) if (sameForm(typed, sent)) toast.dismiss(id)
    if (sameForm(form, sent)) clear()
    await refresh()
  })
}
const remove = () =>
  run(async () => {
    const { id } = form
    await api.delete(`/time/${id}`)
    if (form.id === id) clear()
    await refresh()
    keepFocus()
  })
</script>

<template>
  <PageHeader :title="phone ? shortWeekRange(from) : weekRange(from)" :tab="`Time, ${weekRange(from)}`">
    <template #badges><span v-if="known" class="ml-1.5 whitespace-nowrap text-muted-foreground"><span class="font-medium text-foreground">{{ clock(total) }}</span><span v-if="week?.expectedMinutes" class="max-[24rem]:hidden"> of {{ clock(week.expectedMinutes) }}</span><span class="max-md:hidden"> logged</span></span></template>
    <AppCombobox v-if="users" :model-value="personId" :options="asOptions(users)" search="Search people" aria-label="Whose time" class="w-40" @update:model-value="go(from, $event ?? undefined)" />
    <div class="flex">
      <Button variant="outline" size="icon" class="rounded-r-none" aria-label="Previous week" @click="go(addDays(from, -7))"><ChevronLeftIcon /></Button>
      <Button variant="outline" class="-mx-px rounded-none" @click="go(today())">This week</Button>
      <Button variant="outline" size="icon" class="rounded-l-none" aria-label="Next week" @click="go(addDays(from, 7))"><ChevronRightIcon /></Button>
    </div>
  </PageHeader>
  <ErrorNote class="mb-3" :message="loadError" />
  <ErrorNote class="mb-3" :message="projectsError && `The list of projects could not be loaded. ${projectsError}`" />

  <!-- On a phone the form comes first, so it is not below a whole week. -->
  <div class="flex flex-col gap-6">
    <OverdueWeeks v-if="week?.overdue.length" :weeks="week.overdue" />
    <Card boxed ref="board" class="gap-0 py-0 transition-opacity max-md:order-last md:grid" :class="{ 'opacity-50': !known && !loadError }" :aria-busy="!known && !loadError" :style="{ gridTemplateColumns: columns }">
      <section v-for="d in days" :key="d.date" class="flex min-w-0 flex-col border-t first:border-0 md:border-t-0 md:border-l" :class="{ 'bg-muted/40': d.date === form.date }">
        <button
          class="flex items-center justify-between gap-1 border-b px-2.5 py-2.5 text-left text-sm whitespace-nowrap md:h-11 md:px-3 md:py-0 md:max-lg:px-1 outline-none hover:bg-muted/60 focus-visible:bg-muted"
          :class="[d.date === form.date && 'shadow-[inset_0_-2px_0_var(--primary)]', d.slim && 'text-muted-foreground']"
          :aria-label="`${shortWeekday(d.date)} ${dayNumber(d.date)}${d.total ? ` ${clock(d.total)}` : ''}, log time on ${longDate(d.date)}`"
          :aria-pressed="d.date === form.date"
          @click="addTo(d.date)"
        >
          <span :class="d.slim ? 'md:text-xs' : 'font-medium'">{{ shortWeekday(d.date) }} <span :class="{ 'md:hidden': d.slim }">{{ dayNumber(d.date) }}</span></span>
          <span v-if="d.total" class="text-xs" :class="d.date === form.date ? 'font-medium' : 'text-muted-foreground'">{{ clock(d.total) }}</span>
        </button>
        <div v-if="!d.slim" class="flex flex-1 flex-col gap-1.5 p-2 md:min-h-72" :class="{ 'max-md:hidden': !d.list.length && !d.meetings.length && (d.date !== form.date || !own) }">
          <component
            :is="e.locked ? 'div' : 'button'"
            v-for="e in d.list"
            :key="e.id"
            class="flex w-full flex-col overflow-hidden rounded-lg border px-2.5 py-1.5 text-left text-xs leading-snug transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/50 max-md:py-2 md:h-(--h)"
            :class="[
              e.billable ? 'border-under/25 bg-under/10' : 'border-dashed text-muted-foreground',
              e.id === form.id && 'ring-2 ring-primary',
              !e.locked && (e.billable ? 'hover:bg-under/20' : 'hover:bg-muted'),
            ]"
            :style="{ '--h': Math.max(isLate(e) ? 68 : 50, (e.minutes / 60) * hourHeight) + 'px' }"
            :title="`${e.description} (${e.clientName ? e.clientName + ': ' : ''}${e.projectName})${e.locked ? '. This month is closed.' : ''}`"
            @click="e.locked || edit(e)"
          >
            <span class="flex items-center gap-1">
              <b class="min-w-0 flex-1 truncate font-medium">{{ e.clientName || e.projectName }}</b>
              <LockIcon v-if="e.locked" class="size-3 shrink-0 text-muted-foreground" aria-label="Closed" />
              <b class="font-medium">{{ clock(e.minutes) }}</b>
            </span>
            <span class="min-h-0 overflow-hidden max-md:line-clamp-2">{{ e.description }}</span>
            <span v-if="isLate(e)" class="mt-auto truncate text-muted-foreground">Counts in {{ monthName(e.countsIn) }}</span>
          </component>
          <MeetingCard
            v-for="m in d.meetings"
            :key="m.key"
            :meeting="m"
            :project="projectName(m)"
            :busy="busy || deciding.busy.value"
            :data-meeting="m.key"
            :class="{ 'ring-2 ring-primary': form.meeting === m.key }"
            @add="addMeeting(m)"
            @change="changeMeeting(m)"
            @ignore="ignoreMeeting(m, $event)"
            @restore="restoreMeeting(m)"
          />
          <Button v-if="own && d.date === form.date && !form.id && !form.meeting" variant="ghost" size="sm" class="mt-auto w-full border border-dashed border-border text-muted-foreground" @click="addTo(d.date)"><PlusIcon />Add time</Button>
        </div>
      </section>
    </Card>
    <p v-if="calendarError" class="text-xs text-muted-foreground max-md:order-last">Your meetings could not be loaded. {{ calendarError }}</p>
    <p v-else-if="calendar && (calendar.problem || ignored || !calendar.connected)" class="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground max-md:order-last">
      <span v-if="calendar.problem">Your calendar could not be read. <RouterLink to="/account#calendar" class="underline underline-offset-4">See why</RouterLink></span>
      <RouterLink v-if="!calendar.connected" to="/account#calendar" class="underline underline-offset-4">Connect your calendar to add meetings</RouterLink>
      <button v-if="ignored" type="button" class="underline underline-offset-4" @click="showIgnored = !showIgnored">{{ showIgnored ? 'Hide' : 'Show' }} {{ ignored }} ignored {{ ignored === 1 ? 'meeting' : 'meetings' }}</button>
    </p>
    <!-- What there is to do about the week comes before the form. -->
    <WeekLine v-if="week" :class="{ 'max-md:order-last': !week.parts.some((p) => p.status === 'returned' || (p.asked && nearlyOver(p.first))) }" :week="week" :refresh="refresh" />

    <form v-if="own || form.id" ref="composer" @submit.prevent="save">
      <Card>
        <CardContent class="grid grid-cols-[5.5rem_minmax(0,1fr)] items-end gap-4 lg:grid-cols-[4.5rem_minmax(0,1.6fr)_minmax(0,1fr)_11.5rem_auto_auto]">
          <FormField v-slot="{ id }" label="Time">
            <input
              :id="id"
              ref="timeInput"
              v-model="form.time"
              class="block h-10 w-full border-b-2 border-input bg-transparent text-xl leading-none font-semibold tracking-tight outline-none placeholder:font-normal placeholder:text-muted-foreground/50 focus:border-primary"
              placeholder="0:00"
              autocomplete="off"
              required
            />
          </FormField>
          <TextField v-model="form.description" label="What you did" maxlength="500" autocomplete="off" required />
          <FormField v-slot="{ id }" label="Project" class="max-lg:col-span-full">
            <AppCombobox :id="id" v-model="form.projectId" :options="projectOptions" placeholder="Choose a project" search="Search projects" @update:model-value="suggestBillable" />
          </FormField>
          <FormField v-slot="{ id }" label="Day" class="max-lg:col-span-full"><DatePicker :id="id" v-model="form.date" /></FormField>
          <label class="flex h-10 items-center gap-2 text-sm" :class="{ 'text-muted-foreground': !billing && !form.billable }">
            <Checkbox v-model="form.billable" :disabled="!billing && !form.billable" />Billable
          </label>
          <Button class="max-lg:justify-self-end" :disabled="!projectOptions.length" :aria-disabled="busy" :aria-describedby="reopens ? 'reopens' : undefined">{{ form.id ? 'Save changes' : 'Add time' }}</Button>
          <p v-if="reopens" id="reopens" class="col-span-full text-xs text-muted-foreground">This week is approved. Changing its time sends it back for approval.</p>
          <div v-if="form.id || form.meeting || (projects && !options.length)" class="col-span-full flex flex-wrap items-center gap-2 text-muted-foreground">
            <template v-if="form.id">
              <Button type="button" variant="outline" size="sm" @click="cancel">Cancel</Button>
              <Button type="button" variant="destructive" size="sm" :disabled="busy" :aria-describedby="reopens ? 'reopens' : undefined" @click="remove">Delete this entry</Button>
            </template>
            <Button v-else-if="form.meeting" type="button" variant="outline" size="sm" @click="cancel">Cancel</Button>
            <span v-if="!form.id && projects && !options.length"><template v-if="can('billing')">There are no projects yet. <RouterLink to="/projects" class="underline underline-offset-4">Add one</RouterLink> to log time to it.</template><template v-else>You are not on any projects yet. Ask a manager to add you to one.</template></span>
          </div>
          <ErrorNote class="col-span-full" :message="error" />
        </CardContent>
      </Card>
    </form>

    <div v-if="own && again.length" class="flex flex-wrap items-center gap-1.5 text-sm">
      <span class="mr-1 text-xs text-muted-foreground">Log again</span>
      <Button v-for="e in again" :key="e.id" variant="outline" size="xs" class="max-w-60 rounded-full font-normal" :title="`${e.clientName ? e.clientName + ': ' : ''}${e.projectName}`" @click="repeat(e)">
        <span class="truncate">{{ e.description }}</span>
      </Button>
    </div>

    <Card v-if="shownBalances.length" class="border-t pt-8 max-md:order-last">
      <CardHeader><CardTitle>Hours left</CardTitle></CardHeader>
      <CardContent>
        <ul class="grid grid-cols-1 gap-x-12 gap-y-6 sm:grid-cols-2 lg:grid-cols-3">
          <li v-for="b in shownBalances" :key="b.agreementId" class="min-w-0">
            <p class="flex justify-between gap-3">
              <span class="min-w-0 font-medium wrap-anywhere">{{ b.clientName }}: {{ b.agreementName }}</span>
              <span class="whitespace-nowrap text-muted-foreground">{{ b.last ? `to ${shortMonth(b.last)}` : b.kind === 'prepaid' ? (b.expires ? `by ${shortDate(b.expires)}` : 'prepaid') : 'estimate' }}</span>
            </p>
            <HoursBar :used="b.usedMinutes" :allowed="b.allowedMinutes" :extra="b.extraMinutes" />
            <ForecastLine v-if="b.forecast" :of="b.forecast" />
          </li>
        </ul>
      </CardContent>
    </Card>
  </div>
</template>
