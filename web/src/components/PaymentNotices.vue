<script setup lang="ts">
import { Button } from '@/components/ui/button'
import { api, keepFocus, useLoad } from '../api'
import { can } from '../session'
import type { PaymentStatus } from '../types'
import PaymentProblem from './PaymentProblem.vue'

// On the list of invoices: online payments that somebody has to look into.
const emit = defineEmits<{ changed: [] }>()
const { data: status, reload } = useLoad(() => api.get<PaymentStatus>('/payment-status'))
const changed = async () => {
  await reload()
  keepFocus()
  emit('changed')
}
</script>

<template>
  <div v-if="status && (status.problem || status.unfollowed || status.payments.length)" class="mb-3 space-y-2 text-sm">
    <div v-if="status.problem || status.unfollowed" class="flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-card px-3 py-2">
      <p class="text-destructive">{{ status.problem ? 'Clients cannot pay online at the moment.' : 'Hoursettle cannot follow a payment that was made before.' }} {{ status.problem || status.unfollowed }} {{ can('admin') ? '' : 'Tell an admin.' }}</p>
      <Button v-if="can('admin')" variant="outline" size="sm" as-child><RouterLink to="/online-payment">Online payment</RouterLink></Button>
    </div>
    <PaymentProblem v-for="p in status.payments" :key="p.id" :payment="p" @changed="changed" />
  </div>
</template>
