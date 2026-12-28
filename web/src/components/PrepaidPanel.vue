<script setup lang="ts">
import { XIcon } from '@lucide/vue'
import { computed, ref } from 'vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, keepFocus } from '../api'
import { invoiceNumber, longDate, longMonth, mediumDate, money, short, words } from '../format'
import { can } from '../session'
import type { AgreementDetail, Block } from '../types'
import ConfirmDialog from './ConfirmDialog.vue'
import ForecastLine from './ForecastLine.vue'
import HoursBar from './HoursBar.vue'
import InvoiceStatus from './InvoiceStatus.vue'

// Prepaid hours: what is left, each top-up and what became of it.
const props = defineProps<{ agreement: AgreementDetail; onChanged: () => Promise<unknown> }>()
const balance = computed(() => props.agreement.balance)
const left = computed(() => (balance.value ? balance.value.allowedMinutes - balance.value.usedMinutes : 0))
const prepaid = computed(() => props.agreement.prepaid!)

const removable = (b: Block) => can('billing') && (!b.invoice || b.invoice.status === 'draft')
const picked = ref<Block>()
const removing = ref(false)
function ask(b: Block) {
  picked.value = b
  removing.value = true
}
const remove = async () => {
  await api.delete(`/agreements/${props.agreement.id}/top-ups/${picked.value!.id}`)
  void props.onChanged().then(keepFocus) // the button has gone by then
}
</script>

