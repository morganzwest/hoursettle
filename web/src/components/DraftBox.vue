<script setup lang="ts">
import { ChevronDownIcon } from '@lucide/vue'
import { computed, ref, useId } from 'vue'
import { useRouter } from 'vue-router'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { api, useAction } from '../api'
import { listed, longMonth, money } from '../format'
import { can } from '../session'
import { partLabel } from '../invoices'
import type { Invoice, InvoicePart, InvoiceRef } from '../types'
import CombineDialog from './CombineDialog.vue'
import ConfirmDialog from './ConfirmDialog.vue'
import ErrorNote from './ErrorNote.vue'
import InvoicePortalSwitch from './InvoicePortalSwitch.vue'

// Above a draft: what needs doing, what is on it, and its switches.
const props = defineProps<{ invoice: Invoice; lacks: string[] }>()
const emit = defineEmits<{ changed: [] }>()
const router = useRouter()
const id = useId()
const { busy, error, run } = useAction()

const others = computed(() => props.invoice.others ?? [])
const several = computed(() => props.invoice.parts.length > 1)
const before = computed(() => (props.invoice.taxRateBasisPoints ? ` before ${props.invoice.taxLabel}` : ''))
const combining = ref(false)
/** On a phone, what is on it is folded away, unless something there needs doing. */
const unfolded = ref(props.invoice.parts.some((p) => p.waiting))
const stays = computed(() => !!props.invoice.note || props.invoice.lines.some((l) => l.kind))

const taking = ref<InvoicePart>()
const asking = computed({ get: () => !!taking.value, set: (on) => { if (!on) taking.value = undefined } })
async function moveOut(part: InvoicePart) {
  const { invoice } = await api.post<{ invoice: InvoiceRef | null }>(`/invoices/${props.invoice.id}/move-out`, { revision: props.invoice.revision, part: part.id }).catch((e) => {
    emit('changed') // so that it can be looked at again
    throw e
  })
  if (!invoice) return void (await router.push('/invoices'))
  if (invoice.id !== props.invoice.id) toast.success(`${partLabel(part)} is on a draft of its own${stays.value ? '. Added lines, discounts and the note stayed here' : ''}`, { action: { label: 'Open', onClick: () => router.push(`/invoices/${invoice.id}`) } })
  emit('changed')
}
const joins = (on: boolean) => run(async () => { await api.put(`/invoices/${props.invoice.id}/options`, { joins: on }) }).then(() => emit('changed'))
</script>

