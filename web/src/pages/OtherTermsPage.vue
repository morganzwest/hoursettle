<script setup lang="ts">
import { useDebounceFn } from '@vueuse/core'
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, useLoad } from '../api'
import AgreementForm from '../components/AgreementForm.vue'
import AppDialog from '../components/AppDialog.vue'
import AppSelect from '../components/AppSelect.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import FormField from '../components/FormField.vue'
import PageHeader from '../components/PageHeader.vue'
import { agreedTerms, difference, kinds, readTerms, typed, type TermsForm } from '../components/terms'
import TermsDialog from '../components/TermsDialog.vue'
import TermsFields from '../components/TermsFields.vue'
import { addDays, clock, describeKind, longDate, longMonth, money, monthRange, short, today, words } from '../format'
import { can } from '../session'
import type { OtherTerms, Replay, ReplaySide } from '../types'

// Works out an agreement's finished months again, under terms it did not have.
const props = defineProps<{ id: string }>()
const router = useRouter()

const form = ref<TermsForm>()
const from = ref<string>()
/** Counts changes to the form, to tell which one an answer is for. */
let asked = 0
const stale = ref(false)
const { data, error, reload } = useLoad(async () => {
  const mine = asked
  const path = `/agreements/${props.id}/replay`
  if (!form.value) {
    const first = await api.post<Replay>(path, { from: null, other: null })
    if (!first.starts.length) return { ...first, tried: undefined, mine }
    from.value = first.from!
    form.value = typed(first.suggestions[0]?.terms ?? agreedTerms(first.agreement))
  }
  const other = readTerms(form.value)
  const answer = await api.post<Replay>(path, { from: from.value, other })
  return { ...answer, tried: other, mine }
})
const again = useDebounceFn(reload, 300)
watch([form, from], (_, [before]) => {
  if (!before) return
  asked++
  stale.value = true // until the answer for these terms is here
  void again()
}, { deep: true })
watch(data, (d) => {
  if (d?.mine === asked) stale.value = false
})
/** The terms the answer on the page is for. */
const tried = computed(() => data.value?.tried)

const agreement = computed(() => data.value?.agreement)
const agreed = computed(() => (agreement.value ? agreedTerms(agreement.value) : undefined))
const shortcuts = computed(() => [...(data.value?.suggestions ?? []), { name: 'As agreed', terms: agreed.value! }])
const chosen = (t: OtherTerms) => !!tried.value && difference(t, tried.value) === 'none'
const types = kinds.filter((k) => k.kind !== 'prepaid').map((k) => ({ value: k.kind, label: k.name, hint: k.about }))
const starts = computed(() => [...(data.value?.starts ?? [])].reverse().map((m) => ({ value: m, label: longMonth(m) })))

