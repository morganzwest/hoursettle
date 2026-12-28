<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { invoiceNumber, longMonth, mediumDate, money, shortDate, shortMonth } from '../format'
import type { InvoiceSummary } from '../types'
import InvoiceStatus from './InvoiceStatus.vue'

const props = withDefaults(defineProps<{ invoices: InvoiceSummary[]; showClient?: boolean; base?: string; portal?: boolean; notEmailed?: number[] }>(), { base: '/invoices' })
const router = useRouter()
const step = 100
const most = ref(step)
watch(() => props.invoices, () => (most.value = step))
const what = (i: InvoiceSummary) => i.agreementName + (i.month ? `, ${longMonth(i.month)}` : '')
const shown = computed(() => props.invoices.slice(0, most.value))
</script>

<template>
  <Card class="gap-0 py-1">
    <CardContent>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Invoice</TableHead><TableHead v-if="showClient" class="max-sm:hidden">Client</TableHead><TableHead class="max-md:hidden">For</TableHead>
            <TableHead class="max-lg:hidden">Reference</TableHead><TableHead class="max-lg:hidden">Issued</TableHead><TableHead class="max-sm:hidden">Due</TableHead>
            <TableHead>Status</TableHead><TableHead class="text-right">Total</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-for="i in shown" :key="i.id" class="cursor-pointer" :class="{ 'text-muted-foreground': i.status === 'void' }" @click="router.push(`${base}/${i.id}`)">
            <TableCell class="max-sm:align-top max-sm:whitespace-normal"><RouterLink :to="`${base}/${i.id}`" class="font-medium hover:underline" @click.stop>{{ i.number ? invoiceNumber(i.number) : 'Draft' }}</RouterLink><p v-if="showClient" class="text-xs wrap-anywhere text-muted-foreground sm:hidden">{{ i.clientName }}</p><p class="text-xs text-muted-foreground max-sm:wrap-anywhere sm:max-w-48 sm:truncate md:hidden">{{ i.agreementName }}<template v-if="i.month">, <span class="whitespace-nowrap">{{ shortMonth(i.month) }} {{ i.month.slice(0, 4) }}</span></template></p></TableCell>
            <TableCell v-if="showClient" class="max-w-56 truncate max-sm:hidden">{{ i.clientName }}</TableCell>
            <TableCell class="max-w-72 truncate max-md:hidden" :title="what(i)">{{ what(i) }}</TableCell>
            <TableCell class="max-w-40 truncate text-muted-foreground max-lg:hidden">{{ i.reference }}</TableCell>
            <TableCell class="text-muted-foreground max-lg:hidden">{{ i.issuedOn ? mediumDate(i.issuedOn) : '' }}</TableCell>
            <TableCell class="max-sm:hidden">{{ i.dueOn ? mediumDate(i.dueOn) : '' }}</TableCell>
            <TableCell class="max-sm:align-top"><InvoiceStatus :invoice="i" :portal="portal" short /><p v-if="i.dueOn && i.status === 'issued'" class="mt-0.5 text-xs text-muted-foreground max-[23rem]:whitespace-normal sm:hidden">Due {{ shortDate(i.dueOn) }}</p><p v-if="i.paymentFailed" class="mt-0.5 text-xs text-muted-foreground max-[23rem]:whitespace-normal">Payment failed</p><p v-if="notEmailed?.includes(i.id)" class="mt-0.5 text-xs text-destructive">Not emailed</p><p v-if="i.hidden" class="mt-0.5 text-xs text-muted-foreground">Not in portal</p></TableCell>
            <TableCell class="text-right max-sm:align-top" :class="{ 'line-through': i.status === 'void' }">{{ money(i.totalPence) }}</TableCell>
          </TableRow>
        </TableBody>
      </Table>
      <Button v-if="invoices.length > most" variant="ghost" class="w-full" @click="most += step">Show more ({{ invoices.length - most }} left)</Button>
    </CardContent>
  </Card>
</template>