<template>
  <div class="mx-auto mb-5 max-w-4xl space-y-2 rounded-xl bg-muted/70 px-4 py-3 text-sm print:hidden">
    <p v-if="invoice.problem" class="text-destructive">{{ invoice.problem }} <RouterLink v-if="invoice.parts.some((p) => p.waiting)" to="/month-end" class="underline underline-offset-4">Go to month end</RouterLink></p>
    <p v-if="lacks.length" class="text-over-text">It is missing {{ listed(lacks) }}.{{ invoice.taxRateBasisPoints ? '' : ' It charges no tax either.' }} <RouterLink v-if="can('admin')" to="/settings" class="underline underline-offset-4">Fill in your company’s details</RouterLink><template v-else>Ask an admin to fill in the company’s details.</template></p>
    <div v-if="invoice.unprinted" class="text-over-text">
      <p>The PDF cannot show these words properly. Letters that it does not have come out as question marks. You can still issue the invoice.</p>
      <ul class="mt-1 list-disc pl-5">
        <!-- Each word keeps its own direction, and does not turn the sentence around. -->
        <li v-for="u in invoice.unprinted" :key="u.where" class="wrap-anywhere">In {{ u.where }}: <template v-for="(word, i) in u.words.slice(0, 5)" :key="word">{{ i ? ', ' : '' }}<bdi>{{ word }}</bdi></template>{{ u.words.length > 5 ? ` and ${u.words.length - 5} more` : '' }}</li>
      </ul>
    </div>
    <p v-if="invoice.unclosed?.length">{{ invoice.unclosed.join('; ') }} {{ invoice.unclosed.length === 1 ? 'is' : 'are' }} not closed yet. <RouterLink to="/month-end" class="underline underline-offset-4">Go to month end</RouterLink></p>
    <div v-if="others.length" class="flex items-center justify-between gap-4">
      <p>{{ invoice.buyerName }} has {{ others.length === 1 ? 'another draft' : `${others.length} other drafts` }}, for {{ money(others.reduce((n, o) => n + o.subtotalPence, 0)) }}{{ before }}.</p>
      <Button variant="outline" size="sm" @click="combining = true">Combine</Button>
    </div>

    <template v-if="several || invoice.parts.some((p) => p.waiting)">
      <Button variant="ghost" size="sm" class="-ml-2.5 sm:hidden" :aria-expanded="unfolded" @click="unfolded = !unfolded">{{ invoice.parts.length }} {{ several ? 'agreements' : 'agreement' }} on this invoice<ChevronDownIcon class="transition-transform" :class="{ 'rotate-180': unfolded }" /></Button>
      <ul class="space-y-1.5" :class="{ 'max-sm:hidden': !unfolded }">
        <li v-for="p in invoice.parts" :key="p.id" class="flex items-center justify-between gap-4">
          <p><RouterLink :to="`/agreements/${p.agreementId}`" class="underline underline-offset-4">{{ p.name }}</RouterLink>{{ p.month ? `, ${longMonth(p.month)}` : ', fixed price' }} <span class="text-muted-foreground">{{ p.waiting ? 'open again' : money(p.amountPence) }}</span></p>
          <Button v-if="p.waiting" variant="outline" size="sm" :aria-label="`Take off ${partLabel(p)}`" @click="taking = p">Take off</Button>
          <Button v-else-if="several" variant="outline" size="sm" :aria-label="`Move out ${partLabel(p)}`" :aria-disabled="busy" @click="run(() => moveOut(p))">Move out</Button>
        </li>
      </ul>
    </template>
    <p v-if="invoice.topUpMinutes" class="text-muted-foreground">To change the hours or their price, <RouterLink :to="`/agreements/${invoice.parts[0]?.agreementId}`" class="underline underline-offset-4">remove the top-up</RouterLink> and add it again.</p>
    <p v-else-if="several" class="text-muted-foreground max-sm:hidden">To change the hours, open an agreement and reopen its month.</p>
    <p v-else-if="invoice.parts[0]?.month && !invoice.parts[0].waiting" class="text-muted-foreground">To change the hours, <RouterLink :to="`/agreements/${invoice.parts[0].agreementId}`" class="underline underline-offset-4">reopen the month</RouterLink>.</p>

    <div v-if="invoice.joins !== undefined" class="flex items-center justify-between gap-4">
      <p><Label :for="id" class="mr-1.5 inline">Add new charges</Label><span :id="`${id}-hint`" class="text-muted-foreground">{{ !invoice.joins ? 'They start another draft.' : invoice.inPortal ? 'They join this draft until it is issued.' : 'They start another draft, because this one is hidden.' }}</span></p>
      <Switch :id="id" :aria-describedby="`${id}-hint`" :model-value="invoice.joins" :aria-disabled="busy" @update:model-value="joins" />
    </div>
    <InvoicePortalSwitch :invoice="invoice" @changed="emit('changed')" />
    <ErrorNote :message="error" />
  </div>
  <CombineDialog v-model:open="combining" :invoice="invoice" @saved="emit('changed')" @stale="emit('changed')" />
  <ConfirmDialog
    v-if="taking" v-model:open="asking" :title="several ? `Take ${partLabel(taking)} off this draft?` : 'Delete this draft?'"
    :description="several ? 'Closing the month again starts another draft for it.' : 'Its added lines, discounts and note are lost. Closing the month again starts another draft.'"
    :confirm="several ? 'Take off' : 'Delete draft'" :destructive="!several" :action="() => moveOut(taking!)"
  />
</template>
