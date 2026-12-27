<script setup lang="ts">
import { computed, nextTick, reactive, useTemplateRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, useAction, useLoad } from '../api'
import ErrorNote from '../components/ErrorNote.vue'
import HoursLeft from '../components/HoursLeft.vue'
import { addDays, clock, dayNumber, longDate, monday, monthName, parseTime, shortWeekday, today, weekRange } from '../format'
import { isManager, user } from '../session'
import type { Balance, Project, Team, TimeEntry } from '../types'

const route = useRoute()
const router = useRouter()

const from = computed(() => {
  const q = route.query.week
  return monday(typeof q === 'string' && /^\d{4}-\d\d-\d\d$/.test(q) ? q : today())
})
const personId = computed(() => (isManager.value && Number(route.query.person)) || user.value!.id)
const own = computed(() => personId.value === user.value!.id)

const go = (week: string, person = personId.value) =>
  router.push({ query: { week, ...(person === user.value!.id ? {} : { person }) } })

// Four weeks earlier too, for the entries offered under "Log again".
const { data: entries, error: loadError, reload } = useLoad(() =>
  api.get<TimeEntry[]>(`/time?from=${addDays(from.value, -28)}&to=${addDays(from.value, 6)}&user=${personId.value}`),
)
const { data: balances, reload: reloadBalances } = useLoad(() => api.get<Balance[]>('/balances'))
const { data: projects } = useLoad(() => api.get<Project[]>('/projects'))
const { data: team } = useLoad(async () => (isManager.value ? api.get<Team>('/team') : null))

const days = computed(() =>
  Array.from({ length: 7 }, (_, i) => {
    const date = addDays(from.value, i)
    const list = (entries.value ?? []).filter((e) => e.workedOn === date).reverse()
    // Weekends stay narrow unless there is something in them.
    const slim = i > 4 && !list.length && date !== form.date
    return { date, list, slim, total: list.reduce((sum, e) => sum + e.minutes, 0) }
  }),
)
const total = computed(() => days.value.reduce((sum, d) => sum + d.total, 0))
const columns = computed(() => days.value.map((d) => (d.slim ? '3rem' : 'minmax(0,1fr)')).join(' '))

const form = reactive({ id: 0, date: today(), time: '', description: '', projectId: 0, billable: true })
const options = computed(() => (projects.value ?? []).filter((p) => p.active || p.id === form.projectId))
const project = computed(() => projects.value?.find((p) => p.id === form.projectId))
const projectName = (p: Project) => (p.clientName ? `${p.clientName}: ${p.name}` : p.name)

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

