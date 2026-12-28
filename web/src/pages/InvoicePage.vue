<script setup lang="ts">
import { EllipsisIcon } from '@lucide/vue'
import { computed, ref } from 'vue'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { api, keepFocus, useAction, useLoad, useWatching } from '../api'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import ErrorNote from '../components/ErrorNote.vue'
import InvoiceMailDialog from '../components/InvoiceMailDialog.vue'
import InvoiceMailNote from '../components/InvoiceMailNote.vue'
import InvoiceSheet from '../components/InvoiceSheet.vue'
import PageHeader from '../components/PageHeader.vue'
import PaymentNote from '../components/PaymentNote.vue'
import { invoiceNumber } from '../format'
import { can, session } from '../session'
import type { Invoice, InvoiceEmails, InvoiceStatus as Status, Payment } from '../types'

const props = defineProps<{ id: string }>()
const path = '/invoices/' + props.id
const loading = useLoad(async () => {
  const billing = can('billing')
  const [inv, emails, payments] = await Promise.all([
    api.get<Invoice>(path), billing ? api.get<InvoiceEmails>(path + '/email') : null, billing ? api.get<Payment[]>(path + '/payments') : [],
  ])
  return { inv, emails, payments }
})
const { data, error: loadError, reload } = loading
const watchAgain = useWatching(loading, (d) => !!d.emails?.history.some((e) => e.status === 'waiting' && !e.problem))
const inv = computed(() => data.value?.inv)
const emails = computed(() => data.value?.emails)
const title = computed(() => (inv.value?.number ? `Invoice ${invoiceNumber(inv.value.number)}` : inv.value ? 'Draft invoice' : 'Invoice'))
/** Not everyone who can open an invoice can see the list of them. */
const trail: [string, string][] = can('billing') ? [['/invoices', 'Invoices']] : [['/clients', 'Clients']]

const { busy, error, run } = useAction()
const voiding = ref(false)
const paying = ref(false)
const mailing = ref(false)
const issue = async () => {
  await run(async () => { await api.post(path + '/issue'); await reload() })
  keepFocus()
}
const mailed = async () => {
  watchAgain()
  await reload()
  keepFocus()
}
const change = async (status: Status) => {
  await api.put(path + '/status', { status })
  await reload()
}
const mark = async (status: Status) => {
  await run(() => change(status))
  keepFocus()
}
const download = () => location.assign(`/api${path}/pdf`)

/** What can be done now, with the likeliest last. Phones have room for one, and a menu for the others. */
const actions = computed<[string, () => unknown][]>(() => {
  const status = inv.value?.status
  const email = emails.value?.on
  if (!status) return []
  if (status === 'draft') return can('billing') ? [['Issue invoice', email ? () => (mailing.value = true) : issue]] : []
  const all: [string, () => unknown, boolean][] = [
    ['Void', () => (voiding.value = true), status === 'issued'],
    ['Mark as unpaid', () => mark('issued'), status === 'paid'],
    ['Mark as paid', () => (inv.value?.arriving ? (paying.value = true) : mark('paid')), status === 'issued'],
    ['Email', () => (mailing.value = true), !!email && status !== 'void'],
  ]
  // Send it first, then wait to be paid.
  if (emails.value?.history.length) all.unshift(all.pop()!)
  const list = can('billing') ? all.filter(([, , fits]) => fits).map(([label, act]): [string, () => unknown] => [label, act]) : []
  return [['Download PDF', download], ...list]
})
</script>

<template>
  <!-- Browsers offer the name of the tab when printing to a PDF. -->
  <PageHeader :title="title" :trail="trail" :tab="inv ? `${title}, ${inv.buyerName}` : undefined">
    <DropdownMenu v-if="actions.length > 1">
      <DropdownMenuTrigger as-child><Button variant="outline" size="icon" class="sm:hidden" aria-label="More actions"><EllipsisIcon /></Button></DropdownMenuTrigger>
      <DropdownMenuContent align="end" class="w-48">
        <DropdownMenuItem v-for="[label, act] in actions.slice(0, -1)" :key="label" :disabled="busy" @select="act()">{{ label }}</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
    <Button v-for="([label, act], i) in actions" :key="label" :variant="i === actions.length - 1 && inv?.status !== 'paid' && inv?.status !== 'void' ? 'default' : 'outline'" :class="{ 'max-sm:hidden': i < actions.length - 1 }" :disabled="busy" @click="act()">{{ label }}</Button>
  </PageHeader>
  <ErrorNote :message="loadError || error" class="mx-auto mb-3 max-w-3xl print:hidden" />
  <template v-if="inv">
    <p v-if="inv.status === 'draft' && can('billing')" class="mx-auto mb-3 max-w-3xl text-sm text-muted-foreground print:hidden">
      Issuing gives it a number and today's date. To change the hours, <RouterLink :to="`/agreements/${inv.agreementId}`" class="underline underline-offset-4">reopen the month</RouterLink>.
    </p>
    <PaymentNote v-if="data!.payments.length" :invoice="inv" :payments="data!.payments" @changed="reload" />
    <InvoiceMailNote v-if="emails" :invoice="inv" :emails="emails" @again="mailing = true" @changed="reload" />
    <InvoiceSheet :inv="inv" :logo="session?.logo" />
    <InvoiceMailDialog v-if="emails" v-model:open="mailing" :invoice="inv" :ready="emails" @done="mailed" />
    <ConfirmDialog v-model:open="voiding" :title="`Void invoice ${invoiceNumber(inv.number ?? 0)}?`" :description="`This cannot be undone. The number stays used.${inv.arriving ? ' A payment is on its way, and you will have to send it back in Stripe.' : ''}`" confirm="Void invoice" destructive :action="async () => { await change('void'); keepFocus() }" />
    <ConfirmDialog v-model:open="paying" title="Mark it as paid?" description="A payment is already on its way in Stripe. If this was paid in another way as well, you will have to send one of them back." confirm="Mark as paid" :action="async () => { await change('paid'); keepFocus() }" />
  </template>
</template>
