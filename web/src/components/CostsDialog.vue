<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { Skeleton } from '@/components/ui/skeleton'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, useAction, useLoad } from '../api'
import { mediumDate, money, moneyHint, monthRange, parseMoney, today } from '../format'
import type { PersonCost } from '../types'
import AppDialog from './AppDialog.vue'
import DatePicker from './DatePicker.vue'
import ErrorNote from './ErrorNote.vue'
import FormField from './FormField.vue'
import TextField from './TextField.vue'

// Everybody and what an hour of their time costs, then one person at a time.
const emit = defineEmits<{ changed: [] }>()
const open = defineModel<boolean>('open', { required: true })
const { data: people, error: loadError, reload } = useLoad(async () => (open.value ? api.get<PersonCost[]>('/costs') : null))
const chosen = ref<number | null>(null)
watch(open, (on) => {
  chosen.value = null
  if (on) void reload()
})
const person = computed(() => people.value?.find((p) => p.userId === chosen.value))
const history = computed(() => [...(person.value?.costs ?? [])].reverse())
/** What they cost now, and from when, which may not be the last figure. */
const now = (p: PersonCost) => p.costs.findLast((c) => !c.from || c.from <= today())
const next = (p: PersonCost) => p.costs.find((c) => c.from && c.from > today())
const since = (from: string | null) => (from ? mediumDate(from) : 'The start')

const amount = ref('')
const from = ref('')
const { busy, error, run } = useAction()
async function choose(p: PersonCost) {
  chosen.value = p.userId
  amount.value = error.value = ''
  from.value = p.costs.length ? monthRange(today())[0] : ''
  await nextTick()
  document.querySelector<HTMLElement>('[data-amount]')?.focus()
}
async function back() {
  const id = chosen.value
  chosen.value = null
  await nextTick()
  document.querySelector<HTMLElement>(`[data-cost="${id}"]`)?.focus()
}
const changed = async () => {
  await reload()
  emit('changed')
}
function save() {
  const hourPence = parseMoney(amount.value)
  if (hourPence === null) error.value = 'Enter money in pounds, like 40 or 41.50.' + moneyHint(amount.value)
  else
    void run(async () => {
      await api.put(`/costs/${chosen.value}`, { from: (person.value?.costs.length && from.value) || null, hourPence })
      await changed()
      await back()
    })
}
const remove = (date: string | null) =>
  run(async () => {
    await api.delete(`/costs/${chosen.value}${date ? `?from=${date}` : ''}`)
    await changed()
  })
</script>

<template>
  <AppDialog
    v-model:open="open"
    :title="person ? `What ${person.name} costs` : 'Costs per hour'"
    :description="person ? undefined : 'What an hour of each person\'s time costs you: pay, tax, pension and holidays, divided by the hours they work. Only admins see this.'"
  >
    <ErrorNote :message="loadError" />
    <form v-if="person" class="space-y-4" @submit.prevent="save">
      <div class="grid items-start gap-4" :class="{ 'sm:grid-cols-2': person.costs.length }">
        <TextField v-model="amount" label="Cost an hour (£)" inputmode="decimal" autocomplete="off" required data-amount />
        <FormField v-if="person.costs.length" v-slot="{ id }" label="From"><DatePicker :id="id" v-model="from" optional placeholder="The start" /></FormField>
      </div>
      <p class="text-sm text-muted-foreground">{{ !person.costs.length ? 'It covers all their time so far. When it changes, add a new figure from that day.' : from ? 'Time before then keeps the old cost.' : 'This replaces their first figure.' }}</p>
      <Table v-if="history.length">
        <TableHeader><TableRow><TableHead class="pl-0">From</TableHead><TableHead class="text-right">An hour</TableHead><TableHead class="pr-0"><span class="sr-only">Remove</span></TableHead></TableRow></TableHeader>
        <TableBody>
          <TableRow v-for="c in history" :key="c.from ?? ''" class="hover:bg-transparent">
            <TableCell class="pl-0">{{ since(c.from) }}</TableCell><TableCell class="text-right">{{ money(c.hourPence) }}</TableCell>
            <TableCell class="pr-0 text-right"><Button v-if="c.from || history.length === 1" type="button" variant="ghost" size="sm" :aria-disabled="busy" :aria-label="`Remove ${money(c.hourPence)} from ${since(c.from)}`" @click="remove(c.from)">Remove</Button></TableCell>
          </TableRow>
        </TableBody>
      </Table>
      <ErrorNote :message="error" />
      <DialogFooter>
        <Button type="button" variant="outline" @click="back">Back</Button>
        <Button :aria-disabled="busy">Save cost</Button>
      </DialogFooter>
    </form>
    <Table v-else-if="people">
      <TableHeader><TableRow><TableHead class="pl-0">Person</TableHead><TableHead class="text-right">An hour</TableHead><TableHead class="max-sm:hidden">Since</TableHead><TableHead class="pr-0"><span class="sr-only">Change</span></TableHead></TableRow></TableHeader>
      <TableBody>
        <TableRow v-for="p in people" :key="p.userId" class="hover:bg-transparent">
          <TableCell class="pl-0 whitespace-normal">{{ p.name }}<p v-if="!p.active" class="text-xs text-muted-foreground">No longer active</p></TableCell>
          <TableCell class="text-right" :class="{ 'text-muted-foreground': !p.costs.length }">{{ p.costs.length ? money(now(p)!.hourPence) : 'Not set' }}<p v-if="next(p)" class="text-xs whitespace-normal text-muted-foreground">{{ money(next(p)!.hourPence) }} from {{ mediumDate(next(p)!.from!) }}</p></TableCell>
          <TableCell class="text-muted-foreground max-sm:hidden">{{ p.costs.length ? since(now(p)!.from) : '' }}</TableCell>
          <TableCell class="pr-0 text-right"><Button variant="outline" size="sm" :data-cost="p.userId" :aria-label="`${p.costs.length ? 'Change' : 'Set'} what ${p.name} costs`" @click="choose(p)">{{ p.costs.length ? 'Change' : 'Set' }}</Button></TableCell>
        </TableRow>
      </TableBody>
    </Table>
    <Skeleton v-else-if="!loadError" class="h-64" />
  </AppDialog>
</template>
