<script setup lang="ts">
import { SearchIcon } from '@lucide/vue'
import { ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { api, keepFocus, useAction } from '../api'
import type { Invoice, InvoiceBook } from '../types'
import AppDialog from './AppDialog.vue'
import ErrorNote from './ErrorNote.vue'

// Says who an invoice's client is in Xero or QuickBooks.
const props = defineProps<{ invoice: Invoice; book: InvoiceBook }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ done: [] }>()

interface Contact { id: string; name: string; email: string }
const search = ref('')
const found = ref<Contact[]>()
const looking = ref(false)
const finding = useAction()
const { busy, error, run } = useAction()

let latest = 0
async function look() {
  const mine = ++latest
  const words = search.value.trim()
  finding.busy.value = false // a newer search does not wait for an older one
  finding.error.value = ''
  if (!words) return void (found.value = undefined)
  looking.value = true
  await finding.run(async () => {
    const answer = await api.get<Contact[]>('/books/contacts?search=' + encodeURIComponent(words))
    if (mine === latest) found.value = answer
  })
  if (mine === latest) looking.value = false
}
let timer: ReturnType<typeof setTimeout> | undefined
watch(open, (now) => {
  clearTimeout(timer)
  if (!now) return
  error.value = ''
  found.value = undefined
  search.value = props.invoice.buyerName
  void look()
})
const type = () => {
  clearTimeout(timer)
  timer = setTimeout(look, 400)
}

const choose = (c: Contact) =>
  run(async () => {
    await api.put(`/invoices/${props.invoice.id}/books/contact`, { id: c.id, name: c.name })
    toast.success(props.book.state === 'sent' ? 'Saved for later invoices' : `On its way to ${props.book.service}`)
    open.value = false
    emit('done')
    keepFocus()
  })
</script>

<template>
  <AppDialog v-model:open="open" :title="`Who is ${invoice.buyerName} in ${book.service}?`" :description="book.state === 'sent' ? 'Later invoices go to whoever you choose. This one stays as it is.' : 'This invoice goes to whoever you choose, and so do later ones.'">
    <InputGroup><InputGroupInput v-model="search" type="search" :placeholder="`Search ${book.service}`" :aria-label="`Search contacts in ${book.service}`" maxlength="100" @update:model-value="type" /><InputGroupAddon><SearchIcon /></InputGroupAddon></InputGroup>
    <ErrorNote :message="finding.error.value || error" />
    <ul v-if="found?.length" class="max-h-72 divide-y overflow-y-auto" :aria-busy="looking">
      <li v-for="c in found" :key="c.id" class="flex items-center justify-between gap-2 py-2 pr-1">
        <div class="min-w-0"><p class="wrap-anywhere">{{ c.name }}</p><p v-if="c.email" class="text-xs wrap-anywhere text-muted-foreground">{{ c.email }}</p></div>
        <Button variant="outline" size="sm" :aria-disabled="busy" :aria-label="`Choose ${c.name}`" @click="choose(c)">Choose</Button>
      </li>
    </ul>
    <p role="status" class="text-sm text-muted-foreground">{{ looking && !found ? 'Looking' : found && !found.length ? 'Nobody there matches. Try part of the name.' : '' }}</p>
  </AppDialog>
</template>
