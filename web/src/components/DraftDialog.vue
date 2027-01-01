<script setup lang="ts">
import { PlusIcon, XIcon } from '@lucide/vue'
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { api, ApiError, keepFocus, useAction } from '../api'
import { money, moneyHint, parseMoney, parsePercent, percent } from '../format'
import { takeOff, type Discount } from '../invoices'
import type { Invoice } from '../types'
import AppDialog from './AppDialog.vue'
import AppSelect from './AppSelect.vue'
import ConfirmDialog from './ConfirmDialog.vue'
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
/** Whether what somebody else changed has been pointed out, so that saving again replaces it. */
const replacing = ref(false)
/** The row whose amount cannot be read, once saving has been tried. */
const wrong = ref(0)
const pounds = (pence: number) => (pence / 100).toFixed(2)

watch(open, (now) => {
  if (!now) return
  const inv = props.invoice
  lines.value = inv.lines.filter((l) => l.kind === 'added').map((l) => row(l.description, pounds(l.amountPence)))
  discounts.value = inv.lines.filter((l) => l.kind === 'discount').map((l) =>
    l.percentBasisPoints ? row(l.description, String(l.percentBasisPoints / 100), '%') : row(l.description, pounds(l.wantedPence ?? -l.amountPence)))
  form.note = inv.note
  error.value = ''
  replacing.value = false
  wrong.value = 0
  saved = typed()
}, { immediate: true })

// Fifty lines are a lot to lose to a click beside the dialog.
const typed = () => JSON.stringify([lines.value, discounts.value, form.note])
let saved = ''
const discarding = ref(false)
const shown = computed({
  get: () => open.value,
  set: (on) => {
    if (busy.value) return
    if (!on && typed() !== saved) discarding.value = true
    else open.value = on
  },
})

async function add(list: Row[], what: string, unit: Row['unit'] = '£') {
  const added = row('', '', unit)
  list.push(added)
  await nextTick()
  document.getElementById(`${what}-${added.id}`)?.focus()
}

async function remove(list: Row[], what: string, i: number) {
  list.splice(i, 1)
  await nextTick()
  const next = list[Math.min(i, list.length - 1)]
  document.getElementById(next ? `remove-${what}-${next.id}` : `add-${what}`)?.focus()
}

/** What to put right is out of date once anything is. */
watch([lines, discounts], () => {
  if (!wrong.value) return
  wrong.value = 0
  error.value = ''
}, { deep: true })
/** What somebody else left on the draft, once it has been loaded again. */
const theirs = computed(() => {
  const list = props.invoice.lines.filter((l) => l.kind).map((l) => `${l.description} ${l.percentBasisPoints ? percent(l.percentBasisPoints) : money(l.amountPence)}`)
  if (props.invoice.note) list.push(`the note “${props.invoice.note}”`)
  return list.join('; ')
})

const read = (r: Row) => (r.unit === '%' ? parsePercent(r.amount) : parseMoney(r.amount))
const agreed = computed(() => props.invoice.lines.filter((l) => !l.kind).reduce((n, l) => n + l.amountPence, 0))
/** Names the first amount that has been typed but cannot be read, as the total would leave it out. */
const unread = computed(() => {
  const at = (list: Row[], what: string) => list.flatMap((r, i) => (r.amount.trim() && read(r) === null ? [`${what} ${i + 1}`] : []))
  return [...at(lines.value, 'line'), ...at(discounts.value, 'discount')][0]
})
const charges = computed(() => agreed.value + lines.value.reduce((n, r) => n + (read(r) ?? 0), 0))
const result = computed(() => takeOff(charges.value, discounts.value.map((r): Discount => (r.unit === '%' ? { basisPoints: read(r) ?? 0 } : { pence: read(r) ?? 0 }))))
const before = computed(() => (props.invoice.taxRateBasisPoints ? ` before ${props.invoice.taxLabel}` : ''))

