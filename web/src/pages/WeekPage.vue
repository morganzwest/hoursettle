<script setup lang="ts">
import { ChevronLeftIcon, ChevronRightIcon, LockIcon, PlusIcon } from '@lucide/vue'
import { computed, nextTick, reactive, useTemplateRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { api, useAction, useLoad } from '../api'
import AppCombobox from '../components/AppCombobox.vue'
import DatePicker from '../components/DatePicker.vue'
import ErrorNote from '../components/ErrorNote.vue'
import ForecastLine from '../components/ForecastLine.vue'
import FormField from '../components/FormField.vue'
import HoursBar from '../components/HoursBar.vue'
import { people as asOptions } from '../components/options'
import PageHeader from '../components/PageHeader.vue'
import TextField from '../components/TextField.vue'
import { addDays, clock, dayNumber, longDate, monday, monthName, parseTime, shortDate, shortMonth, shortWeekday, today, weekRange } from '../format'
import { can, user } from '../session'
import type { People, Project, Standing, TimeEntry } from '../types'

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
const { data: entries, error: loadError, reload } = useLoad(() =>
  api.get<TimeEntry[]>(`/time?from=${addDays(from.value, -28)}&to=${addDays(from.value, 6)}&user=${personId.value}`),
)
const { data: balances, reload: reloadBalances } = useLoad(() => api.get<Standing[]>('/balances'))
const { data: projects } = useLoad(() => api.get<Project[]>('/projects'))
const { data: users } = useLoad(async () => (can('billing') ? (await api.get<People>('/people')).users : null))

const days = computed(() =>
  Array.from({ length: 7 }, (_, i) => {
    const date = addDays(from.value, i)
    const list = (entries.value ?? []).filter((e) => e.workedOn === date).reverse()
    // Weekends stay narrow unless there is something in them.
    const slim = i > 4 && !list.length && date !== form.date
    return { date, list, slim, total: list.reduce((sum, e) => sum + e.minutes, 0) }
  }),
)
const hourHeight = 28 // pixels, so that longer work looks longer
const isLate = (e: TimeEntry) => e.countsIn !== e.workedOn.slice(0, 7)
const total = computed(() => days.value.reduce((sum, d) => sum + d.total, 0))
const columns = computed(() => days.value.map((d) => (d.slim ? '3rem' : 'minmax(0,1fr)')).join(' '))

const form = reactive({ id: 0, date: today(), time: '', description: '', projectId: 0, billable: true })
const options = computed(() => (projects.value ?? []).filter((p) => p.active || p.id === form.projectId))
const project = computed(() => projects.value?.find((p) => p.id === form.projectId))
const projectOptions = computed(() => options.value.map((p) => ({ value: p.id, label: p.name, hint: p.clientName || 'Internal' })))

watch(from, () => {
  void reload()
  const inWeek = today() >= from.value && today() <= addDays(from.value, 6)
  clear(inWeek ? today() : from.value)
})
watch(personId, () => {
  void reload()
  clear()
})
// Start with the project used most recently, preferring billable work.
watch([projects, entries], () => {
  if (form.projectId || !entries.value) return
  const recent = entries.value.filter((e) => options.value.some((p) => p.id === e.projectId))
  form.projectId =
    (recent.find((e) => e.billable) ?? recent[0])?.projectId ??
    (options.value.find((p) => p.agreementId) ?? options.value[0])?.id ??
    0
  suggestBillable()
})
/** Time is billable by default whenever it can be. */
const suggestBillable = () => (form.billable = !!project.value?.agreementId)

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
  Object.assign(form, { id: 0, date, time: '', description: '' })
  suggestBillable()
  error.value = ''
}
function addTo(date: string) {
  if (form.id) clear(date)
  form.date = date
  void focusTime()
}
function edit(e: TimeEntry) {
  Object.assign(form, { id: e.id, date: e.workedOn, time: clock(e.minutes), description: e.description, projectId: e.projectId, billable: e.billable })
  error.value = ''
  void focusTime()
}
function repeat(e: TimeEntry) {
  Object.assign(form, { id: 0, description: e.description, projectId: e.projectId, billable: e.billable })
  void focusTime()
}

/** Someone who runs billing can log to every project, so show only the ones they have been using. */
const shownBalances = computed(() => {
  if (!can('billing')) return balances.value ?? []
  const used = new Set((entries.value ?? []).map((e) => projects.value?.find((p) => p.id === e.projectId)?.agreementId))
  return (balances.value ?? []).filter((b) => used.has(b.agreementId))
})

const { busy, error, run } = useAction()
const refresh = () => Promise.all([reload(), reloadBalances()])

const save = () => {
  const minutes = parseTime(form.time)
  if (!minutes) {
    error.value = 'Enter a time like 1:30, 1.5 or 45m.'
    timeInput.value?.focus()
    return
  }
  return run(async () => {
    const body = {
      projectId: form.projectId,
      workedOn: form.date,
      minutes,
      description: form.description,
      billable: form.billable && !!project.value,
    }
    await (form.id ? api.put(`/time/${form.id}`, body) : api.post('/time', body))
    clear()
    await refresh()
  })
}
const remove = () =>
  run(async () => {
    await api.delete(`/time/${form.id}`)
    clear()
    await refresh()
  })
</script>

