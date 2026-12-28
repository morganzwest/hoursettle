<script setup lang="ts">
import { computed } from 'vue'
import { Button } from '@/components/ui/button'
import { api, useAction } from '../api'
import { amountIn, invoiceNumber } from '../format'
import type { Payment } from '../types'
import ErrorNote from './ErrorNote.vue'

// An online payment that somebody has to look into.
const props = defineProps<{ payment: Payment }>()
const emit = defineEmits<{ changed: [] }>()
/** Nothing has come, as far as Hoursettle knows. */
const missing = computed(() => props.payment.problem === 'slow' || props.payment.problem === 'lost')
const said = computed((): [string, string] => {
  const p = props.payment
  const amount = amountIn(p.amountPence, p.currency)
  const invoice = p.number ? `invoice ${invoiceNumber(p.number)}` : 'an invoice'
  switch (p.problem) {
    case 'void': return [`${amount} arrived for ${invoice} after it was voided.`, 'Send it back in Stripe.']
    case 'twice': return [`${amount} arrived for ${invoice}, which was paid already.`, 'Send it back in Stripe.']
    case 'mismatch': return [`${amount} arrived for ${invoice}, which is not what was asked for.`, 'The invoice is as it was. Look at the payment in Stripe.']
    case 'unknown': return [`${amount} arrived in Stripe for an invoice, but there is no record of asking for it.`, 'This can happen after going back to a backup. Find out in Stripe what it was for, then mark that invoice as paid.']
    case 'slow': return [`${amount} for ${invoice} has been on its way for over two weeks.`, 'Look at it in Stripe. If it failed, say so here, and the client can pay again.']
  }
  return [`Stripe does not know about ${amount} for ${invoice}, which somebody began to pay.`, 'Look in Stripe. If it is not there, say so here, and the client can pay again.']
})
const { busy, error, run } = useAction()
const settle = () => run(async () => { await api.post(`/payments/${props.payment.id}/dealt-with`); emit('changed') })
</script>

<template>
  <div class="rounded-lg border border-over/40 bg-over/10 px-3 py-2">
    <div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
      <div class="min-w-0 flex-1 basis-72">
        <p><span class="font-medium">{{ said[0] }}</span> {{ said[1] }}</p>
        <p class="text-xs wrap-anywhere text-muted-foreground"><template v-if="payment.reference">Stripe reference {{ payment.reference }}</template><template v-if="payment.reference && payment.payerEmail">, </template>{{ payment.payerEmail ? `paid by ${payment.payerEmail}` : '' }}</p>
      </div>
      <Button variant="outline" size="sm" :aria-disabled="busy" @click="settle">{{ missing ? 'It did not arrive' : 'Dealt with' }}</Button>
    </div>
    <ErrorNote :message="error" class="mt-2" />
  </div>
</template>
