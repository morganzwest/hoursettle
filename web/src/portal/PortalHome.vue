<script setup lang="ts">
import { DownloadIcon } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, useChoice, useLoad } from '../api'
import AppSelect from '../components/AppSelect.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import HoursBar from '../components/HoursBar.vue'
import InvoiceTable from '../components/InvoiceTable.vue'
import MonthChart from '../components/MonthChart.vue'
import { clock, longDate, longMonth, mediumDate, money, monthName, monthRange, short, words } from '../format'
import type { PortalHome, PortalTime } from '../types'
import PortalAnswers from './PortalAnswers.vue'
import PortalRequests from './PortalRequests.vue'

// What a client sees. Staff see the same thing when they check it, from a
// different address.
const props = defineProps<{ api: string; invoices: string; preview?: boolean }>()
const { data: home, error, reload: refresh } = useLoad(() => api.get<PortalHome>(props.api + '/home'))

const months = computed(() => [...(home.value?.months ?? [])].reverse())
const month = ref<string>()
watch(months, (list) => (month.value ??= list[0]?.month))
const { data: time, shown, old, error: timeError } = useChoice(() => month.value, async (m) => (m ? api.get<PortalTime>(`${props.api}/time?month=${m}`) : null))

/** The months up to the latest one, with none left out. */
const chart = computed(() => {
  const last = months.value[0]?.month
  if (!last || months.value.length < 2) return []
  const all = Array.from({ length: 12 }, (_, i) => monthRange(last, i - 11)[0].slice(0, 7))
  const first = months.value.at(-1)!.month
  return all.filter((m) => m >= first).map((m) => ({ month: m, value: months.value.find((x) => x.month === m)?.minutes ?? 0 }))
})
const answered = computed(() => home.value?.requests?.filter((r) => r.status !== 'waiting') ?? [])
const has = (key: 'person' | 'description') => time.value?.entries?.some((e) => e[key]) ?? false
</script>

