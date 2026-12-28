<script setup lang="ts">
import { DownloadIcon, RefreshCwIcon, SearchIcon } from '@lucide/vue'
import { computed, ref, useTemplateRef } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api, useAction, useLoad } from '../api'
import AppDialog from '../components/AppDialog.vue'
import DatePicker from '../components/DatePicker.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import FormField from '../components/FormField.vue'
import InvoiceNotices from '../components/InvoiceNotices.vue'
import InvoiceTable from '../components/InvoiceTable.vue'
import PageHeader from '../components/PageHeader.vue'
import PageLoading from '../components/PageLoading.vue'
import { invoiceNumber, moment, money, today } from '../format'
import type { Books, InvoiceSummary } from '../types'

const { data: invoices, error, reload } = useLoad(() => api.get<InvoiceSummary[]>('/invoices'))
const failed = ref<number[]>([])
/** The list waits for what goes above it, so that it does not move. */
const ready = ref(false)
const notices = useTemplateRef<{ reload: () => Promise<void> | undefined }>('notices')
const books = ref<Books | null>(null)
const checks = computed(() => !!books.value && !books.value.off && books.value.ready && !books.value.signedOut)
const checking = useAction()
const check = async () => {
  if (await checking.run(() => api.post('/books/check'))) {
    toast.success('Payments checked')
    void reload()
  } else toast.error(checking.error.value)
  await notices.value?.reload()
}
type Show = 'all' | 'draft' | 'unpaid' | 'overdue' | 'paid'
const tests: [Show, string, (i: InvoiceSummary) => boolean][] = [
  ['all', 'All', () => true],
  ['draft', 'Drafts', (i) => i.status === 'draft'],
  ['unpaid', 'Unpaid', (i) => i.status === 'issued'],
  ['overdue', 'Overdue', (i) => i.overdue],
  ['paid', 'Paid', (i) => i.status === 'paid'],
]
const show = ref<Show>('all')
const search = ref('')
const listed = computed(() => {
  const words = search.value.trim().toLowerCase()
  return (invoices.value ?? [])
    .filter(tests.find(([s]) => s === show.value)![2])
    .filter((i) => !words || `${i.number ? invoiceNumber(i.number) : 'draft'} ${i.clientName} ${i.agreementName} ${i.reference}`.toLowerCase().includes(words))
})
const owed = computed(() => (invoices.value ?? []).filter((i) => i.status === 'issued').reduce((sum, i) => sum + i.totalPence, 0))

const downloading = ref(false)
const from = ref(today().slice(0, 4) + '-01-01')
const to = ref(today())
</script>

<template>
  <PageHeader title="Invoices">
    <Button v-if="checks && ready" variant="outline" :aria-disabled="checking.busy.value" @click="check"><RefreshCwIcon class="max-sm:hidden" />{{ checking.busy.value ? 'Checking' : 'Check payments' }}</Button>
    <Button v-if="invoices?.length" variant="outline" @click="downloading = true"><DownloadIcon /><span><span class="max-sm:sr-only">Download </span>CSV</span></Button>
  </PageHeader>
  <ErrorNote :message="error" />
  <PageLoading v-if="!error && !(invoices && ready)" />
  <div v-show="invoices"><InvoiceNotices ref="notices" @changed="reload" @ready="ready = true" @failed="failed = $event" @books="books = $event" /></div>
  <EmptyState v-if="invoices && ready && !invoices.length" title="No invoices yet" description="Closing a month drafts its invoice here.">
    <Button as-child><RouterLink to="/month-end">Go to month end</RouterLink></Button>
  </EmptyState>
  <template v-else-if="invoices && ready">
    <div class="mb-3 flex flex-wrap items-center gap-2">
      <Tabs v-model="show" class="max-w-full overflow-x-auto">
        <TabsList><TabsTrigger v-for="[value, label, test] in tests" :key="value" :value="value">{{ label }} {{ invoices.filter(test).length }}</TabsTrigger></TabsList>
      </Tabs>
      <InputGroup class="max-w-56"><InputGroupInput v-model="search" type="search" placeholder="Search invoices" aria-label="Search invoices" /><InputGroupAddon><SearchIcon /></InputGroupAddon></InputGroup>
      <p v-if="owed || checks" class="ml-auto text-sm text-muted-foreground">
        <template v-if="owed"><span class="font-medium text-foreground">{{ money(owed) }}</span> unpaid.</template>
        <template v-if="owed && checks">{{ ' ' }}</template><template v-if="checks">{{ books!.checkedAt ? `${books!.service} checked ${moment(books!.checkedAt)}.` : `Payments in ${books!.service} are not checked yet.` }}{{ books!.waiting ? ` ${books!.waiting === 1 ? 'One invoice is' : `${books!.waiting} invoices are`} on the way there.` : '' }}</template>
      </p>
    </div>
    <InvoiceTable v-if="listed.length" :invoices="listed" :not-emailed="failed" show-client />
    <EmptyState v-else title="None match" />
  </template>
  <AppDialog v-model:open="downloading" title="Download invoices" description="A spreadsheet of every invoice issued between two dates, for your accounts. Void ones are included and marked.">
    <div class="grid gap-4 sm:grid-cols-2">
      <FormField v-slot="{ id }" label="From"><DatePicker :id="id" v-model="from" :max="to" /></FormField>
      <FormField v-slot="{ id }" label="To"><DatePicker :id="id" v-model="to" :min="from" /></FormField>
    </div>
    <DialogFooter><Button as-child><a :href="`/api/invoices.csv?from=${from}&to=${to}`" download @click="downloading = false">Download</a></Button></DialogFooter>
  </AppDialog>
</template>
