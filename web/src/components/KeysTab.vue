<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { DialogFooter } from '@/components/ui/dialog'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, keepFocus, useAction, useLoad } from '../api'
import { mediumDate, moment, today } from '../format'
import type { ApiKey } from '../types'
import AppDialog from './AppDialog.vue'
import AppSelect from './AppSelect.vue'
import ConfirmDialog from './ConfirmDialog.vue'
import CopyField from './CopyField.vue'
import DatePicker from './DatePicker.vue'
import EmptyState from './EmptyState.vue'
import ErrorNote from './ErrorNote.vue'
import FormField from './FormField.vue'
import TextField from './TextField.vue'

const adding = defineModel<boolean>('adding', { required: true })
const { data: keys, error: loadError, reload } = useLoad(() => api.get<ApiKey[]>('/keys'))

// Being able to change something includes seeing it, so each is one choice.
type Level = '' | 'see' | 'change'
const subjects = [
  ['clients', 'Clients and projects', ''],
  ['time', 'Time', 'With people’s names, and nothing else about them.'],
  ['invoices', 'Agreements and invoices', 'Without this, a key never receives an amount.'],
] as const
type Subject = (typeof subjects)[number][0]
const levels = (s: Subject) => [
  { value: '' as Level, label: 'No access' },
  { value: 'see' as Level, label: 'See' },
  { value: 'change' as Level, label: 'See and change', hint: s === 'invoices' ? 'Mark invoices as paid, not paid or void.' : undefined },
]
const form = reactive({ name: '', lastDay: '', clients: '' as Level, time: '' as Level, invoices: '' as Level })
const permissions = computed(() => subjects.flatMap(([s]) => (form[s] ? [form[s] === 'change' ? `${s}:change` : s] : [])))
const may = (k: ApiKey) => {
  const has = (level: Level) => subjects.filter(([s]) => (s !== 'invoices' || level === 'see') && k.permissions.includes(level === 'change' ? `${s}:change` : s) && (level === 'change' || !k.permissions.includes(`${s}:change`))).map(([, label]) => label.toLowerCase())
  const lines = [['Change', has('change')], ['See', has('see')]].filter(([, l]) => l!.length).map(([verb, l]) => `${verb} ${(l as string[]).join('; ')}`)
  return k.permissions.includes('invoices:change') ? [...lines, 'See agreements and invoices, and mark invoices as paid or void'] : lines
}

const { busy, error, run } = useAction()
watch(adding, (now) => {
  if (now) Object.assign(form, { name: '', lastDay: '', clients: '', time: '', invoices: '' })
  error.value = ''
})
const made = reactive({ open: false, name: '', secret: '' })
const make = () => {
  if (!permissions.value.length) return void (error.value = 'Choose at least one thing it may see.')
  return run(async () => {
    const { secret } = await api.post<{ secret: string }>('/keys', { name: form.name, permissions: permissions.value, lastDay: form.lastDay || null })
    Object.assign(made, { open: true, name: form.name, secret })
    adding.value = false
    await reload()
  })
}
watch(() => made.open, (open) => {
  if (open) return
  made.secret = ''
  keepFocus()
})

const deleting = ref<ApiKey>()
const remove = async () => {
  await api.delete(`/keys/${deleting.value!.id}`)
  toast.success('Key deleted')
  await reload()
  keepFocus()
}
const base = location.origin + '/v1'
const capital = (s: string) => s[0]!.toUpperCase() + s.slice(1)
</script>

