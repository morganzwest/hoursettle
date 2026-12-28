<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button } from '@/components/ui/button'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api, useLoad } from '../api'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import InvoiceTable from '../components/InvoiceTable.vue'
import PageHeader from '../components/PageHeader.vue'
import type { InvoiceSummary } from '../types'

const { data: invoices, error } = useLoad(() => api.get<InvoiceSummary[]>('/invoices'))
type Show = 'all' | 'draft' | 'unpaid' | 'overdue' | 'paid'
const tests: [Show, string, (i: InvoiceSummary) => boolean][] = [
  ['all', 'All', () => true],
  ['draft', 'Drafts', (i) => i.status === 'draft'],
  ['unpaid', 'Unpaid', (i) => i.status === 'issued'],
  ['overdue', 'Overdue', (i) => i.overdue],
  ['paid', 'Paid', (i) => i.status === 'paid'],
]
const show = ref<Show>('all')
const listed = computed(() => invoices.value?.filter(tests.find(([s]) => s === show.value)![2]) ?? [])
</script>

<template>
  <PageHeader title="Invoices" />
  <ErrorNote :message="error" />
  <EmptyState v-if="invoices && !invoices.length" title="No invoices yet" description="Closing a month drafts its invoice here.">
    <Button as-child><RouterLink to="/month-end">Go to month end</RouterLink></Button>
  </EmptyState>
  <template v-else-if="invoices">
    <Tabs v-model="show" class="mb-3 max-w-full overflow-x-auto">
      <TabsList><TabsTrigger v-for="[value, label, test] in tests" :key="value" :value="value">{{ label }} <span class="text-muted-foreground">{{ invoices.filter(test).length }}</span></TabsTrigger></TabsList>
    </Tabs>
    <InvoiceTable v-if="listed.length" :invoices="listed" show-client />
    <EmptyState v-else title="None right now" />
  </template>
</template>
