<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button } from '@/components/ui/button'
import { api, useAction } from '../api'
import { amountIn, invoiceNumber } from '../format'
import type { Payment } from '../types'
import ConfirmDialog from './ConfirmDialog.vue'
import ErrorNote from './ErrorNote.vue'

// An online payment that somebody has to look into. On the page of its own
// invoice there is no need to link to it, or to name the client.
const props = defineProps<{ payment: Payment; here?: boolean }>()
const emit = defineEmits<{ changed: [] }>()
/** Nothing has come, as far as Hoursettle knows. */
const missing = computed(() => props.payment.problem === 'slow' || props.payment.problem === 'lost')
const never = computed(() => props.payment.problem === 'failed' || props.payment.problem === 'marked')
const amount = computed(() => amountIn(props.payment.amountPence, props.payment.currency))
const invoice = computed(() => (props.payment.number ? `invoice ${invoiceNumber(props.payment.number)}` : 'an invoice'))
/** What comes before the invoice, what comes after it, and what to do. */
const said = computed((): [string, string, string] => {
  const a = amount.value
  switch (props.payment.problem) {
    case 'void': return [`${a} arrived for`, 'after it was voided.', 'Send it back in Stripe.']
    case 'twice': return [`${a} arrived for`, 'which had been paid already.', 'If it was paid twice, send one back in Stripe. If it was marked because of this payment, there is nothing to send back.']
    case 'mismatch': return [`${a} arrived for`, 'and that is not what was asked for.', 'The invoice is as it was. Look at the payment in Stripe.']
    case 'part': return [`${a} arrived for`, 'which is also partly paid, or void, in the accounts.', `${props.payment.invoiceStatus === 'paid' ? 'It is marked as paid here. ' : ''}Look at it in the accounts, and send back in Stripe whatever is not owed.`]
    case 'removed': return [`${a} arrived for`, 'and a payment for it was then removed in the accounts.', 'It is still marked as paid. If this money was sent back and nothing else came, mark it as unpaid.']
    case 'unpaid': return [`${a} arrived for`, 'before, and another payment for it has now been removed in the accounts.', 'It is marked as unpaid. If this money was not sent back, or it was paid in another way, mark it as paid.']
    case 'unknown': return [`${a} arrived in Stripe for`, 'but there is no record of asking for it.', 'This can happen after going back to a backup. Find out in Stripe what it was for, then mark that invoice as paid.']
    case 'slow': return [`${a} for`, 'has been on its way for over two weeks.', `Look at it in Stripe. If it failed, ${then.value}`]
    case 'unsure': return [`Nobody can tell whether ${a} arrived for`, 'as Hoursettle lost touch with Stripe while somebody had the payment page open.', `Look in Stripe. ${found.value} If it is still on its way, leave this until it arrives or fails.`]
    case 'marked': return [`${a} for`, 'did not go through, but it is marked as paid.', 'If nothing else came, mark it as unpaid.']
    case 'failed': return [`${a} for`, 'did not go through.', props.payment.canPay ? 'Nothing was taken. The client can pay again, but only sees this in the portal, so you may want to tell them.' : 'Nothing was taken. Tell the client, and ask them to pay another way.']
  }
  return [`Stripe does not know about ${a} for`, 'which somebody began to pay.', `Look in Stripe. If it is not there, ${then.value}`]
})
/** What becomes of the invoice if the money did not come. */
const owed = computed(() => props.payment.invoiceStatus === 'issued')
const then = computed(() => {
  if (props.payment.invoiceStatus === 'paid') return 'say so here. The invoice stays marked as paid, so mark it as unpaid if nothing else came.'
  if (!owed.value) return 'say so here. Nothing more is owed.'
  return `say so here, and ${props.payment.canPay ? 'the client can pay again' : 'ask the client to pay another way'}.`
})
/** What to do if money turns out to have come after all. */
const found = computed(() => {
  if (props.payment.invoiceStatus === 'paid') return 'The invoice is marked as paid. If this arrived as well as another payment, send one back.'
  if (!owed.value) return 'If it arrived, send it back, as nothing is owed.'
  return 'If it arrived, mark the invoice as paid.'
})
const unsure = computed(() => props.payment.problem === 'unsure')
const sureOf = computed(() => {
  if (unsure.value && !owed.value) return `${found.value} The invoice stays as it is.`
  if (unsure.value) return `If it arrived, mark the invoice as paid first. ${props.payment.canPay ? 'After this, the client can pay again.' : 'Otherwise it stays as it is.'}`
  const check = 'Check in Stripe first'
  if (props.payment.invoiceStatus === 'paid') return `${check}. The invoice stays marked as paid. If nothing else came, mark it as unpaid.`
  if (!owed.value) return `${check}. Nothing more is owed for this invoice.`
  return `${check}, so that nobody pays twice. ${props.payment.canPay ? 'The client can then pay again.' : 'Then ask the client to pay another way.'}`
})
const details = computed(() => {
  const p = props.payment
  const by = missing.value || never.value || unsure.value ? 'Begun' : 'Paid'
  return [!props.here && p.clientName, p.payerEmail && `${by} by ${p.payerEmail}`, p.reference && `Stripe reference ${p.reference}`].filter(Boolean).join('. ')
})
const label = computed(() => (missing.value ? 'It did not arrive' : never.value ? 'Dismiss' : 'Dealt with'))

const sure = ref(false)
const { busy, error, run } = useAction()
async function settle() {
  try {
    await api.post(`/payments/${props.payment.id}/dealt-with`, { problem: props.payment.problem })
  } finally {
    emit('changed') // if it was refused, something else has become of it
  }
}
</script>

<template>
  <div class="rounded-lg border border-over/40 bg-over/10 px-3 py-2">
    <div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
      <div class="min-w-0 flex-1 basis-72">
        <p>
          <span class="font-medium">{{ said[0] }} <RouterLink v-if="payment.invoiceId && !here" :to="`/invoices/${payment.invoiceId}`" class="underline underline-offset-4">{{ invoice }}</RouterLink><template v-else>{{ invoice }}</template>{{ ['mismatch', 'twice', 'part', 'removed', 'unknown', 'lost', 'unsure'].includes(payment.problem ?? '') ? ',' : '' }} {{ said[1] }}</span>
          {{ said[2] }}
        </p>
        <p v-if="details" class="text-xs wrap-anywhere">{{ details }}</p>
      </div>
      <Button variant="outline" size="sm" :aria-disabled="busy" :aria-label="`${label}: ${amount} for ${invoice}`" @click="missing || unsure ? (sure = true) : run(settle)">{{ label }}</Button>
    </div>
    <ErrorNote :message="error" class="mt-2" />
    <ConfirmDialog v-model:open="sure" :title="unsure ? 'Have you looked in Stripe?' : `Mark ${amount} as not arrived?`" :description="sureOf" :confirm="label" :action="settle" />
  </div>
</template>
