<script setup lang="ts">
import { computed, reactive, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { DialogFooter } from '@/components/ui/dialog'
import { FieldLegend, FieldSet } from '@/components/ui/field'
import { Skeleton } from '@/components/ui/skeleton'
import { api, useAction, useLoad } from '../api'
import { longDate, moneyHint, parseMoney, parseTime, timeHint, today } from '../format'
import type { Agreement, ClientCard, People, Project } from '../types'
import AppCombobox from './AppCombobox.vue'
import AppDialog from './AppDialog.vue'
import AppSelect from './AppSelect.vue'
import DatePicker from './DatePicker.vue'
import ErrorNote from './ErrorNote.vue'
import FormField from './FormField.vue'
import SwitchField from './SwitchField.vue'
import TextField from './TextField.vue'

// Adds or edits a project. Given a client, the project is for them.
const props = defineProps<{ project?: Project; clientId?: number }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()

const { data: choices, error: loadError, reload } = useLoad(async () => {
  const [clients, agreements, { users }] = await Promise.all([
    api.get<ClientCard[]>('/clients'),
    api.get<Agreement[]>('/agreements'),
    api.get<People>('/people'),
  ])
  return { clients, agreements, users }
})

type Billing = number | 'fixed' | 'none'
const form = reactive({ name: '', clientId: null as number | null, billing: 'none' as Billing, price: '', estimate: '', start: today(), active: true, memberIds: [] as number[] })

const clients = computed(() => [
  { value: null as number | null, label: 'No client', hint: 'Internal work' },
  ...(choices.value?.clients.filter((c) => c.active || c.id === form.clientId) ?? []).map((c) => ({ value: c.id as number | null, label: c.name })),
])
const over = (a: Agreement) => !!a.end && a.end < today()
const billing = computed(() => [
  ...(choices.value?.agreements.filter((a) => a.clientId === form.clientId && (a.id === props.project?.agreementId || (a.kind !== 'fixed' && !a.succeeded))) ?? [])
    .sort((a, b) => Number(over(a)) - Number(over(b))).map((a) => ({
    value: a.id as Billing, label: a.name, hint: over(a) ? `Ended ${longDate(a.end!)}` : { fixed: 'Fixed price', prepaid: 'Its hours come out of these prepaid ones' }[a.kind as string] ?? 'Its hours come out of this agreement',
  })),
  ...(props.project ? [] : [{ value: 'fixed' as Billing, label: 'Fixed price', hint: 'One price for the whole project' }]),
  { value: 'none' as Billing, label: 'Not billable', hint: 'Time is recorded, and never charged' },
])
const people = computed(() => choices.value?.users.filter((u) => u.active || form.memberIds.includes(u.id)) ?? [])

const { busy, error, run } = useAction()
watch(open, (now) => {
  if (!now) return
  void reload()
  const p = props.project
  Object.assign(form, {
    name: p?.name ?? '', clientId: p?.clientId ?? props.clientId ?? null, billing: p?.agreementId ?? 'none', price: '', estimate: '', start: today(),
    active: p?.active ?? true, memberIds: [...(p?.memberIds ?? [])],
  })
  error.value = ''
}, { immediate: true })
// Offer the client's first agreement, for a new project.
watch([() => form.clientId, choices], () => {
  if (!choices.value) return // it is not known yet what there is
  if (!billing.value.some((b) => b.value === form.billing) || (!props.project && form.billing === 'none')) form.billing = billing.value[0]!.value
}, { immediate: true })

const toggle = (id: number, on: boolean) => (form.memberIds = on ? [...form.memberIds, id] : form.memberIds.filter((m) => m !== id))

function save() {
  const fee = parseMoney(form.price)
  const estimate = form.estimate ? parseTime(form.estimate) : null
  const fixed = !!form.clientId && form.billing === 'fixed'
  if (fixed && !fee) return void (error.value = 'Enter the price in pounds, like 3500.' + moneyHint(form.price))
  if (fixed && form.estimate && estimate === null) return void (error.value = 'Enter the estimate in hours, like 40.' + timeHint(form.estimate))
  void run(async () => {
    const body = {
      name: form.name, clientId: form.clientId, active: form.active, memberIds: form.memberIds,
      agreementId: form.clientId && typeof form.billing === 'number' ? form.billing : null,
      fixedPrice: fixed ? { feePence: fee, estimateMinutes: estimate, start: form.start } : null,
    }
    await (props.project ? api.put(`/projects/${props.project.id}`, body) : api.post('/projects', body))
    open.value = false
    emit('saved')
  })
}
</script>

<template>
  <AppDialog v-model:open="open" :title="project ? 'Edit project' : 'Add project'">
    <ErrorNote :message="loadError" />
    <form class="space-y-4" @submit.prevent="save">
      <TextField v-model="form.name" label="Name" maxlength="100" required />
      <Skeleton v-if="!choices && !loadError" class="h-48" />
      <template v-if="choices">
      <FormField v-if="!clientId" v-slot="{ id }" label="Client">
        <AppCombobox :id="id" v-model="form.clientId" :options="clients" search="Search clients" :disabled="!!project?.clientId" />
      </FormField>
      <template v-if="form.clientId">
        <FormField v-slot="{ id }" label="Billing" :hint="project ? 'Time already logged stays with its current agreement.' : undefined">
          <AppSelect :id="id" v-model="form.billing" :options="billing" />
        </FormField>
        <div v-if="form.billing === 'fixed'" class="grid gap-4 sm:grid-cols-2">
          <TextField v-model="form.price" label="Price (£)" inputmode="decimal" required />
          <TextField v-model="form.estimate" label="Estimated hours, if any" />
          <FormField v-slot="{ id }" label="Starts"><DatePicker :id="id" v-model="form.start" /></FormField>
        </div>
      </template>
      <FieldSet>
        <FieldLegend variant="label">Who can log time to it</FieldLegend>
        <div class="grid max-h-44 gap-2 overflow-y-auto rounded-lg border p-2.5 sm:grid-cols-2">
          <label v-for="u in people" :key="u.id" class="flex items-center gap-2 text-sm">
            <Checkbox :model-value="form.memberIds.includes(u.id)" @update:model-value="toggle(u.id, !!$event)" />{{ u.name }}
          </label>
        </div>
        <p class="text-xs text-muted-foreground">Managers and admins can log time to any project.</p>
      </FieldSet>
      <SwitchField v-if="project" v-model="form.active" label="Open for new time" />
      </template>
      <ErrorNote :message="error" />
      <DialogFooter>
        <Button type="button" variant="outline" @click="open = false">Cancel</Button>
        <Button :disabled="busy || !choices">{{ project ? 'Save changes' : 'Add project' }}</Button>
      </DialogFooter>
    </form>
  </AppDialog>
</template>
