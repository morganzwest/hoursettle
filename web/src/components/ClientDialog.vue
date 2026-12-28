<script setup lang="ts">
import { reactive, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { api, useAction } from '../api'
import type { Client } from '../types'
import AppDialog from './AppDialog.vue'
import ErrorNote from './ErrorNote.vue'
import SwitchField from './SwitchField.vue'
import TextField from './TextField.vue'

const props = defineProps<{ client?: Client }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [id: number] }>()

const form = reactive({ name: '', contactName: '', contactEmail: '', address: '', active: true })
const { busy, error, run } = useAction()
watch(open, (now) => {
  if (!now) return
  const { name = '', contactName = '', contactEmail = '', address = '', active = true } = props.client ?? {}
  Object.assign(form, { name, contactName, contactEmail, address, active })
  error.value = ''
}, { immediate: true })

const save = () =>
  run(async () => {
    const id = props.client?.id
    if (id) await api.put(`/clients/${id}`, form)
    const saved = id ?? (await api.post<{ id: number }>('/clients', form)).id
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
      <TextField v-model="form.address" label="Address" hint="Appears on their invoices." multiline maxlength="500" />
      <SwitchField v-if="client" v-model="form.active" label="Current client" hint="Turn this off to archive them." />
      <ErrorNote :message="error" />
      <DialogFooter>
        <Button type="button" variant="outline" @click="open = false">Cancel</Button>
        <Button :disabled="busy">{{ client ? 'Save changes' : 'Add client' }}</Button>
      </DialogFooter>
    </form>
  </AppDialog>
</template>
