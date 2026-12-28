<script setup lang="ts">
import { DownloadIcon } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api, useLoad } from '../api'
import AppCombobox from '../components/AppCombobox.vue'
import AppSelect from '../components/AppSelect.vue'
import DatePicker from '../components/DatePicker.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import PageHeader from '../components/PageHeader.vue'
import StatStrip from '../components/StatStrip.vue'
import StatTile from '../components/StatTile.vue'
import { clock, longMonth, mediumDate, monthRange, today } from '../format'
import type { ClientCard, People, Project, TimeReport } from '../types'

// The choices are kept in the address, so a report can be bookmarked or sent.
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
const ranges = [
  { value: 'month', label: 'This month', dates: monthRange(now) },
  { value: 'last', label: 'Last month', dates: monthRange(now, -1) },
  { value: 'quarter', label: 'This quarter', dates: monthRange(now, quarter, 3) },
  { value: 'before', label: 'Last quarter', dates: monthRange(now, quarter - 3, 3) },
  { value: 'year', label: 'This year', dates: [`${now.slice(0, 4)}-01-01`, `${now.slice(0, 4)}-12-31`] as [string, string] },
]
const from = computed(() => text('from') || ranges[0]!.dates[0])
const to = computed(() => text('to') || ranges[0]!.dates[1])
const range = computed(() => ranges.find((r) => r.dates[0] === from.value && r.dates[1] === to.value)?.value ?? 'other')
const chooseRange = (value?: string) => {
  const r = ranges.find((x) => x.value === value)
  if (r) set({ from: r.dates[0], to: r.dates[1] })
}
const billing = [{ value: '', label: 'Billable or not' }, { value: 'true', label: 'Billable' }, { value: 'false', label: 'Not billable' }]

const { data: lists } = useLoad(async () => {
  const [clients, projects, people] = await Promise.all([api.get<ClientCard[]>('/clients'), api.get<Project[]>('/projects'), api.get<People>('/people')])
  return { clients, projects, people: people.users }
})
const clients = computed(() => [{ value: 0, label: 'Every client' }, ...(lists.value?.clients ?? []).map((c) => ({ value: c.id, label: c.name }))])
const projects = computed(() => [
  { value: 0, label: 'Every project' },
  ...(lists.value?.projects ?? [])
    .filter((p) => !text('client') || p.clientId === Number(text('client')))
    .map((p) => ({ value: p.id, label: p.name, hint: p.clientName || 'Internal' })),
])
const people = computed(() => [{ value: 0, label: 'Everyone' }, ...(lists.value?.people ?? []).map((p) => ({ value: p.id, label: p.name }))])

const query = computed(() => {
  const q = new URLSearchParams({ from: from.value, to: to.value })
  for (const key of ['client', 'project', 'user', 'billable']) if (text(key)) q.set(key, text(key))
  return q.toString()
})
const { data: report, error, reload } = useLoad(() => api.get<TimeReport>('/reports/time?' + query.value))
watch(query, reload)

const show = ref<'clients' | 'projects' | 'people' | 'entries'>('clients')
const rows = computed(() => (show.value === 'entries' ? [] : (report.value?.[show.value] ?? [])))
const heading = { clients: 'Client', projects: 'Project', people: 'Person' }
const percent = (part: number, whole: number) => (whole ? Math.round((part / whole) * 100) + '%' : '')
</script>

