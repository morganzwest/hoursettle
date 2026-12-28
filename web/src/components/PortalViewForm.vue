<script setup lang="ts">
import type { PortalView } from '../types'
import AppSelect from './AppSelect.vue'
import FormField from './FormField.vue'
import SwitchField from './SwitchField.vue'

// What a client can see in the portal.
const view = defineModel<PortalView>({ required: true })
const times = [
  { value: 'entries' as const, label: 'Every entry', hint: 'Each piece of work, with its date' },
  { value: 'totals' as const, label: 'Totals only', hint: 'Hours for each project, with no detail' },
  { value: 'none' as const, label: 'No time' },
]
</script>

<template>
  <div class="space-y-4">
    <FormField v-slot="{ id }" label="Time"><AppSelect :id="id" v-model="view.time" :options="times" /></FormField>
    <template v-if="view.time !== 'none'">
      <SwitchField v-if="view.time === 'entries'" v-model="view.descriptions" label="Descriptions" hint="What was written about each entry." />
      <SwitchField v-model="view.people" label="Names of your people" hint="Who did the work." />
      <SwitchField v-model="view.unbilled" label="Time you do not charge for" />
      <SwitchField v-model="view.downloads" label="Excel downloads" hint="Of the same time, and no more." />
    </template>
    <SwitchField v-model="view.hoursLeft" label="Hours left" hint="Used and left on their agreements." />
    <SwitchField v-if="view.time !== 'none' || view.hoursLeft" v-model="view.openMonths" label="Months still open" hint="Shows time as soon as it is logged. Leave this off to check it first and close the month." />
    <SwitchField v-model="view.invoices" label="Invoices" hint="Issued and paid ones. Drafts are never shown." />
  </div>
</template>
