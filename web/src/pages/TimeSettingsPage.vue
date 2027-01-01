<script setup lang="ts">
import { XIcon } from '@lucide/vue'
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { api, keepFocus, useAction, useLoad } from '../api'
import AppCombobox from '../components/AppCombobox.vue'
import AppSelect from '../components/AppSelect.vue'
import DatePicker from '../components/DatePicker.vue'
import ErrorNote from '../components/ErrorNote.vue'
import FormField from '../components/FormField.vue'
import LeaveGuard from '../components/LeaveGuard.vue'
import PageHeader from '../components/PageHeader.vue'
import PageLoading from '../components/PageLoading.vue'
import SwitchField from '../components/SwitchField.vue'
import TextField from '../components/TextField.vue'
import { clock, dayMonth, monday, parseTime, timeHint } from '../format'
import { loadTodo, reloadFeatures } from '../time'
import type { People, TimePanel, TimeSettings } from '../types'

const form = reactive({
  approval: 'off' as TimeSettings['approval'], approvalFrom: '', hours: '', nudges: false, skipNext: false, timers: false, calendars: false,
  people: [] as { userId: number; hours: string }[],
})
const saved = ref('')
const { data: panel, error: loadError, reload } = useLoad(async () => {
  const p = await api.get<TimePanel>('/time-settings')
  const { approval, approvalFrom, nudges, timers, calendars } = p
  Object.assign(form, {
    approval, approvalFrom, nudges, skipNext: !!p.skip, timers, calendars, hours: p.weekMinutes ? clock(p.weekMinutes) : '',
    people: p.people.map((e) => ({ userId: e.userId, hours: clock(e.weekMinutes) })),
  })
  saved.value = JSON.stringify(form)
  return p
})
const changed = computed(() => !!panel.value && JSON.stringify(form) !== saved.value)

const { data: users } = useLoad(async () => (await api.get<People>('/people')).users)
const nameOf = (id: number) => users.value?.find((u) => u.id === id)?.name ?? ''
const others = computed(() => (users.value ?? []).filter((u) => u.active && !form.people.some((p) => p.userId === u.id)).map((u) => ({ value: u.id, label: u.name })))
const hoursOf = (id: number) => document.getElementById(`hours-${id}`)
async function add(id?: number) {
  if (!id) return
  form.people.push({ userId: id, hours: form.hours || '0:00' })
  await nextTick()
  setTimeout(() => hoursOf(id)?.focus()) // once the list has closed
}
async function drop(i: number) {
  form.people.splice(i, 1)
  await nextTick()
  const next = form.people[Math.min(i, form.people.length - 1)]
  if (next) hoursOf(next.userId)?.focus()
  else keepFocus()
}

const approvals = [
  { value: 'off' as const, label: 'Nobody approves time' },
  { value: 'warn' as const, label: 'Warn about weeks that are not approved', hint: 'The month can still be closed.' },
  { value: 'block' as const, label: 'Do not close it until they are approved' },
]
const expects = computed(() => !!parseTime(form.hours) || form.people.some((p) => !!parseTime(p.hours)))

const { busy, error, run } = useAction()
const wrong = (hours: string) => !!hours.trim() && parseTime(hours) === null
const hoursError = ref('')
watch(form, () => wrong(form.hours) || form.people.some((p) => wrong(p.hours)) || (hoursError.value = ''))
const save = async () => {
  if (busy.value) return
  const weekMinutes = form.hours.trim() ? parseTime(form.hours) : null
  const people = form.people.map((p) => ({ userId: p.userId, weekMinutes: p.hours.trim() ? parseTime(p.hours) : 0 }))
  if ((form.hours.trim() && weekMinutes === null) || people.some((p) => p.weekMinutes === null)) {
    hoursError.value = 'Enter hours like 37:30, 37.5 or 40.' + timeHint([form.hours, ...form.people.map((p) => p.hours)].find(wrong) ?? '')
    await nextTick()
    document.querySelector<HTMLElement>('#time-settings [aria-invalid=true]')?.focus()
    document.getElementById('hours-error')?.scrollIntoView({ block: 'nearest' })
    return
  }
  hoursError.value = ''
  const ok = await run(async () => {
    const { approval, approvalFrom, nudges, skipNext, timers, calendars } = form
    await api.put('/time-settings', { approval, approvalFrom, nudges, skip: skipNext ? panel.value!.nextNudge : null, timers, calendars, weekMinutes: weekMinutes || null, people })
    await Promise.all([reload(), reloadFeatures()])
    void loadTodo()
    toast.success('Time settings saved')
  })
  if (!ok) window.scrollTo({ top: 0 }) // where it says why
  keepFocus()
}
/** Ties a field to what is wrong with it. */
const refused = (hours: string) => (hoursError.value && wrong(hours) ? { 'aria-invalid': true, 'aria-describedby': 'hours-error' } : {})
</script>

