<script setup lang="ts">
import { useRouter } from 'vue-router'
import { Card, CardContent } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { invoiceNumber, longDate, longMonth, money } from '../format'
import type { InvoiceSummary } from '../types'
import InvoiceStatus from './InvoiceStatus.vue'

defineProps<{ invoices: InvoiceSummary[]; showClient?: boolean }>()
const router = useRouter()
</script>

<template>
  <Card class="py-1">
    <CardContent>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Invoice</TableHead><TableHead v-if="showClient" class="max-sm:hidden">Client</TableHead><TableHead class="max-md:hidden">For</TableHead>
            <TableHead class="max-sm:hidden">Due</TableHead><TableHead>Status</TableHead><TableHead class="text-right">Total</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-for="i in invoices" :key="i.id" class="cursor-pointer" :class="{ 'text-muted-foreground': i.status === 'void' }" @click="router.push(`/invoices/${i.id}`)">
            <TableCell class="py-3"><RouterLink :to="`/invoices/${i.id}`" class="font-medium hover:underline" @click.stop>{{ i.number ? invoiceNumber(i.number) : 'Draft' }}</RouterLink><p v-if="showClient" class="text-xs text-muted-foreground sm:hidden">{{ i.clientName }}</p></TableCell>
            <TableCell v-if="showClient" class="max-sm:hidden">{{ i.clientName }}</TableCell>
            <TableCell class="max-md:hidden">{{ i.agreementName }}{{ i.month ? `, ${longMonth(i.month)}` : '' }}</TableCell>
            <TableCell class="max-sm:hidden">{{ i.dueOn ? longDate(i.dueOn) : '' }}</TableCell>
            <TableCell><InvoiceStatus :invoice="i" /></TableCell>
            <TableCell class="text-right" :class="{ 'line-through': i.status === 'void' }">{{ money(i.totalPence) }}</TableCell>
          </TableRow>
        </TableBody>
      </Table>
    </CardContent>
  </Card>
</template>
