<script setup lang="ts">
import { ArrowLeftIcon, DownloadIcon } from '@lucide/vue'
import { computed, onScopeDispose, ref } from 'vue'
import { useRoute } from 'vue-router'
import { Button } from '@/components/ui/button'
import { api, keepFocus, useAction, useLoad, useWatching } from '../api'
import ErrorNote from '../components/ErrorNote.vue'
import InvoiceSheet from '../components/InvoiceSheet.vue'
import { invoiceNumber, money } from '../format'
import type { PortalInvoice } from '../types'
import PortalLayout from './PortalLayout.vue'
import { portal } from './session'

const props = defineProps<{ id: string }>()
const path = '/portal/invoices/' + props.id
const loading = useLoad(() => api.get<PortalInvoice>(path))
const { data: inv, error } = loading

// Stripe sends people back here when they have paid. That proves nothing, so
// keep looking until Stripe has told Hoursettle as well.
const back = useRoute().query.paid === '1'
const settled = (i: PortalInvoice) => i.status !== 'issued' || !!i.arriving || !!i.payment?.failed
useWatching(loading, (i) => back && !settled(i))
const long = ref(false)
const timer = setTimeout(() => (long.value = true), 31_000)
onScopeDispose(() => clearTimeout(timer))
const checking = computed(() => back && !!inv.value && !settled(inv.value))

const note = computed(() => {
  const i = inv.value
  if (!i) return null
  if (i.status === 'paid' && back) return [`Thank you. Invoice ${invoiceNumber(i.number!)} is paid.`, '']
  if (i.arriving) return ['Your payment is on its way.', 'This way of paying can take a few days. There is nothing more to do.']
  if (i.payment?.failed) return ['The last payment did not go through.', `Nothing was taken.${i.payment.canPay ? ' You can pay again.' : ''}`]
  if (checking.value) return long.value ? ['We have not heard from the bank yet.', 'If you finished paying, there is no need to pay again. Look here later.'] : ['Checking your payment.', 'This page changes by itself.']
  return null
})
const { busy, error: failure, run } = useAction()
async function pay() {
  if (busy.value) return
  // If a colleague was first, the page is out of date.
  if (await run(async () => location.assign((await api.post<{ url: string }>(path + '/pay')).url))) return
  await loading.reload()
  keepFocus() // the button may have gone
}
</script>

<template>
  <PortalLayout :title="inv ? `Invoice ${invoiceNumber(inv.number!)}` : 'Invoice'">
    <h1 v-if="inv" tabindex="-1" class="sr-only">Invoice {{ invoiceNumber(inv.number!) }}</h1>
    <div class="mx-auto mb-3 flex max-w-3xl flex-wrap justify-between gap-2 print:hidden">
      <Button variant="ghost" as-child><RouterLink to="/portal"><ArrowLeftIcon />Back</RouterLink></Button>
      <div v-if="inv" class="flex flex-wrap gap-2">
        <Button :variant="inv.payment?.canPay ? 'outline' : 'default'" as-child><a :href="`/api/portal/invoices/${id}/pdf`" download><DownloadIcon />Download PDF</a></Button>
        <Button v-if="inv.payment?.canPay && (!checking || long)" :aria-disabled="busy" @click="pay">Pay {{ money(inv.totalPence) }}</Button>
      </div>
    </div>
    <ErrorNote :message="error || failure" class="mx-auto mb-3 max-w-3xl" />
    <div role="status" class="mx-auto max-w-3xl print:hidden">
      <p v-if="note" class="mb-3 rounded-lg border bg-muted/50 px-3 py-2"><span class="font-medium">{{ note[0] }}</span> {{ note[1] }}</p>
    </div>
    <InvoiceSheet v-if="inv" :inv="inv" :logo="portal!.logo" portal />
  </PortalLayout>
</template>