function save() {
  const body = [...lines.value.map((r) => ({ r, kind: 'added' })), ...discounts.value.map((r) => ({ r, kind: 'discount' }))]
  const bad = body.find(({ r }) => read(r) === null)
  wrong.value = bad?.r.id ?? 0
  if (bad) {
    const which = bad.kind === 'added' ? `Line ${lines.value.indexOf(bad.r) + 1}` : `Discount ${discounts.value.indexOf(bad.r) + 1}`
    error.value = `${which}: enter ${bad.r.unit === '%' ? 'a percentage like 10 or 12.5' : 'money in pounds, like 1000 or 99.50'}.${bad.r.unit === '%' ? '' : moneyHint(bad.r.amount)}`
    document.getElementById(`amount-${bad.r.id}`)?.focus()
    return
  }
  void run(async () => {
    await api.put(`/invoices/${props.invoice.id}/draft`, {
      revision: props.invoice.revision, note: form.note,
      lines: body.map(({ r, kind }) => ({ kind, description: r.description, [r.unit === '%' ? 'percentBasisPoints' : 'amountPence']: read(r) })),
    }).catch((e) => {
      if (!(e instanceof ApiError) || e.status !== 409) throw e
      emit('stale')
      replacing.value = true
      throw new ApiError(409, 'Somebody else changed this draft, or more charges joined it. Saving what you typed replaces the lines, discounts and note that are there now.')
    })
    open.value = false
    emit('saved')
  })
}
</script>

<template>
  <AppDialog v-model:open="shown" class="scroll-pb-44 sm:scroll-pb-20" title="Edit draft" description="What came from the agreements stays as it is." wide>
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
            <InputGroupInput :id="`amount-${r.id}`" v-model="r.amount" :aria-invalid="wrong === r.id || undefined" inputmode="decimal" :aria-label="`Amount of ${what} ${i + 1}`" required />
          </InputGroup>
          <Input v-else :id="`amount-${r.id}`" v-model="r.amount" :aria-invalid="wrong === r.id || undefined" class="w-32 max-sm:flex-1" inputmode="decimal" :aria-label="`Percentage of ${what} ${i + 1}`" required />
          <div v-if="what === 'discount'" class="w-17 shrink-0"><AppSelect v-model="r.unit" :options="[{ value: '£', label: '£' }, { value: '%', label: '%' }]" :aria-label="`Pounds or a percentage for ${what} ${i + 1}`" /></div>
          <Button :id="`remove-${what}-${r.id}`" type="button" variant="ghost" size="icon" :aria-label="`Remove ${what} ${i + 1}`" @click="remove(list, what, i)"><XIcon /></Button>
        </div>
        <Button :id="`add-${what}`" type="button" variant="outline" size="sm" @click="add(list, what, what === 'discount' ? '%' : '£')"><PlusIcon />{{ button }}</Button>
      </fieldset>
      <TextField v-model="form.note" label="Note" hint="The client sees this below the total." multiline rows="3" maxlength="1000" />
      <DialogFooter class="sticky -bottom-6 -mx-6 -mb-6 border-t bg-popover px-6 py-4 sm:flex-wrap sm:items-center">
        <ErrorNote :message="error" class="max-sm:order-last sm:basis-full" />
        <p v-if="replacing" class="max-h-24 overflow-y-auto wrap-anywhere max-sm:order-last sm:basis-full">There now: {{ theirs || 'nothing added' }}.</p>
        <p class="mr-auto max-sm:order-last max-sm:mb-1" aria-live="polite">
          <span v-if="unread">The amount of {{ unread }} cannot be read.</span>
          <span v-else-if="result.fit"><span class="font-medium">{{ money(result.left) }}</span>{{ before }}<span v-if="result.left < charges">, after {{ money(charges - result.left) }} off</span></span>
          <span v-else class="text-destructive">The discounts come to more than the {{ money(charges) }} charged.</span>
        </p>
        <Button type="button" variant="outline" @click="shown = false">Cancel</Button>
        <Button :aria-disabled="busy">{{ replacing ? 'Replace theirs' : 'Save' }}</Button>
      </DialogFooter>
    </form>
  </AppDialog>
  <ConfirmDialog v-model:open="discarding" title="Discard your changes?" description="What you typed is not saved." confirm="Discard" cancel="Keep editing" destructive :action="async () => { open = false; keepFocus() }" />
</template>