const timeInput = useTemplateRef('timeInput')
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
  <div class="mt-7 mb-4 flex flex-wrap items-end justify-between gap-x-6 gap-y-3">
    <h1>{{ weekRange(from) }}</h1>
    <div class="flex flex-wrap items-center gap-2">
      <select
        v-if="team"
        class="input !mt-0 !w-auto"
        aria-label="Whose time"
        :value="personId"
        @change="go(from, Number(($event.target as HTMLSelectElement).value))"
      >
        <option v-for="u in team.users" :key="u.id" :value="u.id">{{ u.name }}</option>
      </select>
      <button class="btn btn-quiet" aria-label="Previous week" @click="go(addDays(from, -7))">←</button>
      <button class="btn btn-quiet" @click="go(today())">This week</button>
      <button class="btn btn-quiet" aria-label="Next week" @click="go(addDays(from, 7))">→</button>
      <strong class="ml-3 text-[2.1rem] leading-none tracking-[-0.02em] [font-stretch:108%]" :aria-label="`Total ${clock(total)}`">{{ clock(total) }}</strong>
    </div>
  </div>
  <ErrorNote :message="loadError" />

  <!-- On a phone the form comes first, so it is not below a whole week. -->
  <div class="flex flex-col gap-3">
    <div class="sheet week overflow-hidden max-md:order-last md:grid" :style="{ gridTemplateColumns: columns }">
      <section
        v-for="d in days"
        :key="d.date"
        class="flex min-w-0 flex-col border-t border-faint first:border-0 md:border-t-0 md:border-l"
        :class="{ 'bg-wash': d.date === form.date }"
      >
        <button
          class="flex min-h-11 items-baseline justify-between gap-1 border-b px-2.5 py-2.5 text-left hover:bg-wash"
          :class="[d.date === form.date ? 'border-ink shadow-[inset_0_-1px_0_var(--ink)]' : 'border-faint', d.slim && 'text-soft']"
          :aria-label="`Log time on ${longDate(d.date)}`"
          :aria-pressed="d.date === form.date"
          @click="addTo(d.date)"
        >
          <span :class="d.slim ? 'md:text-[0.87rem]' : 'font-semibold'">
            {{ shortWeekday(d.date) }} <span :class="{ 'md:hidden': d.slim }">{{ dayNumber(d.date) }}</span>
          </span>
          <span v-if="d.total" class="text-[0.87rem]" :class="d.date === form.date ? 'font-semibold' : 'text-soft'">{{ clock(d.total) }}</span>
        </button>
        <div v-if="!d.slim" class="flex flex-1 flex-col gap-1 p-1.5 md:min-h-80">
          <component
            :is="e.locked ? 'div' : 'button'"
            v-for="e in d.list"
            :key="e.id"
            class="block w-full overflow-hidden rounded-[5px] px-2 py-1.5 text-left text-[0.87rem] leading-snug md:h-(--h)"
            :class="[
              e.billable ? 'bg-[color-mix(in_srgb,var(--under)_15%,var(--sheet))]' : 'text-soft shadow-[inset_0_0_0_1px_var(--rule)]',
              e.id === form.id && 'outline-2 outline-under',
              !e.locked && 'hover:brightness-95 dark:hover:brightness-115',
            ]"
            :style="{ '--h': Math.max(66, (e.minutes / 60) * 40) + 'px' }"
            :title="`${e.description} (${e.clientName ? e.clientName + ': ' : ''}${e.projectName})`"
            @click="e.locked || edit(e)"
          >
            <span class="flex h-full flex-col justify-between">
              <span class="min-h-0 overflow-hidden">
                <b class="block truncate font-[650]">{{ e.clientName || e.projectName }}</b>
                <span class="line-clamp-2 md:line-clamp-none">{{ e.description }}</span>
              </span>
              <span class="flex flex-wrap items-baseline justify-between gap-x-2 bg-inherit">
                <b class="font-semibold">{{ clock(e.minutes) }}</b>
                <span v-if="e.locked" class="text-soft">Closed</span>
                <span v-else-if="e.countsIn !== e.workedOn.slice(0, 7)" class="text-soft">Counts in {{ monthName(e.countsIn) }}</span>
              </span>
            </span>
          </component>
          <button
            v-if="own && d.date === form.date && !form.id"
            class="mt-auto rounded-[5px] border border-dashed border-rule p-1.5 text-[0.87rem] text-soft hover:text-ink"
            @click="addTo(d.date)"
          >
            Add time
          </button>
        </div>
      </section>
    </div>

    <form
      v-if="own || form.id"
      ref="composer"
      class="sheet grid grid-cols-[6rem_minmax(0,1fr)] items-end gap-x-4 gap-y-3 p-4 md:grid-cols-[6rem_minmax(0,1.4fr)_minmax(0,1fr)_auto]"
      @submit.prevent="save"
    >
      <label class="label">
        Time
        <input
          ref="timeInput"
          v-model="form.time"
          class="block w-full border-b-2 border-under bg-transparent text-[1.75rem] leading-tight font-bold tracking-[-0.02em] text-ink placeholder:font-normal placeholder:text-rule focus:outline-none"
          placeholder="0:00"
          inputmode="text"
          autocomplete="off"
          required
        />
      </label>
      <label class="label">What you did<input v-model="form.description" class="input" maxlength="500" autocomplete="off" required /></label>
      <label class="label col-span-2 md:col-span-1">
        Project
        <select v-model="form.projectId" class="input" required @change="suggestBillable">
          <option v-for="p in options" :key="p.id" :value="p.id">{{ projectName(p) }}</option>
        </select>
      </label>
      <button class="btn col-span-2 md:col-span-1" :disabled="busy || !options.length">{{ form.id ? 'Save changes' : 'Add time' }}</button>
      <div class="note col-span-full flex flex-wrap items-center gap-x-5 gap-y-2">
        <label v-if="form.id" class="flex items-center gap-2">Day <input v-model="form.date" type="date" class="input !mt-0 !h-auto !w-auto !py-1" required /></label>
        <span v-else>{{ longDate(form.date) }}</span>
        <label v-if="project?.agreementId || form.billable" class="flex items-center gap-1.5">
          <input v-model="form.billable" type="checkbox" class="size-4 accent-under" /> Billable
        </label>
        <template v-if="form.id">
          <button type="button" class="link" @click="clear()">Cancel</button>
          <button type="button" class="link" :disabled="busy" @click="remove">Delete this entry</button>
        </template>
        <span v-if="projects && !options.length">You are not on any projects yet. Ask a manager to add you to one.</span>
      </div>
      <ErrorNote class="col-span-full" :message="error" />
    </form>

    <div v-if="own && again.length" class="note flex flex-wrap items-center gap-1.5">
      <span class="mr-1">Log again</span>
      <button
        v-for="e in again"
        :key="e.id"
        class="max-w-60 truncate rounded-full border border-rule bg-sheet px-3 py-1 text-ink hover:border-soft"
        :title="`${e.clientName ? e.clientName + ': ' : ''}${e.projectName}`"
        @click="repeat(e)"
      >
        {{ e.description }}
      </button>
    </div>
  </div>

  <section v-if="balances?.length" class="mt-9">
    <h2 class="mb-3">Hours left</h2>
    <HoursLeft :balances="balances" />
  </section>
</template>