<template>
  <ErrorNote :message="loadError" />
  <EmptyState v-if="keys && !keys.length" title="No keys yet" description="A key lets another program see or change what is in Hoursettle, and no more than you choose." />
  <Card v-else-if="keys" class="gap-0 py-1">
    <CardContent>
      <Table>
        <TableHeader><TableRow><TableHead>Name</TableHead><TableHead class="max-md:hidden">May</TableHead><TableHead class="max-sm:hidden">Last used</TableHead><TableHead class="max-sm:hidden">Last day</TableHead><TableHead class="max-lg:hidden">Made by</TableHead><TableHead><span class="sr-only">Delete</span></TableHead></TableRow></TableHeader>
        <TableBody>
          <TableRow v-for="k in keys" :key="k.id">
            <TableCell class="align-top wrap-anywhere whitespace-normal">
              <span class="font-medium">{{ k.name }}</span>
              <p class="text-xs text-muted-foreground">Ends in <span class="font-mono">{{ k.ending }}</span></p>
              <p v-for="m in may(k)" :key="m" class="text-xs text-muted-foreground md:hidden">{{ m }}</p>
              <p class="text-xs text-muted-foreground sm:hidden">{{ k.lastUsedAt ? `Used ${moment(k.lastUsedAt)}` : 'Never used' }}</p>
              <Badge v-if="k.expired" variant="destructive" class="mt-1 sm:hidden">Stopped {{ mediumDate(k.lastDay!) }}</Badge>
              <p v-else-if="k.lastDay" class="text-xs text-muted-foreground sm:hidden">Until {{ mediumDate(k.lastDay) }}</p>
            </TableCell>
            <TableCell class="align-top whitespace-normal max-md:hidden"><p v-for="m in may(k)" :key="m">{{ m }}</p></TableCell>
            <TableCell class="align-top text-muted-foreground max-sm:hidden">{{ k.lastUsedAt ? capital(moment(k.lastUsedAt)) : 'Never' }}</TableCell>
            <TableCell class="align-top max-sm:hidden"><Badge v-if="k.expired" variant="destructive">Stopped {{ mediumDate(k.lastDay!) }}</Badge><span v-else class="text-muted-foreground">{{ k.lastDay ? mediumDate(k.lastDay) : 'None' }}</span></TableCell>
            <TableCell class="align-top whitespace-normal text-muted-foreground max-lg:hidden">{{ k.madeBy }}{{ k.makerLeft ? ', who has left' : '' }}</TableCell>
            <TableCell class="text-right align-top"><Button variant="outline" size="sm" :aria-label="`Delete ${k.name}`" @click="deleting = k">Delete</Button></TableCell>
          </TableRow>
        </TableBody>
      </Table>
    </CardContent>
  </Card>
  <p v-if="keys" class="mt-3 text-sm wrap-anywhere text-muted-foreground">Programs use keys at <code>{{ base }}</code>. <a href="https://github.com/morganzwest/hoursettle/blob/main/docs/API.md" target="_blank" rel="noreferrer" class="underline underline-offset-4">How to use the API</a></p>

  <AppDialog v-model:open="adding" title="Make a key">
    <form class="space-y-4" @submit.prevent="make">
      <TextField v-model="form.name" label="Name" hint="What will use it, such as Payroll." maxlength="60" autocomplete="off" required />
      <FormField v-for="[s, label, hint] in subjects" :key="s" v-slot="{ id, hintId }" :label="label" :hint="hint || undefined">
        <AppSelect :id="id" v-model="form[s]" :options="levels(s)" :aria-describedby="hintId" />
      </FormField>
      <FormField v-slot="{ id, hintId }" label="Last day" hint="It stops at the end of this day.">
        <DatePicker :id="id" v-model="form.lastDay" :min="today()" :aria-describedby="hintId" optional placeholder="No last day" />
      </FormField>
      <ErrorNote :message="error" />
      <DialogFooter>
        <Button type="button" variant="outline" @click="adding = false">Cancel</Button>
        <Button :aria-disabled="busy">Make the key</Button>
      </DialogFooter>
    </form>
  </AppDialog>
  <AppDialog v-model:open="made.open" keep :title="`The key for ${made.name}`" description="Copy it now. It is not shown again.">
    <CopyField label="Key" :value="made.secret" />
    <DialogFooter><Button @click="made.open = false">Done</Button></DialogFooter>
  </AppDialog>
  <ConfirmDialog v-if="deleting" :open="true" :title="`Delete the key for ${deleting.name}?`" description="Whatever uses it stops working at once." confirm="Delete key" destructive :action="remove" @update:open="$event || (deleting = undefined)" />
</template>
