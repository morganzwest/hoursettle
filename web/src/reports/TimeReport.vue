<script setup lang="ts">
import { computed } from 'vue'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableFooter, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import AppSelect from '../components/AppSelect.vue'
import EmptyState from '../components/EmptyState.vue'
import StatStrip from '../components/StatStrip.vue'
import StatTile from '../components/StatTile.vue'
import { clock, longMonth, mediumDate, monthRange, shortDate, shortMonth, shortWeekday } from '../format'
import type { Group, ReportRow, TimeReport } from '../types'
import TrendChart from './TrendChart.vue'

interface Layout { group: Group | 'entry'; then: string; across: string }
// The rows are in the layout they were loaded with. The one just chosen is only
// for the fields, until its own rows come.
const props = defineProps<Layout & { report: TimeReport; chosen: Layout; old?: boolean; failed?: boolean }>()
const emit = defineEmits<{ set: [Record<string, string | null>] }>()

const groups = [
  { value: 'client', label: 'Client' }, { value: 'project', label: 'Project' }, { value: 'person', label: 'Person' }, { value: 'agreement', label: 'Agreement' },
  { value: 'month', label: 'Month' }, { value: 'week', label: 'Week' }, { value: 'day', label: 'Day' },
]
const firsts = [...groups, { value: 'entry', label: 'Each entry' }]
const thens = computed(() => [{ value: '', label: 'Nothing else' }, ...groups.filter((g) => g.value !== props.chosen.group)])
const acrosses = [{ value: '', label: 'Totals only' }, { value: 'month', label: 'Months' }, { value: 'week', label: 'Weeks' }]

const naming: Record<string, string> = { client: 'Internal', project: 'Internal', person: 'Nobody', agreement: 'Not billable' }
const name = (group: string, r: ReportRow) =>
  group === 'month' ? longMonth(r.key) : group === 'week' ? `Week from ${mediumDate(r.key)}` : group === 'day' ? `${shortWeekday(r.key)} ${mediumDate(r.key)}` : r.name || naming[group]
const detail = (group: string, r: ReportRow) => ((group === 'project' || group === 'agreement') && props.group !== 'client' ? r.detail : '')
const column = (key: string) => (props.across === 'month' ? `${shortMonth(key)} ${key.slice(2, 4)}` : shortDate(key))
/** Never 0% for some, nor 100% for less than all. */
function percent(part: number, whole: number) {
  if (!whole) return ''
  const n = Math.round((part / whole) * 100)
  return n === 0 && part ? 'under 1%' : n === 100 && part < whole ? 'over 99%' : n + '%'
}
const sum = (i: number) => props.report.rows.reduce((n, r) => n + r.cells![i]!, 0)

/** Opens a row up, by leaving in only its own time. */
const into: Record<string, (r: ReportRow) => Record<string, string | null>> = {
  client: (r) => ({ client: r.key, group: 'project' }),
  project: (r) => ({ project: r.key, group: 'entry' }),
  person: (r) => ({ user: r.key, group: 'project' }),
  month: (r) => ({ from: monthRange(r.key + '-01')[0], to: monthRange(r.key + '-01')[1], group: 'client' }),
}
const canOpen = (r: ReportRow) => props.group in into && r.key !== ''

const change = computed(() => {
  const { before, totalMinutes } = props.report
  if (!before.totalMinutes) return `None from ${mediumDate(before.from)} to ${mediumDate(before.to)}`
  const by = Math.round((totalMinutes / before.totalMinutes - 1) * 100)
  return `${by > 0 ? '+' : by < 0 ? '−' : ''}${Math.abs(by)}% on ${mediumDate(before.from)} to ${mediumDate(before.to)}`
})
</script>

