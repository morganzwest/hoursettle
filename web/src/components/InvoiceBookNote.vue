<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button } from '@/components/ui/button'
import { api, keepFocus, useAction } from '../api'
import { bookLine } from '../connections'
import { listed } from '../format'
import { can } from '../session'
import type { Invoice, InvoiceBook } from '../types'
import BookContactDialog from './BookContactDialog.vue'
import ErrorNote from './ErrorNote.vue'

// Above an invoice: how it stands in Xero or QuickBooks.
const props = defineProps<{ invoice: Invoice; book: InvoiceBook }>()
const emit = defineEmits<{ changed: [] }>()

const line = computed(() => bookLine(props.invoice, props.book))
const old = computed(() => props.book.old.map((o) => `${o.service} for ${o.name}`))
/** Drafts, void invoices and any that were stopped show it too, as that is when to change it. */
const contact = computed(() => props.book.state === 'stopped' || (props.book.state === 'sent' && props.book.seen !== 'void') || ['draft', 'void'].includes(props.invoice.status) ? props.book.contact : '')
const choosing = ref(false)
const { busy, error, run } = useAction()
const act = async (action: () => Promise<unknown>) => {
  await run(async () => {
    await action()
    emit('changed')
  })
  keepFocus()
}
const send = (addClient = false) => act(() => api.post(`/invoices/${props.invoice.id}/books`, { addClient }))
const check = () => act(() => api.post('/books/check'))
</script>

<template>
  <div :class="line || contact || old.length ? 'mx-auto mb-3 max-w-3xl space-y-1.5 rounded-lg border bg-muted/50 px-3 py-2 text-sm print:hidden' : 'sr-only'">
    <div v-if="line" class="flex flex-wrap items-center justify-between gap-2">
      <p role="status" class="min-w-0 flex-1 basis-60 wrap-anywhere"><span :class="{ 'text-destructive': line.bad }">{{ line.text }}</span> <span class="text-muted-foreground">{{ line.more }}</span></p>
      <div v-if="book.canSend" class="flex flex-wrap gap-2">
        <template v-if="book.remedy === 'contact'">
          <Button variant="outline" size="sm" :aria-disabled="busy" @click="choosing = true">Choose a contact</Button>
          <Button variant="outline" size="sm" :aria-disabled="busy" @click="send(true)">Add them to {{ book.service }}</Button>
        </template>
        <Button v-else-if="book.state === 'stopped' || !book.state" variant="outline" size="sm" :aria-disabled="busy" @click="send()">{{ book.state ? 'Try again' : `Send to ${book.service}` }}</Button>
      </div>
      <Button v-else-if="book.state === 'sent' && book.seen !== 'void' && !book.signedOut && !book.off" variant="outline" size="sm" :aria-disabled="busy" @click="check">{{ busy ? 'Checking' : 'Check now' }}</Button>
    </div>
    <div v-if="contact" class="flex flex-wrap items-center gap-x-2 text-muted-foreground">
      <p class="min-w-0 wrap-anywhere">{{ invoice.status === 'draft' || invoice.status === 'void' ? `Invoices to ${invoice.buyerName} go to ${contact} in ${book.service}.` : book.state === 'stopped' ? `It is for ${contact} there.` : `The contact there is ${contact}.` }}</p>
      <button type="button" class="rounded-sm underline underline-offset-4 outline-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50" @click="choosing = true">Change it</button>
    </div>
    <p v-if="book.signedOut && line" class="text-destructive">
      Hoursettle is no longer signed in to {{ book.service }}.
      <RouterLink v-if="can('admin')" to="/connections" class="underline underline-offset-4">Connect again</RouterLink><template v-else>Ask an admin to connect it again.</template>
    </p>
    <p v-if="book.waits" class="text-muted-foreground">Reminders wait until {{ book.service }} has been checked for payments.</p>
    <p v-if="old.length" class="wrap-anywhere text-muted-foreground">Also in {{ listed(old) }}, which is no longer connected.</p>
    <ErrorNote :message="error" />
  </div>
  <BookContactDialog v-model:open="choosing" :invoice-id="invoice.id" :client="invoice.buyerName" :book-id="book.bookId" :service="book.service" :current="book.contactId" :top-up="!!invoice.topUpMinutes" :when="book.state === 'stopped' ? 'waiting' : ['draft', 'void'].includes(invoice.status) ? 'later' : 'sent'" @done="emit('changed')" />
</template>