/** The answer, once there is one to compare with. */
const sides = computed(() => {
  const d = data.value
  return d?.agreed && d.other ? { ...d, agreed: d.agreed, other: d.other, from: d.from!, to: d.to! } : null
})
const months = computed(() => sides.value?.agreed.months.length ?? 0)
/** What they were charged, with months not settled yet as the agreed terms have them. */
const paid = computed(() => {
  const { agreed: a, charged } = sides.value!
  return a.totalPence + (charged ? charged.billedPence - charged.agreedPence : 0)
})
const change = computed(() => sides.value!.other.totalPence - paid.value)
const by = (pence: number) => `${money(Math.abs(pence))} ${pence < 0 ? 'less' : 'more'}`
/** Nothing has been changed yet. */
const same = computed(() => move.value === 'none' && sides.value!.other.totalPence === sides.value!.agreed.totalPence)
const headline = computed(() => {
  const name = agreement.value!.clientName
  if (same.value) return 'These are the terms they have'
  // It cannot tell whether a discount would have been given.
  if (sides.value!.discountsPence) return change.value ? `These terms come to ${by(change.value)}, before discounts` : 'These terms come to the same, before discounts'
  // Nobody here knows what they paid somewhere else.
  if (sides.value!.elsewhere) return change.value ? `These terms come to ${by(change.value)}` : 'These terms come to the same'
  return change.value ? `${name} would have paid ${by(change.value)}` : `${name} would have paid the same`
})
const share = computed(() => {
  if (paid.value <= 0 || !change.value || same.value) return ''
  const percent = Math.round((Math.abs(change.value) / paid.value) * 100)
  return ` That is ${percent || 'under 1'}% ${change.value < 0 ? 'less' : 'more'}.`
})
const span = computed(() => {
  if (same.value) return 'Change something to see what it would have come to.'
  const { from: a, to: b } = sides.value!
  return a === b ? `In ${longMonth(a)}.` : `Over ${months.value} months, ${longMonth(a)} to ${longMonth(b)}.`
})
const rows = computed(() => {
  const { agreed: a, other: b } = sides.value!
  const hours = (minutes: number, pence?: number) => (minutes ? clock(minutes) + (pence === undefined ? '' : `, ${money(pence)}`) : 'None')
  const row = (label: string, show: (s: ReplaySide) => string): [string, string, string] => [label, show(a), show(b)]
  return [
    ['Terms', describeKind(agreed.value!), describeKind(tried.value!)] as [string, string, string],
    row('Monthly fees', (s) => money(s.feesPence)),
    row('Hours charged on top', (s) => hours(s.billedMinutes, s.extraPence)),
    ...(a.absorbedMinutes || b.absorbedMinutes ? [row('Over, and not billed', (s) => hours(s.absorbedMinutes))] : []),
    ...(a.expiredMinutes || b.expiredMinutes ? [row('Unused, and expired', (s) => hours(s.expiredMinutes))] : []),
    ...(a.carriedMinutes || b.carriedMinutes ? [row('Unused, and carried on', (s) => hours(s.carriedMinutes))] : []),
    row('Total before tax', (s) => money(s.totalPence)),
    row('For each hour worked', (s) => (s.perHourPence === null ? '' : money(s.perHourPence))),
  ]
})
/** What to know before relying on it. */
const notes = computed(() => {
  const { agreed: a, other: b, charged, closed, elsewhere, from: first, to } = sides.value!
  const last = agreement.value!.end && agreement.value!.end.slice(0, 7) === to ? agreement.value!.end : monthRange(to)[1]
  const out: string[] = []
  if (elsewhere) out.push(`${elsewhere === first ? `${longMonth(first)} was` : `${longMonth(first)} to ${longMonth(elsewhere)} were`} invoiced elsewhere. What was charged then is not known here, so ${elsewhere === first ? 'it counts' : 'they count'} as the agreed terms have ${elsewhere === first ? 'it' : 'them'}.`)
  if (charged) {
    const when = elsewhere ? `With that, ${charged.to === to ? '' : `up to ${longMonth(charged.to)}, `}they were` : charged.to === to ? 'They were' : `Up to ${longMonth(charged.to)} they were`
    out.push(`${when} charged ${money(charged.billedPence)}. That is ${by(charged.billedPence - charged.agreedPence)} than the terms as agreed come to, because hours were waived, set by hand, carried in or agreed at another price.${same.value ? '' : ' The difference above is from what they were charged.'}`)
  }
  if (sides.value!.discountsPence) out.push(`Discounts of ${money(sides.value!.discountsPence)} on the invoices for these months are left out, on both sides.`)
  if (closed !== to && elsewhere !== to) out.push(closed ? `Months after ${longMonth(closed)} are not settled yet. They count as the agreed terms have them.` : elsewhere ? 'The months after that are not settled yet, so they count the same way.' : 'The first period is not settled yet, so it counts as the agreed terms have it.')
  if (a.cut || b.cut) {
    const whose = a.cut && b.cut ? 'Both would' : a.cut ? 'The agreed terms would' : 'The other terms would'
    out.push(`${whose} have settled later. Here everything is settled on ${longDate(last)}, so that both sides cover the same time.`)
  }
  if (agreement.value!.terms.some((t) => t.from > `${first}-01` && t.from <= last)) out.push('The agreed terms changed during this time, and each month counts as it was then.')
  return out
})

const move = computed(() => (tried.value && agreed.value ? difference(agreed.value, tried.value) : 'none'))
const over = computed(() => !!agreement.value?.end && agreement.value.end < today())
/** The first day after the period under way, when nothing is cut short. */
const next = computed(() => {
  const a = agreement.value!
  if (over.value) return today()
  let day = a.start.slice(0, 8) + '01'
  while (day <= today()) day = monthRange(day, a.windowMonths)[0]
  return a.end && addDays(a.end, 1) < day ? addDays(a.end, 1) : day
})
const changing = ref(false)
const starting = ref(false)
</script>