<template>
  <PageHeader title="Time settings" description="Get time logged and checked before it is billed. Turn on what suits your company.">
    <Button v-if="panel" form="time-settings" :disabled="!changed" :aria-disabled="busy">Save changes</Button>
  </PageHeader>
  <LeaveGuard :changed="changed" />
  <ErrorNote :message="loadError || error" class="mb-3" />
  <PageLoading v-if="!panel && !loadError" />
  <form v-if="panel" id="time-settings" class="grid items-start gap-x-14 gap-y-10 *:min-w-0 lg:grid-cols-2" @submit.prevent="save">
    <div class="space-y-10">
      <Card>
        <CardHeader><CardTitle>Weekly approval</CardTitle><CardDescription>People submit each week, and somebody checks it. Managers approve anybody’s, and team leads approve the people on their team.</CardDescription></CardHeader>
        <CardContent class="space-y-4">
          <FormField v-slot="{ id }" label="Before a month is closed"><AppSelect :id="id" v-model="form.approval" :options="approvals" /></FormField>
          <FormField v-if="form.approval !== 'off'" v-slot="{ id, hintId }" label="First week" hint="It starts on a Monday. Earlier weeks need no approval, unless their time changes.">
            <DatePicker :id="id" :aria-describedby="hintId" :model-value="form.approvalFrom" @update:model-value="form.approvalFrom = monday($event)" />
          </FormField>
        </CardContent>
      </Card>
      <Card>
        <CardHeader><CardTitle>Faster ways to log time</CardTitle></CardHeader>
        <CardContent class="space-y-4">
          <SwitchField v-model="form.timers" label="Live timer" hint="A button at the top of every page. Stopping it makes a normal time entry." />
          <SwitchField v-model="form.calendars" label="Calendar suggestions" hint="People can connect their own Google or Outlook calendar, and add meetings to their time in one click. Only they see them." :disabled="!!panel.calendarsBlocked && !form.calendars" />
          <p v-if="panel.calendars && !form.calendars" class="text-xs text-muted-foreground">Saving this deletes the calendar addresses that people have connected.</p>
          <p v-if="panel.calendarsBlocked" class="text-xs text-muted-foreground">{{ panel.calendarsBlocked }}</p>
        </CardContent>
      </Card>
    </div>

    <Card>
      <CardHeader><CardTitle>Expected hours</CardTitle><CardDescription>For everybody who is on an active project.</CardDescription></CardHeader>
      <CardContent class="space-y-4">
        <TextField v-model="form.hours" label="Hours a week" placeholder="37:30" hint="Leave this empty to expect none." class="max-w-32" autocomplete="off" v-bind="refused(form.hours)" />
        <ErrorNote v-if="wrong(form.hours)" id="hours-error" :message="hoursError" />
        <fieldset class="space-y-2">
          <legend class="mb-1.5 text-sm font-medium">People with different hours</legend>
          <div v-for="(p, i) in form.people" :key="p.userId" class="flex items-center gap-2 text-sm">
            <span class="min-w-0 flex-1 truncate">{{ nameOf(p.userId) }}</span>
            <Input :id="`hours-${p.userId}`" v-model="p.hours" class="w-24" v-bind="refused(p.hours)" :aria-label="`Hours a week for ${nameOf(p.userId)}`" autocomplete="off" />
            <Button type="button" variant="ghost" size="icon" :aria-label="`Remove ${nameOf(p.userId)}`" @click="drop(i)"><XIcon /></Button>
          </div>
          <ErrorNote v-if="!wrong(form.hours)" id="hours-error" :message="hoursError" />
          <AppCombobox v-if="others.length" :key="form.people.length" :options="others" placeholder="Add a person" search="Search people" aria-label="Add a person" @update:model-value="add" />
          <p v-if="form.people.length" class="text-xs text-muted-foreground">0 expects nothing from them.</p>
        </fieldset>
        <SwitchField v-model="form.nudges" label="Email about missing time" hint="One email on Friday at 4 pm, to anybody below their hours who has not submitted the week." />
        <template v-if="form.nudges">
          <p v-if="!panel.emailOn" class="text-xs text-muted-foreground">It needs email, which is not on. <RouterLink to="/email" class="underline underline-offset-4">Set up email</RouterLink></p>
          <p v-else-if="!expects" class="text-xs text-muted-foreground">Nobody gets one until you enter some hours.</p>
          <label v-else class="flex items-center gap-2 text-sm"><Checkbox v-model="form.skipNext" />Skip Friday {{ dayMonth(panel.nextNudge) }}, such as for a bank holiday</label>
        </template>
      </CardContent>
    </Card>
  </form>
</template>