<template>
  <PageHeader title="Time report">
    <Button variant="outline" as-child><a :href="`/api/reports/time.csv?${query}`" download><DownloadIcon />Download CSV</a></Button>
  </PageHeader>

  <div class="mb-3 grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-4 2xl:grid-cols-7">
    <AppSelect :model-value="range" :options="[...ranges, ...(range === 'other' ? [{ value: 'other', label: 'Other dates' }] : [])]" aria-label="Dates" @update:model-value="chooseRange" />
    <DatePicker :model-value="from" :max="to" aria-label="From" @update:model-value="set({ from: $event, to })" />
    <DatePicker :model-value="to" :min="from" aria-label="To" @update:model-value="set({ from, to: $event })" />
    <AppCombobox :model-value="Number(text('client'))" :options="clients" search="Search clients" aria-label="Client" @update:model-value="set({ client: $event, project: 0 })" />
    <AppCombobox :model-value="Number(text('project'))" :options="projects" search="Search projects" aria-label="Project" @update:model-value="set({ project: $event })" />
    <AppCombobox :model-value="Number(text('user'))" :options="people" search="Search people" aria-label="Person" @update:model-value="set({ user: $event })" />
    <AppSelect :model-value="text('billable')" :options="billing" aria-label="Billable" @update:model-value="set({ billable: $event })" />
  </div>

  <ErrorNote :message="error" class="mb-3" />
  <template v-if="report && !error">
    <EmptyState v-if="!report.count" title="No time matches" description="Try other dates, or fewer choices." />
    <div v-else class="space-y-3">
      <StatStrip>
        <StatTile label="Hours" :value="clock(report.totalMinutes)" />
        <StatTile label="Billable" :value="clock(report.billableMinutes)" :note="percent(report.billableMinutes, report.totalMinutes)" />
        <StatTile label="Not billable" :value="clock(report.totalMinutes - report.billableMinutes)" />
        <StatTile label="Entries" :value="report.count.toLocaleString('en-GB')" />
      </StatStrip>
      <Tabs v-model="show" class="max-w-full overflow-x-auto">
        <TabsList>
          <TabsTrigger value="clients">Clients</TabsTrigger><TabsTrigger value="projects">Projects</TabsTrigger>
          <TabsTrigger value="people">People</TabsTrigger><TabsTrigger value="entries">Entries</TabsTrigger>
        </TabsList>
      </Tabs>
      <Card class="gap-0 py-1">
        <CardContent>
          <Table v-if="show !== 'entries'">
            <TableHeader>
              <TableRow>
                <TableHead>{{ heading[show] }}</TableHead><TableHead v-if="show === 'projects'" class="max-sm:hidden">Client</TableHead>
                <TableHead class="text-right">Hours</TableHead><TableHead class="text-right">Billable</TableHead><TableHead class="text-right max-sm:hidden">Share of hours</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow v-for="r in rows" :key="r.name + r.detail">
                <TableCell class="font-medium whitespace-normal">{{ r.name || 'Internal' }}</TableCell>
                <TableCell v-if="show === 'projects'" class="text-muted-foreground max-sm:hidden">{{ r.detail || 'Internal' }}</TableCell>
                <TableCell class="text-right">{{ clock(r.totalMinutes) }}</TableCell>
                <TableCell class="text-right">{{ clock(r.billableMinutes) }}</TableCell>
                <TableCell class="text-right text-muted-foreground max-sm:hidden">{{ percent(r.totalMinutes, report.totalMinutes) }}</TableCell>
              </TableRow>
            </TableBody>
          </Table>
          <template v-else>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Date</TableHead><TableHead class="max-md:hidden">Person</TableHead><TableHead class="max-lg:hidden">Project</TableHead><TableHead>What</TableHead><TableHead class="text-right">Hours</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow v-for="e in report.entries" :key="e.id">
                  <TableCell class="align-top text-muted-foreground">{{ mediumDate(e.workedOn) }}</TableCell>
                  <TableCell class="align-top max-md:hidden">{{ e.userName }}</TableCell>
                  <TableCell class="max-w-64 truncate align-top max-lg:hidden">{{ e.clientName ? `${e.clientName}: ` : '' }}{{ e.projectName }}</TableCell>
                  <TableCell class="whitespace-normal">
                    {{ e.description }}
                    <Badge v-if="!e.billable" variant="outline" class="ml-1">Not billable</Badge>
                    <Badge v-if="e.countsIn !== e.workedOn.slice(0, 7)" variant="outline" class="ml-1">Counts in {{ longMonth(e.countsIn) }}</Badge>
                    <p class="text-xs text-muted-foreground lg:hidden"><span class="md:hidden">{{ e.userName }}, </span>{{ e.projectName }}</p>
                  </TableCell>
                  <TableCell class="text-right align-top">{{ clock(e.minutes) }}</TableCell>
                </TableRow>
              </TableBody>
            </Table>
            <p v-if="report.count > report.entries.length" class="py-2 text-center text-xs text-muted-foreground">These are the latest {{ report.entries.length }}. The CSV has all {{ report.count.toLocaleString('en-GB') }}.</p>
          </template>
        </CardContent>
      </Card>
    </div>
  </template>
</template>
