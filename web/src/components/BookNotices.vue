<script setup lang="ts">
import { computed, ref } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { api, keepFocus, useAction, useLoad, useWatching } from '../api'
import { invoiceNumber, moment } from '../format'
import { can } from '../session'
import type { Books } from '../types'
import AppDialog from './AppDialog.vue'
import ErrorNote from './ErrorNote.vue'

// On the list of invoices: what Xero or QuickBooks needs a person for, and
// when payments were last brought in from there.
const emit = defineEmits<{ changed: [] }>()
const loading = useLoad(async () => (await api.get<{ books: Books | null }>('/books')).books)
const { data: books, reload } = loading
const again = useWatching(loading, (b) => !!b?.waiting && !b.problem)
const absent = computed(() => books.value?.items.filter((i) => !i.sent).length ?? 0)
const what = computed(() => {
  const n = books.value?.items.length ?? 0
  if (absent.value === n) return `${n === 1 ? 'One invoice is' : `${n} invoices are`} not in ${books.value!.service}.`
  return `${n === 1 ? 'One invoice needs' : `${n} invoices need`} looking at in ${books.value!.service}.`
})

const open = ref(false)
const { busy, error, run } = useAction()
const checking = useAction()
const retry = (id: number, addClient = false) =>
  run(async () => {
    await api.post(`/invoices/${id}/books`, { addClient })
    toast.success(`On its way to ${books.value!.service}`)
    again()
    await reload()
    if (!books.value?.items.length) open.value = false
    keepFocus()
  })
const check = async () => {
  if (await checking.run(() => api.post('/books/check'))) {
    toast.success('Payments checked')
    emit('changed')
  }
  await reload()
}
</script>

<template>
  <div v-if="books" class="mb-3 space-y-2 text-sm">
    <div v-if="books.signedOut || books.problem" class="flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-card px-3 py-2">
      <p class="text-destructive">{{ books.signedOut ? `Hoursettle is no longer signed in to ${books.service}, so invoices and payments wait.` : `${books.problem} Invoices and payments wait, and are tried again.` }} {{ books.signedOut && !can('admin') ? 'Tell an admin.' : '' }}</p>
      <Button v-if="can('admin')" variant="outline" size="sm" as-child><RouterLink to="/connections">Connections</RouterLink></Button>
    </div>
    <div v-else-if="!books.ready" class="flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-muted/50 px-3 py-2">
      <p>{{ books.service }} is connected. {{ can('admin') ? 'Choose' : 'An admin has to choose' }} where sales go to start sending invoices.</p>
      <Button v-if="can('admin')" variant="outline" size="sm" as-child><RouterLink to="/connections">Choose</RouterLink></Button>
    </div>
    <div v-if="books.items.length || (books.ready && !books.signedOut)" class="divide-y rounded-lg border bg-muted/50">
      <div v-if="books.items.length" class="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
        <p class="text-destructive">{{ what }}</p>
        <Button variant="outline" size="sm" @click="open = true">See why</Button>
      </div>
      <div v-if="books.ready && !books.signedOut" class="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
        <p class="text-muted-foreground">
          {{ books.checkedAt ? `Payments in ${books.service} were checked ${moment(books.checkedAt)}.` : `Payments in ${books.service} have not been checked yet.` }}
          {{ books.waiting ? `${books.waiting === 1 ? 'One invoice is' : `${books.waiting} invoices are`} on the way there.` : '' }}
        </p>
        <Button variant="outline" size="sm" :aria-disabled="checking.busy.value" @click="check">{{ checking.busy.value ? 'Checking' : 'Check for payments' }}</Button>
      </div>
    </div>
    <ErrorNote :message="checking.error.value" />
  </div>
  <AppDialog v-if="books" v-model:open="open" :title="`Invoices that need you`" :description="`What is stopping each one, in ${books.service}.`" wide>
    <ul class="divide-y">
      <li v-for="i in books.items" :key="i.invoiceId" class="flex flex-wrap items-center justify-between gap-2 py-2">
        <div class="min-w-0 flex-1 basis-60">
          <p class="wrap-anywhere"><RouterLink :to="`/invoices/${i.invoiceId}`" class="font-medium hover:underline">{{ invoiceNumber(i.number) }}</RouterLink>, {{ i.clientName }}</p>
          <p class="text-xs wrap-anywhere text-muted-foreground">{{ i.problem }}</p>
        </div>
        <div class="flex flex-wrap gap-2">
          <template v-if="i.remedy === 'contact'">
            <Button variant="outline" size="sm" as-child><RouterLink :to="`/invoices/${i.invoiceId}`" :aria-label="`Choose a contact for ${invoiceNumber(i.number)}`">Choose a contact</RouterLink></Button>
            <Button variant="outline" size="sm" :aria-disabled="busy" :aria-label="`Add ${i.clientName} to ${books.service}`" @click="retry(i.invoiceId, true)">Add to {{ books.service }}</Button>
          </template>
          <Button v-else-if="!i.sent" variant="outline" size="sm" :aria-disabled="busy" :aria-label="`Try ${invoiceNumber(i.number)} again`" @click="retry(i.invoiceId)">Try again</Button>
        </div>
      </li>
    </ul>
    <ErrorNote :message="error" />
  </AppDialog>
</template>