<template>
  <template v-if="!report.count"><EmptyState v-if="!failed" title="No time matches" description="Try other dates, or fewer choices." class="transition-opacity" :class="{ 'opacity-50': old }" :aria-busy="old" /></template>
  <div v-else class="space-y-10">
    <div v-if="!failed" class="space-y-10 transition-opacity" :class="{ 'opacity-50': old }" :aria-busy="old">
    <StatStrip>
      <StatTile label="Hours" :value="clock(report.totalMinutes)" :note="change" />
      <StatTile label="Billable" :value="clock(report.billableMinutes)" :note="percent(report.billableMinutes, report.totalMinutes)" />
      <StatTile label="Not billable" :value="clock(report.totalMinutes - report.billableMinutes)" />
      <StatTile label="Entries" :value="report.count.toLocaleString('en-GB')" />
    </StatStrip>
    <Card v-if="report.trend.points.length > 1">
      <CardHeader><CardTitle>Hours each {{ report.trend.unit }}</CardTitle></CardHeader>
      <CardContent><TrendChart :trend="report.trend" /></CardContent>
    </Card>
    </div>

    <Card>
      <CardHeader class="flex flex-wrap items-center gap-2">
        <span class="text-muted-foreground">Group by</span>
        <AppSelect :model-value="chosen.group" :options="firsts" size="sm" class="w-40" aria-label="Group by" @update:model-value="emit('set', { group: $event!, then: $event === chosen.then ? null : chosen.then })" />
        <template v-if="chosen.group !== 'entry'">
          <span class="text-muted-foreground">then</span>
          <AppSelect :model-value="chosen.then" :options="thens" size="sm" class="w-40" aria-label="Then by" @update:model-value="emit('set', { then: $event! })" />
          <span class="text-muted-foreground">across</span>
          <AppSelect :model-value="chosen.across" :options="acrosses" size="sm" class="w-40" aria-label="Across the top" @update:model-value="emit('set', { across: $event! })" />
        </template>
      </CardHeader>
      <CardContent v-if="!failed" class="transition-opacity" :class="{ 'opacity-50': old }" :aria-busy="old">
        <Table v-if="group !== 'entry'">
          <TableHeader>
            <TableRow>
              <TableHead>{{ firsts.find((g) => g.value === group)!.label }}</TableHead>
              <TableHead v-for="c in report.columns" :key="c" class="text-right">{{ column(c) }}</TableHead>
              <TableHead class="text-right">Hours</TableHead><TableHead class="text-right">Billable</TableHead>
              <TableHead v-if="!report.columns.length" class="text-right max-sm:hidden">Share of hours</TableHead><TableHead v-if="!report.columns.length" class="text-right max-md:hidden">Entries</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <template v-for="r in report.rows" :key="r.key">
              <TableRow :class="{ 'bg-muted/40': then }">
                <TableCell class="font-medium" :class="{ 'whitespace-normal': !report.columns.length }">
                  <button v-if="canOpen(r)" type="button" class="text-left hover:underline" :title="`Show only ${name(group, r)}`" @click="emit('set', { then: null, ...into[group]!(r) })">{{ name(group, r) }}</button>
                  <template v-else>{{ name(group, r) }}</template>
                  <span v-if="detail(group, r)" class="ml-2 font-normal text-muted-foreground">{{ detail(group, r) }}</span>
                </TableCell>
                <TableCell v-for="(m, i) in r.cells" :key="i" class="text-right" :class="{ 'text-muted-foreground/50': !m }">{{ m ? clock(m) : '0' }}</TableCell>
                <TableCell class="text-right font-medium">{{ clock(r.totalMinutes) }}</TableCell><TableCell class="text-right">{{ clock(r.billableMinutes) }}</TableCell>
                <TableCell v-if="!report.columns.length" class="text-right text-muted-foreground max-sm:hidden">{{ percent(r.totalMinutes, report.totalMinutes) }}</TableCell>
                <TableCell v-if="!report.columns.length" class="text-right text-muted-foreground max-md:hidden">{{ r.count.toLocaleString('en-GB') }}</TableCell>
              </TableRow>
              <TableRow v-for="n in r.rows" :key="r.key + '/' + n.key">
                <TableCell class="pl-6" :class="{ 'whitespace-normal': !report.columns.length }">{{ name(then, n) }}<span v-if="detail(then, n)" class="ml-2 text-muted-foreground">{{ detail(then, n) }}</span></TableCell>
                <TableCell v-for="(m, i) in n.cells" :key="i" class="text-right" :class="{ 'text-muted-foreground/50': !m }">{{ m ? clock(m) : '0' }}</TableCell>
                <TableCell class="text-right">{{ clock(n.totalMinutes) }}</TableCell><TableCell class="text-right">{{ clock(n.billableMinutes) }}</TableCell>
                <TableCell v-if="!report.columns.length" class="text-right text-muted-foreground max-sm:hidden">{{ percent(n.totalMinutes, report.totalMinutes) }}</TableCell>
                <TableCell v-if="!report.columns.length" class="text-right text-muted-foreground max-md:hidden">{{ n.count.toLocaleString('en-GB') }}</TableCell>
              </TableRow>
            </template>
          </TableBody>
          <TableFooter>
            <TableRow>
              <TableCell>Total</TableCell><TableCell v-for="(c, i) in report.columns" :key="c" class="text-right">{{ clock(sum(i)) }}</TableCell>
              <TableCell class="text-right">{{ clock(report.totalMinutes) }}</TableCell><TableCell class="text-right">{{ clock(report.billableMinutes) }}</TableCell>
              <TableCell v-if="!report.columns.length" class="max-sm:hidden" /><TableCell v-if="!report.columns.length" class="text-right max-md:hidden">{{ report.count.toLocaleString('en-GB') }}</TableCell>
            </TableRow>
          </TableFooter>
        </Table>
        <template v-else>
          <Table>
            <TableHeader>
              <TableRow><TableHead>Date</TableHead><TableHead class="max-md:hidden">Person</TableHead><TableHead class="max-lg:hidden">Project</TableHead><TableHead>What</TableHead><TableHead class="text-right">Hours</TableHead></TableRow>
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
          <p v-if="report.count > report.entries.length" class="py-2 text-center text-xs text-muted-foreground">These are the latest {{ report.entries.length }}. An export has all {{ report.count.toLocaleString('en-GB') }}.</p>
        </template>
      </CardContent>
    </Card>
  </div>
</template>