<template>
  <PageHeader title="Try other terms" :trail="agreement ? [[`/clients/${agreement.clientId}`, agreement.clientName], [`/agreements/${id}`, agreement.name]] : [['/clients', 'Clients']]" />
  <ErrorNote v-if="!data" :message="error" />
  <Skeleton v-if="!data && !error" class="h-64 rounded-xl" />
  <EmptyState v-else-if="data && !data.starts.length" title="Nothing to compare yet" description="This works from finished months. Come back when the first one is over.">
    <Button variant="outline" as-child><RouterLink :to="`/agreements/${id}`">Back to the agreement</RouterLink></Button>
  </EmptyState>
  <div v-else-if="data && form" class="grid items-start gap-x-14 gap-y-10 lg:grid-cols-[20rem_minmax(0,1fr)] lg:grid-rows-[auto_1fr]">
    <!-- First, so that on a phone it is above the form it answers. -->
    <Card v-if="sides" class="lg:col-start-2" :aria-busy="stale && !error">
      <CardHeader class="transition-opacity" :class="{ 'opacity-50': stale }">
        <CardTitle class="text-xl leading-tight" role="status">{{ headline }}</CardTitle>
        <CardDescription>{{ span }}{{ share }}<template v-if="months < 3 && !same">{{ ' ' }}That is little to go on.</template></CardDescription>
      </CardHeader>
    </Card>
    <Card class="lg:col-start-1 lg:row-span-2 lg:row-start-1">
      <CardHeader><CardTitle>Other terms</CardTitle></CardHeader>
      <CardContent class="space-y-4">
        <div class="flex flex-wrap gap-1.5" role="group" aria-label="Terms to start from">
          <Button v-for="s in shortcuts" :key="s.name" type="button" :variant="chosen(s.terms) ? 'secondary' : 'outline'" size="sm" :aria-pressed="chosen(s.terms)" @click="form = typed(s.terms)">{{ s.name }}</Button>
        </div>
        <FormField v-slot="{ id: field }" label="Type"><AppSelect :id="field" v-model="form.kind" :options="types" /></FormField>
        <div class="grid grid-cols-2 items-end gap-x-3 gap-y-4"><TermsFields v-model="form" /></div>
        <FormField v-if="starts.length > 1" v-slot="{ id: field }" label="Starting in" :hint="agreement!.windowMonths > 1 ? 'The start of one of its periods.' : undefined"><AppSelect :id="field" v-model="from" :options="starts" /></FormField>
        <ErrorNote :message="error" />
      </CardContent>
    </Card>

    <div v-if="sides" class="min-w-0 space-y-10 transition-opacity lg:col-start-2" :class="{ 'opacity-50': stale }">
      <Card>
        <CardContent class="space-y-3">
          <Table>
            <TableHeader><TableRow><TableHead><span class="sr-only">What</span></TableHead><TableHead class="text-right">As agreed</TableHead><TableHead class="text-right">Other terms</TableHead></TableRow></TableHeader>
            <TableBody>
              <TableRow v-for="[label, a, b] in rows" :key="label" :class="{ 'font-semibold': label === 'Total before tax' }">
                <TableCell class="align-top whitespace-normal" :class="{ 'text-muted-foreground': label !== 'Total before tax' }">{{ label }}</TableCell>
                <TableCell class="text-right align-top whitespace-normal">{{ a }}</TableCell><TableCell class="text-right align-top whitespace-normal">{{ b }}</TableCell>
              </TableRow>
            </TableBody>
          </Table>
          <p v-for="n in notes" :key="n" class="text-muted-foreground">{{ n }}</p>
          <p v-if="can('billing') && data.replacedBy && (move === 'agreement' || over)">
            <RouterLink :to="`/agreements/${data.replacedBy.id}`" class="underline underline-offset-4">{{ data.replacedBy.name }}</RouterLink> takes over from this on {{ longDate(data.replacedBy.start) }}, so nothing else can.
          </p>
          <div v-else-if="can('billing') && move === 'figures' && !over" class="flex flex-wrap items-center gap-x-3 gap-y-2">
            <Button :disabled="stale" @click="changing = true">Use these terms</Button>
            <p class="text-xs text-muted-foreground">From a date you choose. Closed months stay as they are.</p>
          </div>
          <div v-else-if="can('billing') && move !== 'none'" class="flex flex-wrap items-center gap-x-3 gap-y-2">
            <Button :disabled="stale" @click="starting = true">Start an agreement like this</Button>
            <p class="text-xs text-muted-foreground">{{ over ? 'The one they had has ended.' : 'This ends the one they have, and moves its projects.' }}</p>
          </div>
        </CardContent>
      </Card>
      <Card>
        <CardHeader><CardTitle>Month by month</CardTitle></CardHeader>
        <CardContent>
          <Table>
            <TableHeader><TableRow><TableHead>Month</TableHead><TableHead class="text-right max-sm:hidden">Hours</TableHead><TableHead class="text-right">As agreed</TableHead><TableHead class="text-right">Other terms</TableHead></TableRow></TableHeader>
            <TableBody>
              <TableRow v-for="(m, i) in sides.agreed.months" :key="m.month">
                <TableCell class="max-sm:whitespace-normal">{{ longMonth(m.month) }}<span class="block text-xs text-muted-foreground sm:hidden">{{ words(m.usedMinutes) }}</span></TableCell><TableCell class="text-right max-sm:hidden">{{ short(m.usedMinutes) }}</TableCell>
                <TableCell class="text-right">{{ money(m.feePence + m.extraPence) }}</TableCell>
                <TableCell class="text-right">{{ money(sides.other.months[i]!.feePence + sides.other.months[i]!.extraPence) }}</TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </CardContent>
      </Card>
    </div>

    <TermsDialog v-if="tried" v-model:open="changing" :agreement="agreement!" :terms="tried" @saved="router.push(`/agreements/${id}`)" @stale="reload" />
    <AppDialog v-model:open="starting" :title="`Start an agreement for ${agreement!.clientName}`" wide>
      <AgreementForm v-if="starting" :client="{ id: agreement!.clientId }" :terms="tried" :replaces="{ id: agreement!.id, name: agreement!.name, from: next, end: agreement!.end, asked: data!.asked, invoicedFrom: agreement!.invoicedFrom }" @saved="(n) => router.push(`/agreements/${n}`)" @cancel="starting = false" />
    </AppDialog>
  </div>
</template>
