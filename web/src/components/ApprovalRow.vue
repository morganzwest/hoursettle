<script setup lang="ts">
import { ChevronDownIcon } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { toast } from 'vue-sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { api, useAction } from '../api'
import { clock, dayNumber, moment, monthName, shortWeekday, words } from '../format'
import { range } from '../time'
import type { ApprovalDetail, ApprovalWeek } from '../types'
import AppDialog from './AppDialog.vue'
import ErrorNote from './ErrorNote.vue'
import TextField from './TextField.vue'

// One person's week, to approve or send back.
const props = defineProps<{ week: ApprovalWeek }>()
const emit = defineEmits<{ decided: [] }>()
const open = defineModel<boolean>('open', { default: false })

const { busy, error, run } = useAction()
const detail = ref<ApprovalDetail>()
/** What is on the screen, once it has been opened. */
const shown = computed(() => detail.value ?? props.week)
const load = () => run(async () => (detail.value = await api.get<ApprovalDetail>(`/approvals/week?user=${props.week.userId}&first=${props.week.first}`)))
watch(open, (now) => now && load(), { immediate: true })
watch(() => props.week.version, () => (open.value ? load() : (detail.value = undefined)))

const days = computed(() => {
  const time = [...(detail.value?.time ?? [])].sort((a, b) => a.workedOn.localeCompare(b.workedOn) || a.id - b.id)
  return time.map((e, i) => ({ ...e, day: time[i - 1]?.workedOn === e.workedOn ? '' : `${shortWeekday(e.workedOn)} ${dayNumber(e.workedOn)}` }))
})

const submitted = computed(() => shown.value.status === 'submitted')
const approved = computed(() => shown.value.status === 'approved')
const closed = computed(() => shown.value.billableMinutes > 0 && shown.value.lockedMinutes === shown.value.billableMinutes)
const canApprove = computed(() => submitted.value || (shown.value.over && !approved.value))
/** One approved by mistake can go back too, until its month is closed. */
const canReturn = computed(() => submitted.value || (approved.value && !closed.value))
const facts = computed(() => {
  const w = shown.value
  if (w.status === 'approved') return 'Approved'
  if (w.status === 'submitted') return w.submittedAt ? `Submitted ${moment(w.submittedAt)}` : 'Submitted'
  return w.status === 'returned' ? 'Sent back' : w.over ? 'Not submitted' : 'Not over yet, and not submitted'
})

const router = useRouter()
/** It may have changed, so show it as it is now, and still say what was wrong. */
async function refused(problem: string) {
  open.value = true
  await load()
  error.value = problem
}
async function approve() {
  if (busy.value) return
  const ok = await run(async () => {
    await api.post('/approvals/approve', { userId: props.week.userId, first: props.week.first, version: shown.value.version })
    toast.success(`Approved ${props.week.userName}, ${range(props.week)}`, {
      duration: 10_000,
      action: { label: 'Open', onClick: () => void router.push({ path: '/approvals', query: { person: props.week.userId, week: props.week.first } }) },
    })
  })
  if (ok) emit('decided')
  else await refused(error.value)
}

const returning = ref(false)
const reason = ref('')
const back = useAction()
const sendBack = async () => {
  const ok = await back.run(() => api.post('/approvals/return', { userId: props.week.userId, first: props.week.first, version: shown.value.version, reason: reason.value }))
  if (!ok && !reason.value.trim()) return
  if (!ok) {
    returning.value = false
    return refused(back.error.value)
  }
  returning.value = false
  reason.value = ''
  toast.success(`Sent back to ${props.week.userName}`)
  emit('decided')
}
const ask = () => {
  back.error.value = ''
  returning.value = true
}
</script>

<template>
  <li class="border-t py-2.5 first:border-0">
    <div class="grid items-center gap-x-4 gap-y-1 grid-cols-[minmax(0,1fr)_auto] sm:grid-cols-[minmax(0,1fr)_auto_auto]">
      <button type="button" class="flex min-w-0 items-start gap-2 rounded-md max-sm:col-span-full text-left outline-none focus-visible:ring-3 focus-visible:ring-ring/50" :aria-expanded="open" @click="open = !open">
        <ChevronDownIcon class="mt-0.5 size-4 shrink-0 text-muted-foreground transition-transform" :class="{ '-rotate-90': !open }" />
        <span class="min-w-0">
          <span class="font-medium">{{ week.userName }}</span>, {{ range(week) }}
          <Badge v-if="shown.changed" variant="outline" class="ml-1">Changed since approved</Badge>
          <Badge v-if="!week.active" variant="secondary" class="ml-1">Account off</Badge>
          <span class="block text-xs text-muted-foreground">{{ facts }}</span>
          <span v-if="shown.reason || shown.note" class="block text-xs break-words">{{ shown.status === 'returned' && shown.reason ? shown.reason : shown.note }}</span>
        </span>
      </button>
      <p class="text-sm whitespace-nowrap tabular-nums max-sm:pl-6"><span class="font-medium">{{ clock(shown.minutes) }}</span>{{ ' ' }}<span class="text-muted-foreground">{{ shown.expectedMinutes ? `of ${clock(shown.expectedMinutes)}` : 'logged' }}</span></p>
      <div v-if="canApprove || canReturn" class="flex flex-wrap justify-end gap-2 max-[22rem]:col-span-full sm:w-44">
        <Button v-if="canReturn" variant="outline" size="sm" :aria-disabled="busy" :aria-label="`Send back ${week.userName}, ${range(week)}`" @click="ask">Send back</Button>
        <Button v-if="canApprove" size="sm" :variant="submitted ? 'default' : 'outline'" :aria-disabled="busy" :aria-label="`Approve ${week.userName}, ${range(week)}`" @click="approve">Approve</Button>
      </div>
    </div>
    <ErrorNote class="mt-2" :message="error" />
    <div v-if="open && detail" class="mt-2 rounded-lg bg-muted/50 px-3 py-2 text-sm sm:ml-6">
      <p v-if="!days.length" class="text-muted-foreground">No time logged.</p>
      <ul v-else class="space-y-1.5">
        <li v-for="e in days" :key="e.id" class="grid grid-cols-[3.25rem_minmax(0,1fr)_auto] gap-x-2">
          <span class="text-muted-foreground">{{ e.day }}</span>
          <span class="min-w-0 break-words">
            {{ e.description }}
            <span class="block text-xs text-muted-foreground">{{ e.clientName ? `${e.clientName}: ` : '' }}{{ e.projectName }}{{ e.billable ? '' : ', not billable' }}{{ e.countsIn !== e.workedOn.slice(0, 7) ? `, counts in ${monthName(e.countsIn)}` : '' }}</span>
          </span>
          <span class="font-medium tabular-nums">{{ clock(e.minutes) }}</span>
        </li>
      </ul>
      <p v-if="detail.lockedMinutes" class="mt-2 text-xs text-muted-foreground">{{ words(detail.lockedMinutes) }} of this is in a month that is already closed.</p>
    </div>

    <AppDialog v-model:open="returning" :title="`Send back to ${week.userName}`" description="They see your reason on their week, and get it by email if email is set up.">
      <form class="space-y-4" @submit.prevent="sendBack">
        <TextField v-model="reason" label="What should they change?" placeholder="Tuesday looks short" maxlength="500" autocomplete="off" required />
        <ErrorNote :message="back.error.value" />
        <div class="flex justify-end gap-2">
          <Button type="button" variant="outline" @click="returning = false">Cancel</Button>
          <Button :aria-disabled="back.busy.value">Send back</Button>
        </div>
      </form>
    </AppDialog>
  </li>
</template>
