<script setup lang="ts">
import { FileSpreadsheetIcon, XIcon } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Button } from '@/components/ui/button'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api, useChoice, useLoad } from '../api'
import AppCombobox from '../components/AppCombobox.vue'
import AppSelect from '../components/AppSelect.vue'
import DatePicker from '../components/DatePicker.vue'
import ErrorNote from '../components/ErrorNote.vue'
import PageHeader from '../components/PageHeader.vue'
import PageLoading from '../components/PageLoading.vue'
import { monthRange, today } from '../format'
import AgreementReport from '../reports/AgreementReport.vue'
import ExportDialog from '../reports/ExportDialog.vue'
import InvoiceReport from '../reports/InvoiceReport.vue'
import SavedReports from '../reports/SavedReports.vue'
import TimeReport from '../reports/TimeReport.vue'
import type { AgreementReport as Agreements, ClientCard, Group, InvoiceReport as Invoices, People, Project, Team, TimeReport as Time } from '../types'

// Every choice is kept in the address, so a report can be bookmarked, sent or
// saved. A named range is kept by its name, so that it moves on with time.
const route = useRoute()
const router = useRouter()
const text = (key: string) => (typeof route.query[key] === 'string' ? route.query[key] : '')
const set = (changes: Record<string, string | number | null | undefined>) => {
  const query: Record<string, string> = {}
  for (const [k, v] of Object.entries({ ...route.query, ...changes })) if (v) query[k] = String(v)
  void router.replace({ query })
}

const now = today()
const quarter = -((Number(now.slice(5, 7)) - 1) % 3)
const year = Number(now.slice(0, 4))
const ranges = [
  { value: 'month', label: 'This month', dates: monthRange(now) },
  { value: 'last', label: 'Last month', dates: monthRange(now, -1) },
  { value: 'quarter', label: 'This quarter', dates: monthRange(now, quarter, 3) },
  { value: 'before', label: 'Last quarter', dates: monthRange(now, quarter - 3, 3) },
  { value: 'year', label: 'This year', dates: [`${year}-01-01`, `${year}-12-31`] },
  { value: 'lastyear', label: 'Last year', dates: [`${year - 1}-01-01`, `${year - 1}-12-31`] },
  { value: 'twelve', label: 'Last 12 months', dates: monthRange(now, -11, 12) },
] as { value: string; label: string; dates: [string, string] }[]
const named = computed(() => ranges.find((r) => r.value === text('range')))
const dates = computed<[string, string]>(() => named.value?.dates ?? (text('from') && text('to') ? [text('from'), text('to')] : ranges[0]!.dates))
const range = computed(() => named.value?.value ?? ranges.find((r) => r.dates[0] === dates.value[0] && r.dates[1] === dates.value[1])?.value ?? 'other')
const from = computed(() => dates.value[0])
const to = computed(() => dates.value[1])
const setDates = (f: string, t: string) => set({ range: null, from: f, to: t })
/** Choices made in the table, which may move the dates. */
const change = (changes: Record<string, string | null>) => set(changes.from ? { range: null, ...changes } : changes)

type Kind = 'time' | 'agreements' | 'invoices'
const kind = computed<Kind>(() => (['agreements', 'invoices'] as const).find((k) => k === text('report')) ?? 'time')
const group = computed(() => (text('group') || 'client') as Group | 'entry')
const billable = [{ value: '', label: 'Billable or not' }, { value: 'true', label: 'Billable' }, { value: 'false', label: 'Not billable' }]

const { data: lists } = useLoad(async () => {
  const [clients, projects, people, teams] = await Promise.all([api.get<ClientCard[]>('/clients'), api.get<Project[]>('/projects'), api.get<People>('/people'), api.get<Team[]>('/teams')])
  return { clients, projects, people: people.users, teams }
})
const teams = computed(() => [{ value: 0, label: 'Every team' }, ...(lists.value?.teams ?? []).map((t) => ({ value: t.id, label: t.name }))])
const clients = computed(() => [
  { value: 0, label: 'Every client' },
  ...(lists.value?.clients ?? []).filter((c) => !text('team') || c.teams.some((t) => t.teamId === Number(text('team')))).map((c) => ({ value: c.id, label: c.name })),
])
const projects = computed(() => [
  { value: 0, label: 'Every project' },
  ...(lists.value?.projects ?? []).filter((p) => !text('client') || p.clientId === Number(text('client'))).map((p) => ({ value: p.id, label: p.name, hint: p.clientName || 'Internal' })),
])
const people = computed(() => [{ value: 0, label: 'Everyone' }, ...(lists.value?.people ?? []).map((p) => ({ value: p.id, label: p.name }))])
const narrowing = ['team', 'client', 'project', 'user', 'billable']
const narrowed = computed(() => narrowing.some(text))

