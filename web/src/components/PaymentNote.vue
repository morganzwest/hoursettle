<script setup lang="ts">
import { computed } from 'vue'
import { exactly, money } from '../format'
import type { Invoice, Payment } from '../types'
import PaymentProblem from './PaymentProblem.vue'

// Above an invoice: how it was paid online.
const props = defineProps<{ invoice: Invoice; payments: Payment[] }>()
defineEmits<{ changed: [] }>()
const shown = computed(() => props.payments.filter((p) => ['processing', 'paid', 'failed'].includes(p.status) && !needsLook(p)).slice(0, 3))
const fits: Record<string, string> = { failed: 'issued', marked: 'paid', removed: 'paid' }
// One that failed no longer matters once the invoice is settled, or somebody tries again.
const needsLook = (p: Payment) => !!p.problem && !p.dealtWithBy && (!fits[p.problem] || (props.invoice.status === fits[p.problem] && p.id === tried.value?.id))
const tried = computed(() => props.payments.find((p) => ['processing', 'paid', 'failed'].includes(p.status)))
const problems = computed(() => props.payments.filter(needsLook))
/** Paid, and then marked as unpaid by hand. */
const undone = computed(() => props.invoice.status === 'issued' && props.payments.some((p) => p.status === 'paid' && !p.problem))
const said = (p: Payment) => {
  switch (p.status) {
    case 'processing': return `A payment has been on its way since ${exactly(p.at)}.`
    case 'failed': return `A payment did not go through, ${exactly(p.at)}. Nothing was taken.`
  }
  return p.dealtWithBy ? `${money(p.amountPence)} came online, ${exactly(p.at)}. ${p.dealtWithBy} dealt with it.` : `Paid online, ${exactly(p.at)}.`
}
</script>

<template>
  <div v-if="shown.length || problems.length" class="mx-auto mb-3 max-w-3xl space-y-2 text-sm print:hidden">
    <PaymentProblem here v-for="p in problems" :key="p.id" :payment="{ ...p, number: invoice.number }" @changed="$emit('changed')" />
    <div v-if="shown.length" class="space-y-1.5 rounded-lg border bg-muted/50 px-3 py-2">
      <div v-for="p in shown" :key="p.id">
        <p>{{ said(p) }}</p>
        <p class="text-xs wrap-anywhere text-muted-foreground">
          {{ money(p.amountPence) }}. {{ p.openedBy }} opened the payment page.{{ p.payerEmail ? ` ${p.payerEmail} was given to Stripe.` : '' }}{{ p.reference ? ` Stripe reference ${p.reference}.` : '' }}
        </p>
      </div>
      <p v-if="undone" class="text-muted-foreground">It was then marked as unpaid. If you sent the money back and it is no longer owed, void it.</p>
    </div>
  </div>
</template>
