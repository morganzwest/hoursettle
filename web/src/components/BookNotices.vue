<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { api, keepFocus, useAction, useLoad, useWatching } from '../api'
import { invoiceNumber, mediumDate, money } from '../format'
import { failedToLoad, type Notice } from '../notices'
import { can } from '../session'
import type { BookItem, Books } from '../types'
import AppDialog from './AppDialog.vue'
import BookContactDialog from './BookContactDialog.vue'
import ErrorNote from './ErrorNote.vue'

// For the list of invoices: what Xero or QuickBooks needs a person for.
const emit = defineEmits<{ notices: [list: Notice[]]; books: [books: Books | null] }>()
const loading = useLoad(async () => {
  const { books } = await api.get<{ books: Books | null }>('/books')
  loaded.value = true
  return books
})
const { data: books, error: loadError, reload } = loading
/** With nothing connected there is nothing to tell, so an answer has to be told apart from none. */
const loaded = ref(false)
const again = useWatching(loading, (b) => !!b?.waiting && !b.problem && !b.off)
const absent = computed(() => books.value?.items.filter((i) => !i.sent).length ?? 0)
const what = computed(() => {
  const n = books.value?.items.length ?? 0
  if (absent.value === n) return `${n === 1 ? 'One invoice is' : `${n} invoices are`} not in ${books.value!.service}.`
  return `${n === 1 ? 'One invoice needs' : `${n} invoices need`} looking at in ${books.value!.service}.`
})

const open = ref(false)
const unsent = ref(false)
const choosing = ref<BookItem>()
/** Something was put right. */
const done = async () => {
  again()
  await reload()
  if (!books.value?.items.length) open.value = false
  if (!books.value?.unsent.length) unsent.value = false
  keepFocus()
}
const { busy, error, run } = useAction()
const retry = (id: number, addClient = false) =>
  run(async () => {
    await api.post(`/invoices/${id}/books`, { addClient })
    toast.success(`On its way to ${books.value!.service}`)
    await done()
  })
const notices = computed((): Notice[] => {
  const b = books.value
  if (!b) return loaded.value ? [] : [failedToLoad('books', 'What is in the accounts', reload)]
  const settings = can('admin') ? { label: 'Connections', to: '/connections' } : {}
  const list: Notice[] = []
  if (b.off) list.push({ key: 'books', rank: 8, text: `Connections are turned off on the server, so nothing goes to ${b.service} or comes back.` })
  else if (b.signedOut) list.push({ key: 'books', rank: 3, bad: true, text: `Hoursettle is no longer signed in to ${b.service}, so invoices and payments wait.${can('admin') ? '' : ' Tell an admin.'}`, ...settings })
  else if (b.problem) list.push({ key: 'books', rank: 3, bad: true, text: `${b.problem} Invoices and payments wait, and are tried again.`, ...settings })
  else if (!b.ready) list.push({ key: 'books', rank: 7, text: `${b.service} is connected. ${can('admin') ? 'Choose' : 'An admin has to choose'} where sales go to start sending invoices.`, ...(can('admin') && { label: 'Choose', to: '/connections' }) })
  if (!b.off && b.items.length) list.push({ key: 'items', rank: 5, bad: true, text: what.value, label: 'See why', act: () => (open.value = true) })
  if (!b.off && b.ready && !b.signedOut && b.unsent.length) list.push({
    key: 'unsent', rank: 7, text: `${b.unsent.length === 1 ? 'One unpaid invoice was' : `${b.unsent.length} unpaid invoices were`} never sent to ${b.service}.`,
    label: b.unsent.length === 1 ? 'See it' : 'See them', act: () => (unsent.value = true),
  })
  return list
})
watch([books, loaded, loadError], () => {
  emit('notices', notices.value)
  emit('books', books.value)
})
defineExpose({ reload })
</script>

<template>
  <AppDialog v-if="books" v-model:open="open" :title="`Invoices that need you`" :description="`What is stopping each one, in ${books.service}.`" wide>
    <ul class="divide-y">
      <li v-for="i in books.items" :key="i.invoiceId" class="flex flex-wrap items-center justify-between gap-2 py-2">
        <div class="min-w-0 flex-1 basis-60">
          <p class="wrap-anywhere"><RouterLink :to="`/invoices/${i.invoiceId}`" class="font-medium hover:underline">{{ invoiceNumber(i.number) }}</RouterLink>, {{ i.clientName }}</p>
          <p class="text-xs wrap-anywhere text-muted-foreground">{{ i.problem }}</p>
        </div>
        <div class="flex flex-wrap gap-2">
          <template v-if="i.remedy === 'contact'">
            <Button variant="outline" size="sm" :aria-label="`Choose a contact for ${invoiceNumber(i.number)}`" @click="choosing = i">Choose a contact</Button>
            <Button variant="outline" size="sm" :aria-disabled="busy" :aria-label="`Add ${i.clientName} to ${books.service}`" @click="retry(i.invoiceId, true)">Add to {{ books.service }}</Button>
          </template>
          <Button v-else-if="!i.sent" variant="outline" size="sm" :aria-disabled="busy" :aria-label="`Try ${invoiceNumber(i.number)} again`" @click="retry(i.invoiceId)">Try again</Button>
        </div>
      </li>
    </ul>
    <ErrorNote :message="error" />
  </AppDialog>
  <AppDialog v-if="books" v-model:open="unsent" :title="`Not in ${books.service}`" :description="`These were issued before ${books.service} was connected, or while sending was off. Nothing is known there about their payment. If you typed one in there yourself, send it only if it has the same number.`" wide>
    <ul class="divide-y">
      <li v-for="i in books.unsent" :key="i.invoiceId" class="flex items-center justify-between gap-2 py-2">
        <div class="min-w-0">
          <p class="wrap-anywhere"><RouterLink :to="`/invoices/${i.invoiceId}`" class="font-medium hover:underline">{{ invoiceNumber(i.number) }}</RouterLink>, {{ i.clientName }}</p>
          <p class="text-xs text-muted-foreground">{{ money(i.totalPence ?? 0) }}, issued {{ mediumDate(i.issuedOn!) }}</p>
        </div>
        <Button variant="outline" size="sm" :aria-disabled="busy" :aria-label="`Send ${invoiceNumber(i.number)}`" @click="retry(i.invoiceId)">Send</Button>
      </li>
    </ul>
    <ErrorNote :message="error" />
  </AppDialog>
  <BookContactDialog v-if="books && choosing" :open="true" :invoice-id="choosing.invoiceId" :client="choosing.clientName" :book-id="books.id" :service="books.service" when="waiting" @update:open="$event || (choosing = undefined)" @done="done" />
</template>