<template>
  <PageHeader :title="weekRange(from)" :tab="`Time, ${weekRange(from)}`">
    <template #badges><span class="ml-1.5 whitespace-nowrap text-muted-foreground"><span class="font-medium text-foreground">{{ clock(total) }}</span> logged</span></template>
    <AppCombobox v-if="users" :model-value="personId" :options="asOptions(users)" search="Search people" aria-label="Whose time" class="w-40" @update:model-value="go(from, $event ?? undefined)" />
    <div class="flex">
      <Button variant="outline" size="icon" class="rounded-r-none" aria-label="Previous week" @click="go(addDays(from, -7))"><ChevronLeftIcon /></Button>
      <Button variant="outline" class="-mx-px rounded-none" @click="go(today())">This week</Button>
      <Button variant="outline" size="icon" class="rounded-l-none" aria-label="Next week" @click="go(addDays(from, 7))"><ChevronRightIcon /></Button>
    </div>
  </PageHeader>
  <ErrorNote class="mb-3" :message="loadError" />

  <!-- On a phone the form comes first, so it is not below a whole week. -->
  <div class="flex flex-col gap-3">
    <Card class="gap-0 py-0 max-md:order-last md:grid" :style="{ gridTemplateColumns: columns }">
      <section v-for="d in days" :key="d.date" class="flex min-w-0 flex-col border-t first:border-0 md:border-t-0 md:border-l" :class="{ 'bg-muted/40': d.date === form.date }">
        <button
          class="flex items-center justify-between gap-1 border-b px-2.5 py-2.5 text-left text-sm md:h-8 md:py-0 outline-none hover:bg-muted/60 focus-visible:bg-muted"
          :class="[d.date === form.date && 'shadow-[inset_0_-2px_0_var(--primary)]', d.slim && 'text-muted-foreground']"
          :aria-label="`Log time on ${longDate(d.date)}`"
          :aria-pressed="d.date === form.date"
          @click="addTo(d.date)"
        >
          <span :class="d.slim ? 'md:text-xs' : 'font-medium'">{{ shortWeekday(d.date) }} <span :class="{ 'md:hidden': d.slim }">{{ dayNumber(d.date) }}</span></span>
          <span v-if="d.total" class="text-xs" :class="d.date === form.date ? 'font-medium' : 'text-muted-foreground'">{{ clock(d.total) }}</span>
        </button>
        <div v-if="!d.slim" class="flex flex-1 flex-col gap-1 p-1.5 md:min-h-56" :class="{ 'max-md:hidden': !d.list.length && (d.date !== form.date || !own) }">
          <component
            :is="e.locked ? 'div' : 'button'"
            v-for="e in d.list"
            :key="e.id"
            class="flex w-full flex-col overflow-hidden rounded-md border px-2 py-1 text-left text-xs leading-snug transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/50 max-md:py-2 md:h-(--h)"
            :class="[
              e.billable ? 'border-under/25 bg-under/10' : 'border-dashed text-muted-foreground',
              e.id === form.id && 'ring-2 ring-primary',
              !e.locked && (e.billable ? 'hover:bg-under/20' : 'hover:bg-muted'),
            ]"
            :style="{ '--h': Math.max(isLate(e) ? 58 : 42, (e.minutes / 60) * hourHeight) + 'px' }"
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
          <Button v-if="own && d.date === form.date && !form.id" variant="ghost" size="sm" class="mt-auto w-full border border-dashed border-border text-muted-foreground" @click="addTo(d.date)"><PlusIcon />Add time</Button>
        </div>
      </section>
    </Card>

    <form v-if="own || form.id" ref="composer" @submit.prevent="save">
      <Card>
        <CardContent class="grid grid-cols-[5.5rem_minmax(0,1fr)] items-end gap-3 lg:grid-cols-[4.5rem_minmax(0,1.6fr)_minmax(0,1fr)_11.5rem_auto_auto]">
          <FormField v-slot="{ id }" label="Time">
            <input
              :id="id"
              ref="timeInput"
              v-model="form.time"
              class="block h-8 w-full border-b-2 border-input bg-transparent text-xl leading-none font-semibold tracking-tight outline-none placeholder:font-normal placeholder:text-muted-foreground/50 focus:border-primary"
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
          <label class="flex h-8 items-center gap-2 text-sm" :class="{ 'text-muted-foreground': !project?.agreementId && !form.billable }">
            <Checkbox v-model="form.billable" :disabled="!project?.agreementId && !form.billable" />Billable
          </label>
          <Button class="max-lg:justify-self-end" :disabled="busy || !options.length">{{ form.id ? 'Save changes' : 'Add time' }}</Button>
          <div v-if="form.id || (projects && !options.length)" class="col-span-full flex flex-wrap items-center gap-2 text-muted-foreground">
            <template v-if="form.id">
              <Button type="button" variant="outline" size="sm" @click="clear()">Cancel</Button>
              <Button type="button" variant="destructive" size="sm" :disabled="busy" @click="remove">Delete this entry</Button>
            </template>
            <span v-else>You are not on any projects yet. Ask a manager to add you to one.</span>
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

    <Card v-if="shownBalances.length" class="max-md:order-last">
      <CardHeader><CardTitle>Hours left</CardTitle></CardHeader>
      <CardContent>
        <ul class="grid gap-x-8 gap-y-3 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4">
          <li v-for="b in shownBalances" :key="b.agreementId">
            <p class="flex justify-between gap-3">
              <span class="truncate font-medium" :title="`${b.clientName}: ${b.agreementName}`">{{ b.clientName }}: {{ b.agreementName }}</span>
              <span class="whitespace-nowrap text-muted-foreground">{{ b.last ? `to ${shortMonth(b.last)}` : b.kind === 'prepaid' ? (b.expires ? `by ${shortDate(b.expires)}` : 'prepaid') : 'estimate' }}</span>
            </p>
            <HoursBar :used="b.usedMinutes" :allowed="b.allowedMinutes" />
            <ForecastLine v-if="b.forecast" :of="b.forecast" />
          </li>
        </ul>
      </CardContent>
    </Card>
  </div>
</template>