<template>
  <ErrorNote :message="error" />
  <div v-if="home" class="space-y-10">
    <p v-if="home.welcome" class="max-w-prose whitespace-pre-line text-muted-foreground">{{ home.welcome }}</p>
    <PortalRequests v-if="home.requests" :home="home" :preview="preview" :refresh="refresh" />
    <div v-if="home.hours || chart.length" class="grid gap-x-14 gap-y-10" :class="{ 'md:grid-cols-2': home.hours && chart.length }">
      <Card v-if="home.hours">
        <CardHeader><CardTitle>Your hours</CardTitle></CardHeader>
        <CardContent>
          <ul class="space-y-4">
            <li v-for="h in home.hours" :key="h.agreementId">
              <p class="mb-0.5 flex flex-wrap justify-between gap-x-3"><span class="font-medium">{{ h.agreementName }}</span><span class="text-muted-foreground">{{ h.last ? `For the period to the end of ${monthName(h.last)}` : h.kind === 'prepaid' ? 'Prepaid' : 'Estimate' }}</span></p>
              <HoursBar :used="h.usedMinutes" :allowed="h.allowedMinutes" :extra="h.extraMinutes" />
              <p v-if="h.expires" class="mt-1 text-xs text-muted-foreground">{{ words(h.expiringMinutes!) }} to use by {{ longDate(h.expires) }}.</p>
              <p v-if="h.through" class="mt-1 text-xs text-muted-foreground">Work is counted to the end of {{ longMonth(h.through) }}.</p>
              <p v-else-if="!home.view.openMonths" class="mt-1 text-xs text-muted-foreground">Work is not counted until its month is closed.</p>
            </li>
          </ul>
        </CardContent>
      </Card>
      <Card v-if="chart.length">
        <CardHeader><CardTitle>Hours each month</CardTitle></CardHeader>
        <CardContent class="mt-auto"><MonthChart label="Hours each month" :points="chart" :format="short" :finished="!home.view.openMonths" /></CardContent>
      </Card>
    </div>

    <PortalAnswers v-if="answered.length" :requests="answered" :tax="home.taxLabel" />

    <section v-if="home.invoices" aria-labelledby="portal-invoices">
      <div class="mb-3 flex flex-wrap items-baseline justify-between gap-2">
        <h2 id="portal-invoices" class="text-base font-semibold">Invoices</h2>
        <p v-if="home.unpaidPence || home.arrivingPence" class="text-muted-foreground">
          <template v-if="home.unpaidPence"><span class="font-medium text-foreground">{{ money(home.unpaidPence) }}</span> to pay</template>{{ home.unpaidPence && home.arrivingPence ? ', ' : '' }}<template v-if="home.arrivingPence"><span class="font-medium text-foreground">{{ money(home.arrivingPence) }}</span> on its way</template>
        </p>
      </div>
      <InvoiceTable :invoices="home.invoices" :base="invoices" portal />
    </section>

    <Card v-if="time || timeError">
      <CardHeader>
        <CardTitle class="text-base">Time</CardTitle>
        <CardDescription v-if="time && !timeError" class="transition-opacity" :class="{ 'opacity-50': old }">{{ clock(time.totalMinutes) }} hours in {{ longMonth(shown!) }}</CardDescription>
        <CardAction class="flex gap-2">
          <AppSelect v-model="month" :options="months.map((m) => ({ value: m.month, label: longMonth(m.month) }))" class="w-40" aria-label="Month" />
          <Button v-if="home.view.downloads" variant="outline" as-child><a :href="`/api${props.api}/time.xlsx?month=${month}`" download><DownloadIcon /><span class="max-sm:sr-only">Excel</span></a></Button>
        </CardAction>
      </CardHeader>
      <CardContent v-if="timeError"><ErrorNote :message="timeError" /></CardContent>
      <CardContent v-else-if="time" class="space-y-4 transition-opacity" :class="{ 'opacity-50': old }" :aria-busy="old">
        <div class="grid gap-x-8 gap-y-3" :class="{ 'sm:grid-cols-2': time.people }">
          <section v-for="[title, rows] in [['Projects', time.projects], ['People', time.people]] as const" v-show="rows?.length" :key="title" :aria-label="title">
            <p class="mb-1 text-xs text-muted-foreground">{{ title }}</p>
            <dl><div v-for="r in rows" :key="r.name" class="flex justify-between gap-3 border-t py-1.5"><dt>{{ r.name }}</dt><dd>{{ clock(r.minutes) }}</dd></div></dl>
          </section>
        </div>
        <Table v-if="time.entries">
          <TableHeader>
            <TableRow>
              <TableHead>Date</TableHead><TableHead v-if="has('person')" class="max-md:hidden">Person</TableHead><TableHead :class="{ 'max-md:hidden': has('description') }">Project</TableHead>
              <TableHead v-if="has('description')">Work</TableHead><TableHead class="text-right">Hours</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-for="(e, i) in time.entries" :key="i">
              <TableCell class="align-top text-muted-foreground">{{ mediumDate(e.workedOn) }}</TableCell>
              <TableCell v-if="has('person')" class="align-top max-md:hidden">{{ e.person }}</TableCell>
              <TableCell class="align-top" :class="{ 'max-md:hidden': has('description') }">{{ e.project }}<Badge v-if="!e.billable && !has('description')" variant="outline" class="ml-1">Not charged</Badge></TableCell>
              <TableCell v-if="has('description')" class="whitespace-normal">
                {{ e.description }}<Badge v-if="!e.billable" variant="outline" class="ml-1">Not charged</Badge>
                <p class="text-xs text-muted-foreground md:hidden">{{ [e.person, e.project].filter(Boolean).join(', ') }}</p>
              </TableCell>
              <TableCell class="text-right align-top">{{ clock(e.minutes) }}</TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </CardContent>
    </Card>
    <EmptyState v-else-if="!home.hours && !home.invoices && !home.requests && !months.length" title="Nothing here yet" />
  </div>
</template>
