<script setup lang="ts">
import { DownloadIcon } from '@lucide/vue'
import { computed } from 'vue'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { DialogFooter } from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import AppDialog from '../components/AppDialog.vue'
import AppSelect from '../components/AppSelect.vue'
import FormField from '../components/FormField.vue'
import type { Group } from '../types'

// What goes in the file is kept with the report's other choices, so saving the
// report saves this too.
const props = defineProps<{ query: string; sheets: string; columns: string; hours: string; narrowed: boolean; table: boolean; group: Group }>()
const emit = defineEmits<{ set: [Record<string, string | null>] }>()
const open = defineModel<boolean>('open', { required: true })

// These match exportSheets and entryColumns in internal/httpapi/export.go.
const sheets = computed<[string, string, string][]>(() => [
  // Without a table of time on screen, it is still the time in groups.
  props.table ? ['report', 'The table on screen', 'Grouped the way you have it now'] : ['report', `Time by ${props.group}`, 'Hours for each'],
  ['clients', 'Clients', 'Hours for each'],
  ['projects', 'Projects', 'Hours for each'],
  ['people', 'People', 'Hours for each'],
  ['months', 'Clients by month', 'A column for each month'],
  ['agreements', 'Agreements', 'Hours, fees and earnings per hour'],
  ['agreement-months', 'Agreements by month', 'The working behind each one'],
  ['fixed', 'Fixed prices', 'If any were worked on'],
  ['prepaid', 'Prepaid hours', 'If there are any'],
  ['invoices', 'Invoices', 'Issued between the dates'],
  ['unpaid', 'Unpaid', 'By how late they are'],
  ['entries', 'Time entries', 'Every one of them'],
  ['each-client', 'A sheet for each client', 'Their time entries, ready to send'],
])
const columns: [string, string][] = [
  ['date', 'Date'], ['person', 'Person'], ['client', 'Client'], ['project', 'Project'], ['agreement', 'Agreement'], ['description', 'Description'],
  ['hours', 'Hours'], ['billable', 'Billable'], ['counts-in', 'Month it counts in'], ['locked', 'Month closed'],
]
const usual = sheets.value.map(([k]) => k).filter((k) => k !== 'each-client')

const pickedSheets = computed(() => (props.sheets ? props.sheets.split(',') : usual))
const pickedColumns = computed(() => (props.columns ? props.columns.split(',') : columns.map(([k]) => k)))
const toggle = (all: string[], picked: string[], key: string, on: boolean) => all.filter((k) => (k === key ? on : picked.includes(k)))
const setSheets = (list: string[]) => emit('set', { sheets: list.join(',') === usual.join(',') ? null : list.join(',') })
const setColumns = (list: string[]) => emit('set', { columns: list.length === columns.length ? null : list.join(',') })
const hasEntries = computed(() => pickedSheets.value.some((s) => s === 'entries' || s === 'each-client'))
const href = computed(() => {
  const q = new URLSearchParams(props.query)
  q.set('sheets', pickedSheets.value.join(','))
  q.set('columns', pickedColumns.value.join(','))
  if (props.hours) q.set('hours', props.hours)
  return `/api/reports/export.xlsx?${q}`
})
</script>

<template>
  <AppDialog v-model:open="open" title="Export to Excel" description="Dates, hours and money go in as real values, with totals that follow your filters. The first sheet has a summary and charts." wide>
    <fieldset>
      <div class="mb-2 flex items-center justify-between">
        <legend class="font-medium">Sheets</legend>
        <span class="flex gap-1"><Button type="button" variant="ghost" size="xs" @click="setSheets(sheets.map(([k]) => k))">All</Button><Button type="button" variant="ghost" size="xs" @click="setSheets(usual)">The usual</Button></span>
      </div>
      <div class="grid gap-x-6 gap-y-2.5 sm:grid-cols-2">
        <div v-for="[key, label, hint] in sheets" :key="key" class="flex items-start gap-2.5">
          <Checkbox :id="`sheet-${key}`" class="mt-0.5" :model-value="pickedSheets.includes(key)" :disabled="pickedSheets.length === 1 && pickedSheets.includes(key)" @update:model-value="setSheets(toggle(sheets.map(([k]) => k), pickedSheets, key, $event === true))" />
          <Label :for="`sheet-${key}`" class="block leading-snug">{{ label }}<span class="block text-xs font-normal text-muted-foreground">{{ hint }}</span></Label>
        </div>
      </div>
    </fieldset>
    <fieldset v-if="hasEntries">
      <legend class="mb-2 font-medium">Columns for time entries</legend>
      <div class="grid grid-cols-2 gap-x-6 gap-y-2 sm:grid-cols-4">
        <div v-for="[key, label] in columns" :key="key" class="flex items-center gap-2.5">
          <Checkbox :id="`column-${key}`" :model-value="pickedColumns.includes(key)" :disabled="pickedColumns.length === 1 && pickedColumns.includes(key)" @update:model-value="setColumns(toggle(columns.map(([k]) => k), pickedColumns, key, $event === true))" />
          <Label :for="`column-${key}`" class="font-normal">{{ label }}</Label>
        </div>
      </div>
    </fieldset>
    <FormField v-slot="{ id }" label="Show hours as" class="max-w-56">
      <AppSelect :id="id" :model-value="hours" :options="[{ value: '', label: 'Decimals, 7.50' }, { value: 'clock', label: 'Hours and minutes, 7:30' }]" @update:model-value="emit('set', { hours: $event! })" />
    </FormField>
    <p v-if="narrowed" class="text-muted-foreground">You have narrowed this to a person, a project or one kind of time. Agreements and invoices cannot be split that way, so those sheets still cover each client in full.</p>
    <DialogFooter class="items-center">
      <Button variant="link" as-child class="text-muted-foreground sm:mr-auto"><a :href="`/api/reports/time.csv?${query}`" download>Only the entries, as CSV</a></Button>
      <Button as-child><a :href="href" download @click="open = false"><DownloadIcon />Download Excel file</a></Button>
    </DialogFooter>
  </AppDialog>
</template>
