<script setup lang="ts">
import { CircleCheckIcon, ClockIcon, CornerUpLeftIcon } from '@lucide/vue'
import { computed, ref } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { api, keepFocus, useAction } from '../api'
import { clock, listed, today, words } from '../format'
import { isPart, nearlyOver, range, submittable } from '../time'
import type { WeekPart, WeekView } from '../types'
import AppDialog from './AppDialog.vue'
import ErrorNote from './ErrorNote.vue'
import TextField from './TextField.vue'

// Where the week stands, in one line for each part of it.
const props = defineProps<{ week: WeekView; refresh: () => Promise<unknown> }>()

const missing = computed(() => Math.max(0, (props.week.expectedMinutes ?? 0) - props.week.minutes))
const late = computed(() => nearlyOver(props.week.parts[0]!.first))
const ready = computed(() => submittable(props.week))
/** It may be before the first week that needs approval. */
const approves = computed(() => props.week.approval && props.week.parts.some((p) => p.needed))
/** Both parts of a week say the same thing once, if there is only one thing to say. */
const lines = computed(() => {
  const parts = props.week.parts
    .filter((p) => (p.asked || p.status !== 'open') && (!p.closed || p.status === 'approved'))
    .map((p) => ({ ...p, of: [p] }))
  const says = (p: WeekPart) => JSON.stringify([p.status, p.status !== 'open' && [p.closed, p.by, p.note, p.approvers]])
  const same = parts.length === 2 && says(parts[0]!) === says(parts[1]!) && !parts[0]!.reason && !parts[1]!.reason && (parts[0]!.status !== 'open' || ready.value.length === 2)
  return same ? [{ ...parts[0]!, changed: parts.some((p) => p.changed), last: parts[1]!.last, of: parts.flatMap((p) => p.of) }] : parts
})
const whole = (p: WeekPart) => !isPart(p)
const who = ({ approvers }: WeekPart) => (approvers.length > 3 ? `${approvers[0]} or a manager` : listed(approvers).replace(' and ', ' or '))

const asking = ref(false)
const note = ref('')
/** The parts that are about to be submitted. */
const chosen = ref<WeekPart[]>([])
const { busy, error, run } = useAction()
const submit = () =>
  run(async () => {
    await api.post('/week/submit', { weeks: chosen.value.map((p) => p.first), note: note.value })
    asking.value = false
    note.value = ''
    toast.success(approves.value ? (chosen.value.some((p) => p.approvers.length) ? 'Submitted' : 'Approved') : 'Thanks. You will not get an email about this week.')
    await props.refresh() // which takes the button away
    keepFocus()
  })
const early = computed(() => !late.value && chosen.value.some((p) => p.last >= today()))
/** Hours are for a whole week, so they say nothing about half of one while the rest is to come. */
const short = computed(() => (late.value && chosen.value.length === props.week.parts.filter((p) => p.asked).length ? missing.value : 0))
const why = computed(() => {
  if (early.value) return 'This week is not over yet. You can submit it now, and still change it afterwards.'
  if (short.value) return `You have logged ${words(props.week.minutes)} of ${words(props.week.expectedMinutes!)}. You can submit it like this, and say why.`
  return 'Whoever approves it sees your note. You can still change your time afterwards.'
})
function ask(parts: WeekPart[]) {
  chosen.value = parts
  note.value = before(parts)
  error.value = ''
  asking.value = true
}
/** What they wrote last time still holds, unless they change it. */
const before = (parts: WeekPart[]) => parts.map((p) => p.note).find(Boolean) ?? ''
/** Asks first if it is early, or there is time missing. */
function start(parts: WeekPart[]) {
  chosen.value = parts
  note.value = before(parts)
  if (early.value || short.value) ask(parts)
  else void submit()
}
function finish() {
  chosen.value = props.week.parts
  void submit()
}
const said = computed(() => props.week.parts.every((p) => p.status !== 'open'))
</script>

<template>
  <div v-if="approves ? lines.length : week.nudged && (missing || said)" class="space-y-1.5 rounded-xl border bg-card px-4 py-2 text-sm">
    <template v-if="approves">
      <div v-for="p in lines" :key="p.first" class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
        <p class="flex min-w-0 items-start gap-2">
          <CircleCheckIcon v-if="p.status === 'approved'" class="mt-0.5 size-4 shrink-0" />
          <CornerUpLeftIcon v-else-if="p.status === 'returned'" class="mt-0.5 size-4 shrink-0 text-destructive" />
          <ClockIcon v-else class="mt-0.5 size-4 shrink-0 text-muted-foreground" />
          <span>
            <span v-if="!whole(p)" class="font-medium">{{ range(p) }}: </span>
            <template v-if="p.status === 'approved'">Approved{{ p.by ? ` by ${p.by}` : '' }}. <span class="text-muted-foreground">{{ p.closed ? 'Its month is closed.' : `You can still change it${p.approvers.length ? ', but it then needs approving again' : ''}.` }}</span></template>
            <template v-else-if="p.status === 'submitted'">{{ p.changed ? 'Changed since it was approved, so it needs approving again.' : 'Submitted.' }} <span v-if="p.approvers.length" class="text-muted-foreground">It is with {{ who(p) }}.</span></template>
            <template v-else-if="p.status === 'returned'"><span class="font-medium">{{ p.by || 'Somebody' }} sent this back:</span> {{ p.reason }}</template>
            <template v-else>Not submitted yet<template v-if="late && missing">, and {{ words(missing) }} short</template>.</template>
            <span v-if="p.note && (p.status === 'submitted' || p.status === 'returned')" class="block text-xs break-words text-muted-foreground">Your note: {{ p.note }}</span>
          </span>
        </p>
        <Button v-if="ready.some((r) => r.first === p.first)" size="sm" :variant="late || p.status === 'returned' ? 'default' : 'outline'" :aria-disabled="busy" @click="start(p.of)">
          {{ p.status === 'returned' ? 'Submit again' : whole(p) ? 'Submit week' : `Submit ${range(p)}` }}
        </Button>
        <Button v-if="p === lines.find((l) => ready.some((r) => r.first === l.first))" size="sm" variant="ghost" class="text-muted-foreground" @click="ask(p.of)">Submit with a note</Button>
      </div>
    </template>
    <div v-else class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
      <p class="text-muted-foreground">{{ said ? 'You said that this is all for the week.' : late ? `${words(missing)} short.` : `You get an email on Friday if this is short of ${clock(week.expectedMinutes!)}.` }}</p>
      <Button v-if="!said" size="sm" variant="outline" :aria-disabled="busy" @click="finish">That is all this week</Button>
    </div>
    <ErrorNote v-if="!asking" :message="error" />

    <AppDialog v-model:open="asking" :title="chosen.length ? `Submit ${range({ first: chosen[0]!.first, last: chosen.at(-1)!.last })}` : 'Submit your week'" :description="why">
      <form class="space-y-4" @submit.prevent="submit">
        <TextField v-model="note" label="Note, if you like" placeholder="On holiday from Wednesday" maxlength="500" autocomplete="off" />
        <ErrorNote :message="error" />
        <div class="flex justify-end gap-2">
          <Button type="button" variant="outline" @click="asking = false">Cancel</Button>
          <Button :aria-disabled="busy">Submit</Button>
        </div>
      </form>
    </AppDialog>
  </div>
</template>
