<script setup lang="ts">
import { ChevronDownIcon } from '@lucide/vue'
import { computed, reactive, ref, useTemplateRef, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { api, keepFocus, useLoad } from '../api'
import { invoiceNumber } from '../format'
import { failedToLoad, type Notice } from '../notices'
import { can } from '../session'
import type { Books, Payment, PaymentStatus } from '../types'
import BookNotices from './BookNotices.vue'
import EmailNotices from './EmailNotices.vue'
import PaymentProblem from './PaymentProblem.vue'

// Above the list of invoices: whatever needs a person, the worst first, in one
// box that is never long unless somebody opens it.
const emit = defineEmits<{ changed: []; ready: []; failed: [ids: number[]]; books: [books: Books | null] }>()
const from = reactive<{ email?: Notice[]; books?: Notice[] }>({})
const accounts = useTemplateRef<{ reload: () => Promise<void> }>('accounts')
defineExpose({ reload: () => accounts.value?.reload() })

const paying = useLoad(() => api.get<PaymentStatus>('/payment-status'))
const online = computed((): Notice[] => {
  const s = paying.data.value
  if (!s) return [failedToLoad('payments', 'Online payments', paying.reload)]
  const why = s.problem || s.unfollowed
  return !why ? [] : [{
    key: 'payments', rank: 1, bad: true, ...(can('admin') && { label: 'Online payment', to: '/online-payment' }),
    text: `${s.problem ? 'Clients cannot pay online at the moment.' : 'Hoursettle cannot follow a payment that was made before.'} ${why}${can('admin') ? '' : ' Tell an admin.'}`,
  }]
})

const ready = computed(() => !!(paying.data.value || paying.error.value) && !!from.email && !!from.books)
watch(ready, () => emit('ready'))
const all = computed((): (Notice | Payment)[] => [
  ...(paying.data.value?.payments ?? []), ...[...online.value, ...(from.email ?? []), ...(from.books ?? [])].sort((a, b) => a.rank - b.rank),
])
const few = 3
const most = 5 // links in one of them
const open = ref(false)
const shown = computed(() => (open.value || all.value.length <= few ? all.value : all.value.slice(0, few)))
const isPayment = (n: Notice | Payment): n is Payment => 'amountPence' in n
const act = async (n: Notice) => {
  await n.act?.()
  keepFocus() // the button may have done its job, and gone
}
const settled = async () => {
  await paying.reload()
  keepFocus()
  emit('changed')
}
</script>

<template>
  <EmailNotices @notices="from.email = $event" @failed="emit('failed', $event)" @changed="emit('changed')" />
  <BookNotices ref="accounts" @notices="from.books = $event" @books="emit('books', $event)" />
  <section v-if="ready && all.length" aria-label="Needs attention" class="mb-6 divide-y rounded-xl bg-muted/70 text-sm">
    <template v-for="n in shown" :key="isPayment(n) ? `payment ${n.id}` : n.key">
      <PaymentProblem v-if="isPayment(n)" :payment="n" class="rounded-none! border-x-0! border-t-0! first:rounded-t-xl!" @changed="settled" />
      <div v-else class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 py-2.5 pr-2.5 pl-4">
        <p class="min-w-0 flex-1 basis-60" :class="{ 'text-destructive': n.bad }">{{ n.text }}<template v-if="n.links"><template v-for="(l, i) in n.links.slice(0, most)" :key="l.id">{{ i ? ', ' : ' ' }}<RouterLink :to="`/invoices/${l.id}`" class="font-medium underline underline-offset-4">{{ invoiceNumber(l.number) }}</RouterLink></template>{{ n.links.length > most ? ` and ${n.links.length - most} more` : '' }}.</template></p>
        <Button v-if="n.to" variant="outline" size="sm" as-child><RouterLink :to="n.to">{{ n.label }}</RouterLink></Button>
        <Button v-else-if="n.act" variant="outline" size="sm" @click="act(n)">{{ n.label }}</Button>
      </div>
    </template>
    <Button v-if="all.length > few" variant="ghost" size="sm" class="my-0.5 ml-0.5" :aria-expanded="open" @click="open = !open">{{ open ? 'Show fewer' : `${all.length - few} more` }}<ChevronDownIcon class="transition-transform" :class="{ 'rotate-180': open }" /></Button>
  </section>
</template>
