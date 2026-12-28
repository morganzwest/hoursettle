<script setup lang="ts">
import { reactive, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { api, useAction } from '../api'
import { session } from '../session'
import type { AlertState, Client } from '../types'
import AppDialog from './AppDialog.vue'
import ErrorNote from './ErrorNote.vue'
import SwitchField from './SwitchField.vue'
import TextField from './TextField.vue'

const props = defineProps<{ client?: Client & { alertState?: AlertState } }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [id: number] }>()

const form = reactive({ name: '', contactName: '', contactEmail: '', address: '', active: true, reference: '', paymentDays: '' as string | number, invoiceEmail: '', reminders: true, alerts: true, combineInvoices: false })
const { busy, error, run } = useAction()
watch(open, (now) => {
  if (!now) return
  const { name = '', contactName = '', contactEmail = '', address = '', active = true, reference = '', paymentDays, invoiceEmail = '', remindersPaused, alertsPaused, combineInvoices = false } = props.client ?? {}
  Object.assign(form, { name, contactName, contactEmail, address, active, reference, paymentDays: paymentDays ?? '', invoiceEmail, reminders: !remindersPaused, alerts: !alertsPaused, combineInvoices })
  error.value = ''
}, { immediate: true })

const save = () =>
  run(async () => {
    const id = props.client?.id
    const { reminders, alerts, ...details } = form
    const body = { ...details, paymentDays: form.paymentDays === '' ? null : Number(form.paymentDays), remindersPaused: !reminders, alertsPaused: !alerts }
    if (id) await api.put(`/clients/${id}`, body)
    const saved = id ?? (await api.post<{ id: number }>('/clients', body)).id
    open.value = false
    emit('saved', saved)
  })
</script>

<template>
  <AppDialog v-model:open="open" :title="client ? 'Edit client' : 'Add client'">
    <form class="space-y-4" @submit.prevent="save">
      <TextField v-model="form.name" label="Name" maxlength="100" required />
      <div class="grid gap-4 sm:grid-cols-2">
        <TextField v-model="form.contactName" label="Contact name" maxlength="100" />
        <TextField v-model="form.contactEmail" label="Contact email" type="email" />
      </div>
      <TextField v-model="form.invoiceEmail" label="Email for invoices" hint="Leave empty to use the contact's." type="email" />
      <TextField v-model="form.address" label="Address" hint="Appears on their invoices." multiline maxlength="500" />
      <div class="grid items-start gap-4 sm:grid-cols-2">
        <TextField v-model="form.reference" label="Reference" hint="A purchase order, for their invoices." maxlength="60" />
        <TextField v-model="form.paymentDays" label="Days to pay" hint="Leave empty for your usual." type="number" min="0" max="365" />
      </div>
      <SwitchField v-model="form.combineInvoices" label="One invoice for everything" hint="New charges go on one draft until you issue it." />
      <SwitchField v-if="client && session?.reminders" v-model="form.reminders" label="Late payment reminders" hint="Turn this off to pause them for this client." />
      <SwitchField v-if="client?.alertState && client.alertState !== 'off'" v-model="form.alerts" label="Emails about hours used" hint="At 75%, 90% and 100%. Turn this off to pause them for this client." />
      <SwitchField v-if="client" v-model="form.active" label="Current client" hint="Turn this off to archive them." />
      <ErrorNote :message="error" />
      <DialogFooter>
        <Button type="button" variant="outline" @click="open = false">Cancel</Button>
        <Button :disabled="busy">{{ client ? 'Save changes' : 'Add client' }}</Button>
      </DialogFooter>
    </form>
  </AppDialog>
</template>
