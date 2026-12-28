<script setup lang="ts">
import { PlusIcon, XIcon } from '@lucide/vue'
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { api, ApiError, useAction } from '../api'
import { money, parseMoney, parsePercent } from '../format'
import { takeOff, type Discount } from '../invoices'
import type { Invoice } from '../types'
import AppDialog from './AppDialog.vue'
import AppSelect from './AppSelect.vue'
import ErrorNote from './ErrorNote.vue'
import TextField from './TextField.vue'

// What a manager adds to a draft: lines, discounts and a note.
const props = defineProps<{ invoice: Invoice }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: []; stale: [] }>()

interface Row {
  id: number
  description: string
  amount: string
  unit: '£' | '%'
}
let last = 0
const row = (description = '', amount = '', unit: Row['unit'] = '£'): Row => ({ id: ++last, description, amount, unit })
const lines = ref<Row[]>([])
const discounts = ref<Row[]>([])
const form = reactive({ note: '' })
const { busy, error, run } = useAction()
const pounds = (pence: number) => (pence / 100).toFixed(2)

watch(open, (now) => {
  if (!now) return
  const inv = props.invoice
  lines.value = inv.lines.filter((l) => l.kind === 'added').map((l) => row(l.description, pounds(l.amountPence)))
  discounts.value = inv.lines.filter((l) => l.kind === 'discount').map((l) =>
    l.percentBasisPoints ? row(l.description, String(l.percentBasisPoints / 100), '%') : row(l.description, pounds(l.wantedPence ?? -l.amountPence)))
  form.note = inv.note
  error.value = ''
}, { immediate: true })

async function add(list: Row[], what: string, unit: Row['unit'] = '£') {
  const added = row('', '', unit)
  list.push(added)
  await nextTick()
  document.getElementById(`${what}-${added.id}`)?.focus()
}

const read = (r: Row) => (r.unit === '%' ? parsePercent(r.amount) : parseMoney(r.amount))
const agreed = computed(() => props.invoice.lines.filter((l) => !l.kind).reduce((n, l) => n + l.amountPence, 0))
const charges = computed(() => agreed.value + lines.value.reduce((n, r) => n + (read(r) ?? 0), 0))
const result = computed(() => takeOff(charges.value, discounts.value.map((r): Discount => (r.unit === '%' ? { basisPoints: read(r) ?? 0 } : { pence: read(r) ?? 0 }))))
const before = computed(() => (props.invoice.taxRateBasisPoints ? ` before ${props.invoice.taxLabel}` : ''))

function save() {
  const body = [...lines.value.map((r) => ({ r, kind: 'added' })), ...discounts.value.map((r) => ({ r, kind: 'discount' }))]
  const wrong = body.find(({ r }) => read(r) === null)
  if (wrong) {
    error.value = wrong.r.unit === '%' ? 'Enter a percentage like 10 or 12.5.' : 'Enter money in pounds, like 1000 or 99.50.'
    return
  }
  void run(async () => {
    await api.put(`/invoices/${props.invoice.id}/draft`, {
      revision: props.invoice.revision, note: form.note,
      lines: body.map(({ r, kind }) => ({ kind, description: r.description, [r.unit === '%' ? 'percentBasisPoints' : 'amountPence']: read(r) })),
    }).catch((e) => {
      if (!(e instanceof ApiError) || e.status !== 409) throw e
      emit('stale')
      throw new ApiError(409, 'Somebody else changed this draft, or more charges joined it. What you typed is still here. Saving again replaces the lines, discounts and note that they left.')
    })
    open.value = false
    emit('saved')
  })
}
</script>

<template>
  <AppDialog v-model:open="open" title="Edit draft" description="What came from the agreements stays as it is." wide>
    <form class="space-y-4" @submit.prevent="save">
      <fieldset v-for="{ list, name, what, button, example } in [
        { list: lines, name: 'Added lines', what: 'line', button: 'Add line', example: 'Workshop materials' },
        { list: discounts, name: 'Discounts', what: 'discount', button: 'Add discount', example: 'Loyalty discount' },
      ]" :key="what" class="space-y-2">
        <legend class="mb-2 font-medium">{{ name }}</legend>
        <div v-for="(r, i) in list" :key="r.id" class="flex flex-wrap items-center gap-2 max-sm:border-b max-sm:pb-2.5">
          <Input :id="`${what}-${r.id}`" v-model="r.description" class="min-w-0 flex-1 max-sm:basis-full" :aria-label="`What ${what} ${i + 1} is for`" :placeholder="example" maxlength="200" required />
          <InputGroup v-if="r.unit === '£'" class="w-32 max-sm:flex-1">
            <InputGroupAddon>£</InputGroupAddon>
            <InputGroupInput v-model="r.amount" inputmode="decimal" :aria-label="`Amount of ${what} ${i + 1}`" required />
          </InputGroup>
          <Input v-else v-model="r.amount" class="w-32 max-sm:flex-1" inputmode="decimal" :aria-label="`Percentage of ${what} ${i + 1}`" required />
          <div v-if="what === 'discount'" class="w-17 shrink-0"><AppSelect v-model="r.unit" :options="[{ value: '£', label: '£' }, { value: '%', label: '%' }]" :aria-label="`Pounds or a percentage for ${what} ${i + 1}`" /></div>
          <Button type="button" variant="ghost" size="icon" :aria-label="`Remove ${what} ${i + 1}`" @click="list.splice(i, 1)"><XIcon /></Button>
        </div>
        <Button type="button" variant="outline" size="sm" @click="add(list, what, what === 'discount' ? '%' : '£')"><PlusIcon />{{ button }}</Button>
      </fieldset>
      <TextField v-model="form.note" label="Note" hint="The client sees this below the total." multiline rows="3" maxlength="1000" />
      <ErrorNote :message="error" />
      <DialogFooter class="sticky -bottom-4 bg-muted sm:items-center">
        <p class="mr-auto max-sm:order-last max-sm:mb-1" aria-live="polite">
          <span v-if="result.fit"><span class="font-medium">{{ money(result.left) }}</span>{{ before }}<span v-if="result.left < charges" class="text-muted-foreground">, after {{ money(charges - result.left) }} off</span></span>
          <span v-else class="text-destructive">The discounts come to more than the {{ money(charges) }} charged.</span>
        </p>
        <Button type="button" variant="outline" @click="open = false">Cancel</Button>
        <Button :disabled="busy">Save</Button>
      </DialogFooter>
    </form>
  </AppDialog>
</template>