<template>
  <div class="grid items-start gap-3 lg:grid-cols-3">
    <Card>
      <CardHeader>
        <CardDescription>{{ left < 0 ? 'Hours over' : 'Hours left' }}</CardDescription>
        <CardTitle class="text-3xl" :class="{ 'text-over-text': left < 0 }">{{ short(Math.abs(left)) }}</CardTitle>
      </CardHeader>
      <CardContent class="space-y-3">
        <div v-if="balance">
          <HoursBar :used="balance.usedMinutes" :allowed="balance.allowedMinutes" />
          <p v-if="prepaid.blocks.some((b) => b.invoice?.status !== 'void' && !b.later)" class="mt-1 text-xs text-muted-foreground">Counted from the latest top-up.</p>
        </div>
        <p v-if="balance?.expiredMinutes">{{ words(balance.expiredMinutes) }} expired unused.</p>
        <ForecastLine v-if="balance?.forecast" :of="balance.forecast" full />
        <p v-if="left < 0" class="text-muted-foreground">The next top-up pays these off first.</p>
        <p v-if="balance?.expires && balance.forecast?.state !== 'expires'" class="text-muted-foreground">{{ words(balance.expiringMinutes!) }} to use by {{ longDate(balance.expires) }}.</p>
      </CardContent>
    </Card>
    <Card class="gap-1.5 lg:col-span-2">
      <CardHeader><CardTitle>Top-ups</CardTitle></CardHeader>
      <CardContent>
        <Table v-if="prepaid.blocks.length">
          <TableHeader>
            <TableRow>
              <TableHead>From</TableHead><TableHead class="text-right">Hours</TableHead><TableHead class="text-right">Left</TableHead><TableHead class="max-md:hidden">Use by</TableHead>
              <TableHead class="text-right max-sm:hidden">Price</TableHead><TableHead class="max-sm:hidden">Invoice</TableHead><TableHead><span class="sr-only">Actions</span></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-for="b in prepaid.blocks" :key="b.id" :class="{ 'text-muted-foreground': b.invoice?.status === 'void' }">
              <TableCell class="align-top">
                <component :is="b.invoice?.status === 'void' ? 's' : 'span'">{{ mediumDate(b.from) }}</component>
                <Badge v-if="b.later && b.invoice?.status !== 'void'" variant="outline" class="ml-1.5">Not yet</Badge>
                <p v-if="b.until && b.invoice?.status !== 'void'" class="text-xs text-muted-foreground md:hidden">Use by {{ mediumDate(b.until) }}</p>
                <p v-if="b.expiredMinutes && b.invoice?.status !== 'void'" class="text-xs text-muted-foreground sm:hidden">{{ short(b.expiredMinutes) }} expired</p>
                <component :is="b.invoice?.status === 'void' ? 's' : 'p'" class="block text-xs text-muted-foreground sm:hidden">{{ b.pricePence ? money(b.pricePence) : 'No charge' }}</component>
                <RouterLink v-if="b.invoice" :to="`/invoices/${b.invoice.id}`" class="mt-1 inline-flex items-center gap-1.5 hover:underline sm:hidden" :aria-label="b.invoice.number ? undefined : 'See the draft invoice'">
                  <template v-if="b.invoice.number">{{ invoiceNumber(b.invoice.number) }}</template><InvoiceStatus :invoice="b.invoice" />
                </RouterLink>
              </TableCell>
              <TableCell class="text-right align-top"><component :is="b.invoice?.status === 'void' ? 's' : 'span'">{{ short(b.minutes) }}</component></TableCell>
              <TableCell class="text-right align-top">
                <template v-if="b.invoice?.status !== 'void'">{{ short(b.leftMinutes) }}<p v-if="b.expiredMinutes" class="text-xs text-muted-foreground max-sm:hidden">{{ short(b.expiredMinutes) }} expired</p></template>
              </TableCell>
              <TableCell class="align-top max-md:hidden">{{ b.invoice?.status === 'void' ? '' : b.until ? mediumDate(b.until) : 'No limit' }}</TableCell>
              <TableCell class="text-right align-top max-sm:hidden"><component :is="b.invoice?.status === 'void' ? 's' : 'span'">{{ money(b.pricePence) }}</component></TableCell>
              <TableCell class="align-top max-sm:hidden">
                <RouterLink v-if="b.invoice" :to="`/invoices/${b.invoice.id}`" class="inline-flex flex-wrap items-center gap-1.5 hover:underline" :aria-label="b.invoice.number ? undefined : 'See the draft invoice'">
                  <template v-if="b.invoice.number">{{ invoiceNumber(b.invoice.number) }}</template><InvoiceStatus :invoice="b.invoice" />
                </RouterLink>
                <span v-else class="text-muted-foreground">None</span>
              </TableCell>
              <TableCell class="w-0 pl-0 text-right align-top">
                <Button v-if="removable(b)" variant="ghost" size="icon-sm" class="max-sm:size-9" :aria-label="`Remove the top-up of ${words(b.minutes)} from ${mediumDate(b.from)}`" @click="ask(b)"><XIcon /></Button>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
        <p v-else class="text-muted-foreground">No hours have been bought.</p>
      </CardContent>
    </Card>
    <Card v-if="prepaid.months.length" class="gap-1.5 lg:col-span-3">
      <CardHeader><CardTitle>Month by month</CardTitle></CardHeader>
      <CardContent>
        <Table>
          <TableHeader><TableRow><TableHead>Month</TableHead><TableHead class="text-right max-sm:hidden">Added</TableHead><TableHead class="text-right">Used</TableHead><TableHead class="text-right max-sm:hidden">Expired</TableHead><TableHead class="text-right">Left</TableHead></TableRow></TableHeader>
          <TableBody>
            <TableRow v-for="m in prepaid.months" :key="m.month">
              <TableCell class="align-top">
                {{ longMonth(m.month) }}
                <p v-if="m.addedMinutes" class="text-xs text-muted-foreground sm:hidden">{{ short(m.addedMinutes) }} added</p>
                <p v-if="m.expiredMinutes" class="text-xs text-muted-foreground sm:hidden">{{ short(m.expiredMinutes) }} expired</p>
              </TableCell>
              <TableCell class="text-right max-sm:hidden">{{ m.addedMinutes ? short(m.addedMinutes) : '' }}</TableCell>
              <TableCell class="text-right align-top">{{ m.usedMinutes ? short(m.usedMinutes) : '' }}</TableCell>
              <TableCell class="text-right max-sm:hidden">{{ m.expiredMinutes ? short(m.expiredMinutes) : '' }}</TableCell>
              <TableCell class="text-right align-top" :class="{ 'text-over-text': m.leftMinutes < 0 }">{{ m.leftMinutes < 0 ? `${short(-m.leftMinutes)} over` : short(m.leftMinutes) }}</TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </CardContent>
    </Card>
    <ConfirmDialog
      v-if="picked"
      v-model:open="removing"
      :title="`Remove these ${words(picked.minutes)}?`"
      :description="`${picked.invoice ? 'The draft invoice for them is deleted too. ' : ''}Time already logged stays, so the agreement may show as over.`"
      confirm="Remove top-up"
      destructive
      :action="remove"
    />
  </div>
</template>
