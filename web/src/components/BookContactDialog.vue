<script setup lang="ts">
import { SearchIcon } from '@lucide/vue'
import { ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { api, keepFocus, useAction } from '../api'
import AppDialog from './AppDialog.vue'
import ErrorNote from './ErrorNote.vue'

// Says who an invoice's client is in Xero or QuickBooks.
const props = defineProps<{
  invoiceId: number
  client: string
  bookId: number
  service: string
  /** Who it is now, if anybody has said. */
  current?: string
  /** Whether the invoice waits for this, stays with who it went to, or is not going now. */
  when: 'waiting' | 'sent' | 'later'
  /** Whether it is for prepaid hours. */
  topUp?: boolean
}>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ done: [] }>()

interface Contact { id: string; name: string; email: string }
const search = ref('')
const found = ref<Contact[]>()
const looking = ref(false)
const finding = useAction()
const { busy, error, run } = useAction()

const about = {
  waiting: 'This invoice goes to whoever you choose, and so do later ones.',
  sent: 'Later invoices go to whoever you choose. This one stays as it is. To move it, choose here first, then void it and ' + (props.topUp ? 'top up again from the same date.' : 'choose Draft again.'),
  later: 'Invoices to this client go to whoever you choose, from the next one on.',
}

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
  search.value = props.client
  void look()
}, { immediate: true })
const type = () => {
  clearTimeout(timer)
  timer = setTimeout(look, 400)
}

const finish = (action: () => Promise<unknown>) =>
  run(async () => {
    await action()
    toast.success(props.when === 'waiting' ? `On its way to ${props.service}` : 'Saved for later invoices')
    open.value = false
    emit('done')
    keepFocus()
  })
const choose = (c: Contact) => finish(() => api.put(`/invoices/${props.invoiceId}/books/contact`, { bookId: props.bookId, id: c.id, name: c.name }))
const add = () => finish(() => api.post(`/invoices/${props.invoiceId}/books`, { addClient: true }))
</script>

<template>
  <AppDialog v-model:open="open" :title="`Who is ${client} in ${service}?`" :description="about[when]">
    <InputGroup><InputGroupInput v-model="search" type="search" :placeholder="`Search ${service}`" :aria-label="`Search contacts in ${service}`" maxlength="100" @update:model-value="type" /><InputGroupAddon><SearchIcon /></InputGroupAddon></InputGroup>
    <ErrorNote :message="finding.error.value || error" />
    <ul v-if="found?.length" class="max-h-72 divide-y overflow-y-auto" :aria-busy="looking">
      <li v-for="c in found" :key="c.id" class="flex items-center justify-between gap-2 py-2 pr-1">
        <div class="min-w-0"><p class="wrap-anywhere">{{ c.name }}</p><p v-if="c.email" class="text-xs wrap-anywhere text-muted-foreground">{{ c.email }}</p></div>
        <Badge v-if="c.id === current" variant="secondary">Chosen</Badge>
        <Button v-else variant="outline" size="sm" :aria-disabled="busy" :aria-label="`Choose ${c.name}`" @click="choose(c)">Choose</Button>
      </li>
    </ul>
    <p role="status" class="text-sm text-muted-foreground">{{ looking && !found ? 'Looking' : found && !found.length ? `Nobody there matches. Try part of the name${when === 'waiting' && !current ? '' : `, or add them in ${service} first`}.` : '' }}</p>
    <Button v-if="when === 'waiting' && !current" variant="outline" class="max-w-full justify-self-start" :aria-disabled="busy" @click="add"><span class="truncate">Add {{ client }} to {{ service }}</span></Button>
  </AppDialog>
</template>
