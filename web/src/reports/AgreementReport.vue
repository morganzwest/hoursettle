<script setup lang="ts">
import { computed } from 'vue'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableFooter, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import EmptyState from '../components/EmptyState.vue'
import StatStrip from '../components/StatStrip.vue'
import StatTile from '../components/StatTile.vue'
import { clock, longMonth, money, roughMoney } from '../format'
import type { AgreementReport } from '../types'

const props = defineProps<{ report: AgreementReport }>()
const total = computed(() => props.report.feesPence + props.report.extraPence)
const open = computed(() => props.report.rows.some((r) => r.openMonths))
const months = computed(() => (props.report.from === props.report.to ? longMonth(props.report.from) : `${longMonth(props.report.from)} to ${longMonth(props.report.to)}`))
const perHour = computed(() => (props.report.usedMinutes ? money(Math.round((total.value * 60) / props.report.usedMinutes)) : 'None yet'))
</script>

<template>
  <EmptyState v-if="!report.rows.length && !report.fixed.length && !report.prepaid.length" title="No agreements in these months" />
  <div v-else class="space-y-10">
    <StatStrip v-if="report.rows.length">
      <StatTile label="Agreed fees" :value="roughMoney(report.feesPence)" note="before tax" />
      <StatTile label="Overage charges" :value="roughMoney(report.extraPence)" />
      <StatTile label="Hours used" :value="clock(report.usedMinutes)" />
      <StatTile label="Earned per hour" :value="perHour" />
      <StatTile label="Hours waived" :value="clock(report.waivedMinutes)" />
    </StatStrip>
    <Card v-if="report.rows.length">
      <CardHeader>
        <CardTitle>Agreements</CardTitle>
        <CardDescription>Whole months, {{ months }}. Only the dates, team and client chosen above apply here.{{ open ? ' Some of these months are still open, so their figures can change.' : '' }}{{ report.elsewhere ? ' Months that were invoiced elsewhere are left out.' : '' }}</CardDescription>
      </CardHeader>
      <CardContent>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Agreement</TableHead><TableHead class="text-right whitespace-normal max-sm:hidden">Allowed</TableHead><TableHead class="text-right whitespace-normal">Used</TableHead><TableHead class="text-right whitespace-normal max-lg:hidden">Charged as over</TableHead>
              <TableHead class="text-right whitespace-normal max-lg:hidden">Waived</TableHead><TableHead class="text-right whitespace-normal max-md:hidden">Fees</TableHead><TableHead class="text-right whitespace-normal max-md:hidden">Hours over</TableHead>
              <TableHead class="text-right whitespace-normal">Total</TableHead><TableHead class="text-right whitespace-normal max-sm:hidden">Per hour</TableHead><TableHead class="text-right whitespace-normal max-lg:hidden">Open months</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-for="r in report.rows" :key="r.id">
              <TableCell class="whitespace-normal"><RouterLink :to="`/agreements/${r.id}`" class="font-medium hover:underline">{{ r.clientName }}</RouterLink> <span class="text-muted-foreground">{{ r.name }}</span></TableCell>
              <TableCell class="text-right max-sm:hidden">{{ r.unlimited ? '' : clock(r.allowedMinutes) }}</TableCell>
              <TableCell class="text-right" :class="{ 'text-over-text': !r.unlimited && r.usedMinutes > r.allowedMinutes }">{{ clock(r.usedMinutes) }}</TableCell>
              <TableCell class="text-right max-lg:hidden">{{ r.billedMinutes ? clock(r.billedMinutes) : '' }}</TableCell>
              <TableCell class="text-right max-lg:hidden">{{ r.waivedMinutes ? clock(r.waivedMinutes) : '' }}</TableCell>
              <TableCell class="text-right max-md:hidden">{{ money(r.feesPence) }}</TableCell>
              <TableCell class="text-right max-md:hidden">{{ r.extraPence ? money(r.extraPence) : '' }}</TableCell>
              <TableCell class="text-right font-medium">{{ money(r.feesPence + r.extraPence) }}</TableCell>
              <TableCell class="text-right max-sm:hidden">{{ r.perHourPence === null ? '' : money(r.perHourPence) }}</TableCell>
              <TableCell class="text-right text-muted-foreground max-lg:hidden">{{ r.openMonths || '' }}</TableCell>
            </TableRow>
          </TableBody>
          <TableFooter>
            <TableRow>
              <TableCell>Total</TableCell><TableCell class="max-sm:hidden" /><TableCell class="text-right">{{ clock(report.usedMinutes) }}</TableCell><TableCell class="max-lg:hidden" />
              <TableCell class="text-right max-lg:hidden">{{ report.waivedMinutes ? clock(report.waivedMinutes) : '' }}</TableCell><TableCell class="text-right max-md:hidden">{{ money(report.feesPence) }}</TableCell>
              <TableCell class="text-right max-md:hidden">{{ money(report.extraPence) }}</TableCell><TableCell class="text-right">{{ money(total) }}</TableCell><TableCell class="text-right max-sm:hidden">{{ report.usedMinutes ? perHour : '' }}</TableCell><TableCell class="max-lg:hidden" />
            </TableRow>
          </TableFooter>
        </Table>
      </CardContent>
    </Card>
    <Card v-if="report.fixed.length">
      <CardHeader><CardTitle>Fixed prices</CardTitle><CardDescription>Projects worked on in these months, over their whole life.</CardDescription></CardHeader>
      <CardContent>
        <Table>
          <TableHeader><TableRow><TableHead>Project</TableHead><TableHead class="text-right">Price</TableHead><TableHead class="text-right max-sm:hidden">Estimate</TableHead><TableHead class="text-right">Used</TableHead><TableHead class="text-right max-sm:hidden">Per hour</TableHead></TableRow></TableHeader>
          <TableBody>
            <TableRow v-for="r in report.fixed" :key="r.id">
              <TableCell class="whitespace-normal"><RouterLink :to="`/agreements/${r.id}`" class="font-medium hover:underline">{{ r.clientName }}</RouterLink> <span class="text-muted-foreground">{{ r.name }}</span></TableCell>
              <TableCell class="text-right">{{ money(r.feePence) }}</TableCell><TableCell class="text-right max-sm:hidden">{{ r.estimateMinutes === null ? 'None' : clock(r.estimateMinutes) }}</TableCell>
              <TableCell class="text-right" :class="{ 'text-over-text': r.estimateMinutes !== null && r.usedMinutes > r.estimateMinutes }">{{ clock(r.usedMinutes) }}</TableCell>
              <TableCell class="text-right max-sm:hidden">{{ r.perHourPence === null ? '' : money(r.perHourPence) }}</TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </CardContent>
    </Card>
    <Card v-if="report.prepaid.length">
      <CardHeader><CardTitle>Prepaid hours</CardTitle><CardDescription>The price is of the hours added, before any discount. What is left is as it stood on the last day.</CardDescription></CardHeader>
      <CardContent>
        <Table>
          <TableHeader><TableRow><TableHead>Agreement</TableHead><TableHead class="text-right max-sm:hidden">Added</TableHead><TableHead class="text-right">Used</TableHead><TableHead class="text-right max-sm:hidden">Expired</TableHead><TableHead class="text-right">Left</TableHead><TableHead class="text-right max-sm:hidden">Price</TableHead></TableRow></TableHeader>
          <TableBody>
            <TableRow v-for="r in report.prepaid" :key="r.id">
              <TableCell class="whitespace-normal"><RouterLink :to="`/agreements/${r.id}`" class="font-medium hover:underline">{{ r.clientName }}</RouterLink> <span class="text-muted-foreground">{{ r.name }}</span><p v-if="r.pricePence" class="text-xs text-muted-foreground sm:hidden">{{ money(r.pricePence) }}</p></TableCell>
              <TableCell class="text-right max-sm:hidden">{{ r.addedMinutes ? clock(r.addedMinutes) : '' }}</TableCell><TableCell class="text-right">{{ clock(r.usedMinutes) }}</TableCell><TableCell class="text-right max-sm:hidden">{{ r.expiredMinutes ? clock(r.expiredMinutes) : '' }}</TableCell>
              <TableCell class="text-right" :class="{ 'text-over-text': r.leftMinutes < 0 }">{{ r.leftMinutes < 0 ? `${clock(-r.leftMinutes)} over` : clock(r.leftMinutes) }}</TableCell>
              <TableCell class="text-right max-sm:hidden">{{ r.pricePence ? money(r.pricePence) : '' }}</TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </CardContent>
    </Card>
  </div>
</template>
