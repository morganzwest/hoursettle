<script setup lang="ts">
import { DownloadIcon, SearchIcon } from '@lucide/vue'
import { computed, ref } from 'vue'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api, useLoad } from '../api'
import AppDialog from '../components/AppDialog.vue'
import BookNotices from '../components/BookNotices.vue'
import DatePicker from '../components/DatePicker.vue'
import EmailNotices from '../components/EmailNotices.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import FormField from '../components/FormField.vue'
import InvoiceTable from '../components/InvoiceTable.vue'
import PageHeader from '../components/PageHeader.vue'
import PaymentNotices from '../components/PaymentNotices.vue'
import { invoiceNumber, money, today } from '../format'
import type { InvoiceSummary } from '../types'

const { data: invoices, error, reload } = useLoad(() => api.get<InvoiceSummary[]>('/invoices'))
const failed = ref<number[]>([])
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
    <Button v-if="invoices?.length" variant="outline" @click="downloading = true"><DownloadIcon />Download CSV</Button>
  </PageHeader>
  <ErrorNote :message="error" />
  <PaymentNotices @changed="reload" />
  <EmailNotices @changed="reload" @failed="failed = $event" />
  <BookNotices @changed="reload" />
  <EmptyState v-if="invoices && !invoices.length" title="No invoices yet" description="Closing a month drafts its invoice here.">
    <Button as-child><RouterLink to="/month-end">Go to month end</RouterLink></Button>
  </EmptyState>
  <template v-else-if="invoices">
    <div class="mb-3 flex flex-wrap items-center gap-2">
      <Tabs v-model="show" class="max-w-full overflow-x-auto">
        <TabsList><TabsTrigger v-for="[value, label, test] in tests" :key="value" :value="value">{{ label }} {{ invoices.filter(test).length }}</TabsTrigger></TabsList>
      </Tabs>
      <InputGroup class="max-w-56"><InputGroupInput v-model="search" type="search" placeholder="Search invoices" aria-label="Search invoices" /><InputGroupAddon><SearchIcon /></InputGroupAddon></InputGroup>
      <p v-if="owed" class="ml-auto text-sm text-muted-foreground"><span class="font-medium text-foreground">{{ money(owed) }}</span> unpaid</p>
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