const query = computed(() => {
  const q = new URLSearchParams({ from: from.value, to: to.value })
  for (const key of narrowing) if (text(key)) q.set(key, text(key))
  if (group.value !== 'entry') for (const key of ['group', 'then', 'across']) if (text(key)) q.set(key, text(key))
  return q.toString()
})
/** How the time is arranged. */
const layout = computed(() => ({ group: group.value, then: text('then'), across: text('across') }))
const { data: report, shown, old, error } = useChoice(
  () => ({ kind: kind.value, query: query.value, layout: layout.value }),
  async ({ kind, query }) => {
    switch (kind) {
      case 'time':
        return { kind, data: await api.get<Time>('/reports/time?' + query) }
      case 'agreements':
        return { kind, data: await api.get<Agreements>('/reports/agreements?' + query) }
      case 'invoices':
        return { kind, data: await api.get<Invoices>('/reports/invoices?' + query) }
    }
  },
)

const exporting = ref(false)
/** In one order, so that a saved report can tell whether it is the one open. */
const address = computed(() => new URLSearchParams(Object.entries(route.query as Record<string, string>).sort(([a], [b]) => (a < b ? -1 : 1))).toString())
</script>

<template>
  <PageHeader title="Reports">
    <SavedReports :query="address" />
    <Button @click="exporting = true"><FileSpreadsheetIcon />Export to Excel</Button>
  </PageHeader>

  <div class="mb-6 flex flex-col gap-4">
    <Tabs :model-value="kind" @update:model-value="set({ report: $event === 'time' ? null : String($event) })">
      <TabsList><TabsTrigger value="time">Time</TabsTrigger><TabsTrigger value="agreements">Agreements</TabsTrigger><TabsTrigger value="invoices">Invoices</TabsTrigger></TabsList>
    </Tabs>
    <div class="grid grid-cols-2 gap-2 sm:grid-cols-4 lg:flex lg:flex-wrap lg:*:w-41">
      <AppSelect :model-value="range" :options="[...ranges, ...(range === 'other' ? [{ value: 'other', label: 'Other dates' }] : [])]" aria-label="Dates" class="lg:w-41" @update:model-value="set({ range: $event, from: null, to: null })" />
      <DatePicker :model-value="from" :max="to" aria-label="From" @update:model-value="setDates($event, to)" />
      <DatePicker :model-value="to" :min="from" aria-label="To" @update:model-value="setDates(from, $event)" />
      <AppCombobox v-if="lists?.teams.length" :model-value="Number(text('team'))" :options="teams" search="Search teams" aria-label="Team" @update:model-value="set({ team: $event, client: 0, project: 0 })" />
      <AppCombobox :model-value="Number(text('client'))" :options="clients" search="Search clients" aria-label="Client" @update:model-value="set({ client: $event, project: 0 })" />
      <template v-if="kind === 'time'">
        <AppCombobox :model-value="Number(text('project'))" :options="projects" search="Search projects" aria-label="Project" @update:model-value="set({ project: $event })" />
        <AppCombobox :model-value="Number(text('user'))" :options="people" search="Search people" aria-label="Person" @update:model-value="set({ user: $event })" />
        <AppSelect :model-value="text('billable')" :options="billable" aria-label="Billable" class="lg:w-41" @update:model-value="set({ billable: $event })" />
      </template>
      <Button v-if="narrowed" variant="ghost" class="lg:w-auto!" @click="set(Object.fromEntries(narrowing.map((k) => [k, null])))"><XIcon />Clear</Button>
    </div>
  </div>

  <ErrorNote :message="error" class="mb-3" />
  <PageLoading v-if="!report && !error" />
  <!-- After an error it has no figures, but another grouping can still be chosen. -->
  <TimeReport v-if="report?.kind === 'time' && (!error || kind === 'time')" :report="report.data" v-bind="shown!.layout" :chosen="layout" :old="old" :failed="!!error" @set="change" />
  <div v-else-if="report && report.kind !== 'time' && !error" class="transition-opacity" :class="{ 'opacity-50': old }" :aria-busy="old">
    <AgreementReport v-if="report.kind === 'agreements'" :report="report.data" />
    <InvoiceReport v-else :report="report.data" />
  </div>
  <ExportDialog v-model:open="exporting" :query="query" :sheets="text('sheets')" :columns="text('columns')" :hours="text('hours')" :narrowed="['project', 'user', 'billable'].some(text)" :table="kind === 'time' && group !== 'entry'" :group="group === 'entry' ? 'client' : group" @set="set" />
</template>
