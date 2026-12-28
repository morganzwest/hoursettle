<script setup lang="ts">
import { Badge } from '@/components/ui/badge'
import type { InvoiceStatus } from '../types'

defineProps<{ invoice: { status: InvoiceStatus; overdue?: boolean }; portal?: boolean }>()
const names = { draft: 'Draft', issued: 'Issued', paid: 'Paid', void: 'Void' }
</script>

<template>
  <Badge v-if="invoice.overdue" variant="destructive">Overdue</Badge>
  <Badge v-else :variant="invoice.status === 'paid' ? 'secondary' : 'outline'" :class="{ 'border-dashed': invoice.status === 'draft' }">{{ portal && invoice.status === 'issued' ? 'To pay' : names[invoice.status] }}</Badge>
</template>
