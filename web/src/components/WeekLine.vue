<script setup lang="ts">
import { CircleCheckIcon, ClockIcon, CornerUpLeftIcon } from '@lucide/vue'
import { computed, ref } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { api, keepFocus, useAction } from '../api'
import { clock, listed, words } from '../format'
import { isPart, nearlyOver, range, submittable } from '../time'
import type { WeekPart, WeekView } from '../types'
import AppDialog from './AppDialog.vue'
import ErrorNote from './ErrorNote.vue'
import TextField from './TextField.vue'

// Where the week stands, in one line for each part of it.
const props = defineProps<{ week: WeekView }>()
const emit = defineEmits<{ changed: [] }>()

const missing = computed(() => Math.max(0, (props.week.expectedMinutes ?? 0) - props.week.minutes))
const late = computed(() => nearlyOver(props.week.parts[0]!.first))
const ready = computed(() => submittable(props.week))
/** Both parts of a week say the same thing once, if there is only one thing to say. */
const lines = computed(() => {
  const parts = props.week.parts.filter((p) => p.asked || p.status !== 'open')
  const same = parts.length === 2 && parts[0]!.status === parts[1]!.status && !parts[0]!.reason && !parts[1]!.reason && (parts[0]!.status !== 'open' || ready.value.length === 2)
  return same ? [{ ...parts[0]!, changed: parts.some((p) => p.changed), last: parts[1]!.last }] : parts
})
const whole = (p: WeekPart) => !isPart(p)
const who = computed(() => {
  const names = props.week.approvers
  return names.length > 3 ? `${names[0]} or a manager` : listed(names).replace(' and ', ' or ')
})

const asking = ref(false)
const note = ref('')
const { busy, error, run } = useAction()
const submit = () =>
  run(async () => {
    const parts = props.week.approval ? ready.value : props.week.parts
    await api.post('/week/submit', { weeks: parts.map((p) => p.first), note: note.value })
    asking.value = false
    note.value = ''
    toast.success(props.week.approval ? (props.week.approvers.length ? 'Submitted' : 'Approved') : 'Thanks. You will not get an email about this week.')
    emit('changed')
    keepFocus()
  })
/** Asks first if there is time missing. */
function start() {
  if (props.week.approval && missing.value && ready.value.length === props.week.parts.filter((p) => p.asked).length && late.value) {
    error.value = ''
    asking.value = true
  } else void submit()
}
const said = computed(() => props.week.parts.every((p) => p.status !== 'open'))
</script>

<template>
  <div v-if="week.approval ? lines.length : week.nudged && (missing || said)" class="space-y-1.5 rounded-xl border bg-card px-4 py-2 text-sm">
    <template v-if="week.approval">
      <div v-for="p in lines" :key="p.first" class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
        <p class="flex min-w-0 items-start gap-2">
          <CircleCheckIcon v-if="p.status === 'approved'" class="mt-0.5 size-4 shrink-0 text-under" />
          <CornerUpLeftIcon v-else-if="p.status === 'returned'" class="mt-0.5 size-4 shrink-0 text-destructive" />
          <ClockIcon v-else class="mt-0.5 size-4 shrink-0 text-muted-foreground" />
          <span>
            <span v-if="!whole(p)" class="font-medium">{{ range(p) }}: </span>
            <template v-if="p.status === 'approved'">Approved{{ p.by ? ` by ${p.by}` : '' }}. <span class="text-muted-foreground">You can still change it{{ week.approvers.length ? ', but it then needs approving again' : '' }}.</span></template>
            <template v-else-if="p.status === 'submitted'">{{ p.changed ? 'Changed since it was approved, so it needs approving again.' : 'Submitted.' }} <span v-if="who" class="text-muted-foreground">It is with {{ who }}.</span></template>
            <template v-else-if="p.status === 'returned'"><span class="font-medium">{{ p.by || 'Somebody' }} sent this back:</span> {{ p.reason }}</template>
            <template v-else>Not submitted yet<template v-if="late && missing">, and {{ words(missing) }} short</template>.</template>
          </span>
        </p>
        <Button v-if="p.asked && (ready.some((r) => r.first === p.first))" size="sm" :variant="late || p.status === 'returned' ? 'default' : 'outline'" :aria-disabled="busy" @click="start">
          {{ p.status === 'returned' ? 'Submit again' : whole(p) ? 'Submit week' : `Submit ${range(p)}` }}
        </Button>
        <Button v-if="p.asked && p === lines[0]" size="sm" variant="ghost" class="text-muted-foreground" @click="((error = ''), (asking = true))">Add a note</Button>
      </div>
    </template>
    <div v-else class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
      <p class="text-muted-foreground">{{ said ? 'You said that this is all for the week.' : late ? `${words(missing)} short.` : `You get an email on Friday if this is short of ${clock(week.expectedMinutes!)}.` }}</p>
      <Button v-if="!said" size="sm" variant="outline" :aria-disabled="busy" @click="submit">That is all this week</Button>
    </div>
    <ErrorNote v-if="!asking" :message="error" />

    <AppDialog v-model:open="asking" title="Submit your week" :description="missing && late ? `You have logged ${words(week.minutes)} of ${words(week.expectedMinutes!)}. You can submit it like this, and say why.` : 'Whoever approves it sees your note.'">
      <form class="space-y-4" @submit.prevent="submit">
        <TextField v-model="note" label="Note" placeholder="On holiday from Wednesday" maxlength="500" autocomplete="off" />
        <ErrorNote :message="error" />
        <div class="flex justify-end gap-2">
          <Button type="button" variant="outline" @click="asking = false">Cancel</Button>
          <Button :aria-disabled="busy">Submit</Button>
        </div>
      </form>
    </AppDialog>
  </div>
</template>
