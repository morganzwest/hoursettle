<script setup lang="ts">
import { EllipsisIcon } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { api, keepFocus, useAction, useLoad, useWatching } from '../api'
import { toast } from 'vue-sonner'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import DraftBox from '../components/DraftBox.vue'
import DraftDialog from '../components/DraftDialog.vue'
import ErrorNote from '../components/ErrorNote.vue'
import InvoiceBookNote from '../components/InvoiceBookNote.vue'
import InvoiceMailDialog from '../components/InvoiceMailDialog.vue'
import InvoiceMailNote from '../components/InvoiceMailNote.vue'
import InvoicePortalSwitch from '../components/InvoicePortalSwitch.vue'
import InvoiceSheet from '../components/InvoiceSheet.vue'
import PageHeader from '../components/PageHeader.vue'
import PageLoading from '../components/PageLoading.vue'
import PaymentNote from '../components/PaymentNote.vue'
import { invoiceNumber, listed, words } from '../format'
import { can, session } from '../session'
import type { Invoice, InvoiceBook, InvoiceEmails, InvoiceRef, InvoiceStatus as Status, Payment } from '../types'

const props = defineProps<{ id: string }>()
const router = useRouter()
const path = '/invoices/' + props.id
const loading = useLoad(async () => {
  // The invoice is still worth showing without these.
  const absent: string[] = []
  const beside = <T,>(what: string, from: string) => can('billing') ? api.get<T>(path + from).catch(() => void absent.push(what)) : undefined
  const [inv, emails, book, payments] = await Promise.all([
    api.get<Invoice>(path), beside<InvoiceEmails>('email', '/email'), beside<InvoiceBook>('the accounts', '/books'), beside<Payment[]>('online payments', '/payments'),
  ])
  return { inv, emails, book, payments: payments ?? [], absent }
})
const { data, error: loadError, reload } = loading
const watchAgain = useWatching(loading, (d) =>
  !!d.emails?.history.some((e) => e.status === 'waiting' && !e.problem) || (!!d.book && ['waiting', 'sending'].includes(d.book.state) && !d.book.problem))
const inv = computed(() => data.value?.inv)
const emails = computed(() => data.value?.emails)
/** Payments come from the accounts, if it is in them. */
const booked = computed(() => data.value?.book?.state === 'sent' && data.value.book.seen !== 'void')
const title = computed(() => (inv.value?.number ? `Invoice ${invoiceNumber(inv.value.number)}` : inv.value ? 'Draft invoice' : 'Invoice'))
/** Not everyone who can open an invoice can see the list of them. */
const trail: [string, string][] = can('billing') ? [['/invoices', 'Invoices']] : [['/clients', 'Clients']]

/** What else voiding it does. */
const voidThere = computed(() => {
  const b = data.value?.book
  const there = !booked.value ? '' : b!.off ? `It stays in ${b!.service}, as connections are turned off on the server. Void it there yourself. ` : `It is voided in ${b!.service} too. `
  return there + (b?.old.length ? `It stays in ${listed(b.old.map((o) => `${o.service} for ${o.name}`))}, which is no longer connected. Void it there yourself. ` : '')
})

