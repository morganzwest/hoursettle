<script setup lang="ts">
import { PlayIcon, SquareIcon, TriangleAlertIcon } from '@lucide/vue'
import { useEventListener, useIntervalFn } from '@vueuse/core'
import { computed, nextTick, reactive, ref, useTemplateRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { api, useAction, useLoad } from '../api'
import { clock, listed, monday, moment, parseTime, timeHint, today, words } from '../format'
import { features, loadTodo, timeLogged } from '../time'
import type { Project, Timer, WeekView } from '../types'
import AppCombobox from './AppCombobox.vue'
import ConfirmDialog from './ConfirmDialog.vue'
import ErrorNote from './ErrorNote.vue'
import FormField from './FormField.vue'
import TextField from './TextField.vue'

const router = useRouter()
const open = ref(false)
const now = ref(Date.now())
const loadedAt = ref(0)

const { data: timer, error: loadError, reload } = useLoad(async () => {
  const { timer } = await api.get<{ timer: Timer | null }>('/timer')
  loadedAt.value = now.value = Date.now()
  return timer
})
useIntervalFn(() => (now.value = Date.now()), 5000)
// It may have been started or stopped on another device.
useEventListener(document, 'visibilitychange', () => document.hidden || reload())
useEventListener(window, 'focus', () => void reload())

// The server says how long it has run, so a wrong clock here does not matter.
const seconds = computed(() => (timer.value ? timer.value.seconds + Math.max(0, now.value - loadedAt.value) / 1000 : 0))
const minutes = computed(() => Math.floor(seconds.value / 60))
const long = computed(() => seconds.value >= 10 * 3600)

const { data: projects, reload: loadProjects } = useLoad(async () => (timer.value || open.value ? await api.get<Project[]>('/projects') : null))
const project = computed(() => projects.value?.find((p) => p.id === form.projectId))
const options = computed(() =>
  (projects.value ?? []).filter((p) => p.active || p.id === form.projectId).map((p) => ({ value: p.id, label: p.name, hint: p.clientName || 'Internal' })),
)
const label = computed(() => (project.value ? project.value.clientName || project.value.name : form.description || 'Timer'))

const form = reactive({ projectId: 0, description: '', billable: true, time: '' })
const body = () => ({ projectId: form.projectId || null, description: form.description, billable: form.billable && (!project.value || !!project.value.agreementId) })
/** What the server has. Whatever differs from it was changed here, and is not saved yet. */
let kept = { projectId: 0, description: '', billable: true }
// The server leaves out spaces at the end, which is no reason to take one from somebody who is typing.
const retold = () => form.description.trim() !== kept.description
const unsaved = () => form.projectId !== kept.projectId || retold() || form.billable !== kept.billable
watch(timer, (t, before) => {
  if (t && !projects.value) void loadProjects()
  const next = { projectId: t?.projectId ?? 0, description: t?.description ?? '', billable: t?.billable ?? true }
  if (t?.id !== before?.id) Object.assign(form, next, { time: '' })
  else {
    // Changed on another device, perhaps. What they are typing here stays.
    if (form.projectId === kept.projectId) form.projectId = next.projectId
    if (!retold() && next.description !== kept.description) form.description = next.description
    if (form.billable === kept.billable) form.billable = next.billable
  }
  kept = next
})

const { busy, error, run } = useAction()
const start = () =>
  run(async () => {
    open.value = true
    await api.post('/timer', { on: today(), projectId: null, description: '', billable: true }).finally(reload)
    void checkWeek()
    await focusNext()
  })

// What it is for is kept as it is filled in, so closing this loses nothing.
let saving: ReturnType<typeof setTimeout> | undefined
async function keep() {
  clearTimeout(saving)
  if (!timer.value || !unsaved()) return
  await reload() // so that this does not undo a change from another device
  if (!timer.value || !unsaved()) return
  const sent = { projectId: form.projectId, description: form.description.trim(), billable: form.billable }
  // If it fails, stopping sends it again, and says what is wrong.
  await api.put('/timer', { id: timer.value.id, ...body() }).then(() => (kept = sent), () => {})
}
watch(() => [form.projectId, form.description, form.billable], () => {
  clearTimeout(saving)
  saving = setTimeout(keep, 600)
})

/** Whether the day it goes on is in a week that this would send back for approval. */
const reopens = ref(false)
async function checkWeek() {
  reopens.value = false
  if (!timer.value || !features.value.approval) return
  const day = timer.value.startedOn
  const week = await api.get<WeekView>(`/week?day=${day}`).catch(() => null)
  reopens.value = !!week?.parts.some((p) => p.first <= day && day <= p.last && p.status === 'approved' && p.approvers.length)
}
watch(open, (now) => {
  if (!now) return void keep()
  error.value = ''
  void checkWeek()
  void loadProjects()
})

const panel = useTemplateRef<HTMLFormElement>('panel')
/** Goes to the first thing that is not filled in, or else to the button that stops it. */
async function focusNext() {
  await nextTick()
  const next = !form.projectId ? '[role=combobox]' : !form.description.trim() ? '[data-field=description]' : long.value ? '[data-field=time]' : 'button[type=submit]'
  panel.value?.querySelector<HTMLElement>(next)?.focus()
}
const bar = useTemplateRef<HTMLElement>('bar')
/** Back to the timer's button, if what had the focus is gone. */
const keepPlace = () =>
  setTimeout(() => {
    if (!document.activeElement || document.activeElement === document.body) bar.value?.querySelector('button')?.focus()
  }, 300) // once a dialog has closed

const missing = computed(() => {
  const list = [!form.projectId && 'choose a project', !form.description.trim() && 'say what you were doing', long.value && !parseTime(form.time) && 'say how long you worked, like 1:30 or 45m'].filter((s) => s !== false)
  return list.length ? `To add this, ${listed(list)}.${long.value ? timeHint(form.time) : ''}` : ''
})
const pressed = ref(false)
watch(open, () => (pressed.value = false))
/** Stops at once if nothing is missing, and otherwise asks. */
async function quickStop() {
  if (busy.value) return
  await reload()
  if (!timer.value) return
  await checkWeek()
  if (!missing.value && !reopens.value && (await stop())) return
  const problem = missing.value ? '' : error.value
  open.value = true
  await nextTick()
  pressed.value = true
  error.value = problem
  void focusNext()
}
/** The button in the panel. */
function add() {
  pressed.value = true
  error.value = ''
  if (missing.value) void focusNext()
  else void stop()
}
async function stop() {
  const t = timer.value
  if (!t || busy.value) return false
  let length: number | undefined
  if (form.time || long.value) {
    length = parseTime(form.time) || undefined
    if (!length) return false // what is missing says so
  }
  clearTimeout(saving)
  await reload()
  if (timer.value?.id !== t.id) {
    error.value = 'That timer has already been stopped.'
    return false
  }
  let entry = 0
  const ok = await run(async () => {
    entry = (await api.post<{ id: number }>('/timer/stop', { id: t.id, ...body(), minutes: length })).id
  })
  if (!ok) {
    const problem = error.value
    await reload()
    error.value = problem
    return false
  }
  const added = length ?? Math.max(1, Math.round(seconds.value / 60))
  toast.success(`Added ${clock(added)} to ${project.value?.name ?? 'your time'}`, {
    duration: 10_000,
    action: { label: 'Change', onClick: () => void router.push({ path: '/week', query: { week: monday(t.startedOn), entry } }) },
  })
  open.value = false
  await reload()
  timeLogged.value++
  keepPlace()
  void loadTodo()
  return true
}

const discarding = ref(false)
/** The one that they were asked about. There may be another by now. */
let unwanted = 0
const discard = async () => {
  await api.delete(`/timer?id=${unwanted}`).finally(reload)
  open.value = false
}
const askToDiscard = () => {
  unwanted = timer.value!.id
  open.value = false
  discarding.value = true
}
watch(discarding, (now) => now || keepPlace())
</script>

<template>
  <div ref="bar" class="flex shrink-0" :data-running="timer ? '' : undefined">
    <Popover v-model:open="open">
      <template v-if="timer">
        <PopoverTrigger as-child>
          <Button variant="outline" class="rounded-r-none" :aria-label="`Timer, ${words(minutes)}, ${label}${long ? '. Still running?' : ''}`">
            <TriangleAlertIcon v-if="long" class="text-destructive" />
            <span v-else class="size-2 rounded-full bg-foreground motion-safe:animate-pulse max-[22rem]:hidden" aria-hidden="true" />
            <span class="max-w-32 truncate font-normal max-lg:hidden">{{ label }}</span>
            <span class="tabular-nums">{{ clock(minutes) }}</span>
            <span v-if="long" class="max-lg:hidden">Still running?</span>
          </Button>
        </PopoverTrigger>
        <Button variant="outline" size="icon" class="-ml-px rounded-l-none" aria-label="Stop the timer" title="Stop the timer" :aria-disabled="busy" @click="quickStop"><SquareIcon class="size-3 fill-current" /></Button>
      </template>
      <Button v-else-if="loadError" variant="outline" aria-label="The timer could not be loaded. Try again" :title="loadError" @click="reload()"><TriangleAlertIcon /><span class="max-md:hidden">Timer unavailable</span></Button>
      <PopoverTrigger v-else as-child>
        <Button variant="outline" aria-label="Start timer" title="Start timer" :aria-disabled="busy" @click.prevent="start"><PlayIcon /><span class="max-md:hidden">Start timer</span></Button>
      </PopoverTrigger>
      <PopoverContent align="end" :collision-padding="12" class="max-h-(--reka-popover-content-available-height) w-88 max-w-[calc(100vw-1.5rem)] overflow-y-auto" @open-auto-focus="(e) => { if (timer) { e.preventDefault(); void focusNext() } }">
        <form v-if="timer" ref="panel" class="space-y-3.5" @submit.prevent="add">
          <div class="flex items-baseline justify-between gap-3">
            <p class="text-xl font-semibold tabular-nums">{{ clock(minutes) }}</p>
            <p class="text-xs text-muted-foreground">Started {{ moment(timer.startedAt) }}</p>
          </div>
          <FormField v-slot="{ id }" label="Project">
            <AppCombobox :id="id" v-model="form.projectId" :options="options" placeholder="Choose a project" search="Search projects" :aria-invalid="pressed && !form.projectId" @update:model-value="form.billable = !!project?.agreementId" />
          </FormField>
          <TextField v-model="form.description" label="What you are doing" data-field="description" :aria-invalid="pressed && !form.description.trim()" maxlength="500" autocomplete="off" />
          <label class="flex items-center gap-2 text-sm" :class="{ 'text-muted-foreground': project && !project.agreementId }">
            <Checkbox v-model="form.billable" :disabled="!!project && !project.agreementId" />Billable
          </label>
          <TextField v-if="long" v-model="form.time" label="How long you worked" hint="It has been running for a long time, so check before you add it." placeholder="0:00" data-field="time" :aria-invalid="pressed && !parseTime(form.time)" autocomplete="off" />
          <p v-if="reopens" id="timer-reopens" class="text-xs text-muted-foreground">That week is approved. Adding this sends it back for approval.</p>
          <ErrorNote :message="error || (pressed ? missing : '')" />
          <div class="flex flex-wrap gap-2">
            <Button type="submit" size="sm" :aria-disabled="busy" :aria-describedby="reopens ? 'timer-reopens' : undefined">Stop and add</Button>
            <Button type="button" size="sm" variant="outline" @click="open = false">Keep running</Button>
            <Button type="button" size="sm" variant="ghost" class="ml-auto text-muted-foreground" @click="askToDiscard">Discard</Button>
          </div>
        </form>
        <ErrorNote v-else-if="error" :message="error" />
        <p v-else class="text-sm text-muted-foreground">Starting…</p>
      </PopoverContent>
    </Popover>
    <ConfirmDialog v-model:open="discarding" title="Discard this timer?" :description="`Its ${words(minutes)} will not be logged.`" confirm="Discard" destructive :action="discard" />
  </div>
</template>