/** What a client would look for on an invoice, and would not find. */
const lacks = computed(() => (inv.value?.status !== 'draft' ? [] : [!inv.value.sellerAddress.trim() && 'your address', inv.value.totalPence > 0 && !inv.value.paymentDetails.trim() && 'payment details'].filter((s) => s !== false)))
const bare = ref(false)
const { busy, error, run } = useAction()
const voiding = ref(false)
const paying = ref(false)
const mailing = ref(false)
const voided = computed(() => {
  const about = `This cannot be undone, and the number stays used.${inv.value?.arriving ? ' A payment is on its way, and you will have to send it back in Stripe.' : ''}`
  const hours = inv.value?.topUpMinutes
  if (hours) return `${about} The ${words(hours)} it was for ${hours === 60 ? 'is' : 'are'} taken back too. To correct it, top up again from the same date.`
  return `${about} ${(inv.value?.parts.length ?? 0) > 1 ? 'Everything on it' : 'What it was for'} can then be invoiced again. To correct it, choose Draft again next.`
})
const editing = ref(false)
const issue = async () => {
  watchAgain()
  await run(async () => {
    try {
      await api.post(path + '/issue', { revision: inv.value!.revision })
    } finally {
      await reload()
    }
  })
  keepFocus()
}
const proceed = () => (emails.value?.on ? (mailing.value = true) : issue())
const redraft = () => run(async () => {
  const { id, leftOut } = await api.post<InvoiceRef & { leftOut: string[] }>(path + '/redraft')
  await router.push(`/invoices/${id}`)
  keepFocus()
  if (leftOut.length) toast.warning(`Without ${leftOut.join('; ')}, reopened or invoiced since. Check its added lines and discounts.`)
})
const mailed = async () => {
  watchAgain()
  await reload()
  keepFocus()
}
/** Something was changed on the page, and maybe the button that did it has gone. */
const redrawn = async () => {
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
  if (status === 'draft') return can('billing') ? [['Edit', () => (editing.value = true)], ['Issue invoice', () => (lacks.value.length ? (bare.value = true) : proceed())]] : []
  const all: [string, () => unknown, boolean][] = [
    // One for nothing was paid from the start.
    ['Void', () => (voiding.value = true), status === 'issued' || (status === 'paid' && !inv.value!.totalPence)],
    ['Draft again', redraft, !!inv.value!.canRedraft],
    ['Mark as unpaid', () => mark('issued'), status === 'paid' && !!inv.value!.totalPence],
    ['Mark as paid', () => (inv.value?.arriving ? (paying.value = true) : mark('paid')), status === 'issued'],
    ['Email', () => (mailing.value = true), !!email && status !== 'void'],
  ]
  // Send it first, then wait to be paid.
  if (emails.value?.history.length) all.unshift(all.pop()!)
  const list = can('billing') ? all.filter(([, , fits]) => fits).map(([label, act]): [string, () => unknown] => [label, act]) : []
  const actions: [string, () => unknown][] = [['Download PDF', download], ...list]
  // Nobody has to mark it as paid if the accounts will.
  const last = actions.findIndex(([label]) => label === (email ? 'Email' : 'Download PDF'))
  return booked.value && status === 'issued' ? [...actions.toSpliced(last, 1), actions[last]!] : actions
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
    <Button v-for="([label, act], i) in actions" :key="label" :variant="i === actions.length - 1 && inv?.status !== 'paid' && inv?.status !== 'void' ? 'default' : 'outline'" :class="{ 'max-sm:hidden': i < actions.length - 1 }" :disabled="busy || (label === 'Issue invoice' && (!!inv?.problem || !emails))" @click="act()">{{ label }}</Button>
  </PageHeader>
  <ErrorNote :message="loadError || error" class="mx-auto mb-5 max-w-4xl print:hidden" />
  <PageLoading v-if="!inv && !loadError" class="mx-auto max-w-4xl" />
  <template v-if="inv">
    <div v-if="data?.absent.length" class="mx-auto mb-5 flex max-w-4xl flex-wrap items-center justify-between gap-2 rounded-xl border px-4 py-3 text-sm print:hidden">
      <p class="text-destructive">Could not load {{ listed(data.absent) }}, so {{ inv.status === 'draft' && !emails ? 'it cannot be issued yet' : 'something may be missing here' }}.</p>
      <Button variant="outline" size="sm" @click="redrawn">Try again</Button>
    </div>
    <DraftBox v-if="inv.status === 'draft' && can('billing')" :invoice="inv" :lacks="lacks" @changed="redrawn" />
    <InvoiceMailNote v-else-if="emails" :invoice="inv" :emails="emails" @again="mailing = true" @changed="reload">
      <InvoicePortalSwitch :invoice="inv" :emails="emails" @changed="reload" />
    </InvoiceMailNote>
    <p v-else-if="inv.inPortal === false && inv.status !== 'void'" class="mx-auto mb-5 max-w-4xl text-sm text-muted-foreground print:hidden">Not shown in the client portal.</p>
    <PaymentNote v-if="data!.payments.length" :invoice="inv" :payments="data!.payments" @changed="redrawn" />
    <InvoiceBookNote v-if="data?.book && can('billing')" :invoice="inv" :book="data.book" @changed="watchAgain(); reload()" />
    <InvoiceSheet :inv="inv" :logo="session?.logo" />
    <InvoiceMailDialog v-if="emails" v-model:open="mailing" :invoice="inv" :ready="emails" @done="mailed" @stale="reload" />
    <DraftDialog v-if="inv.status === 'draft'" v-model:open="editing" :invoice="inv" @saved="reload" @stale="reload" />
    <ConfirmDialog v-model:open="bare" :title="`Issue it without ${listed(lacks)}?`" :description="`It cannot be changed once it is issued.${inv.taxRateBasisPoints ? '' : ' It charges no tax either.'} ${can('admin') ? 'You can fill these in under Company first.' : 'An admin can fill these in first.'}`" confirm="Issue anyway" :action="async () => { bare = false; await proceed() }" />
    <ConfirmDialog v-model:open="voiding" :title="`Void invoice ${invoiceNumber(inv.number ?? 0)}?`" :description="voidThere + voided" confirm="Void invoice" destructive :action="async () => { await change('void'); keepFocus() }" />
    <ConfirmDialog v-model:open="paying" title="Mark it as paid?" description="A payment is on its way in Stripe, and will mark this as paid by itself when it arrives. Mark it now only if it was paid in another way. One of the two then has to be sent back." confirm="Mark as paid" :action="async () => { await change('paid'); keepFocus() }" />
  </template>
</template>
