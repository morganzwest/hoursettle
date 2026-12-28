<script setup lang="ts">
import { nextTick, ref } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { api, keepFocus, useAction, useLoad } from '../api'
import { moment } from '../format'
import { timeZone } from '../time'
import type { CalendarInfo, Meetings } from '../types'
import ConfirmDialog from './ConfirmDialog.vue'
import ErrorNote from './ErrorNote.vue'
import TextField from './TextField.vue'

const { data: info, error: loadError, reload } = useLoad(() => api.get<CalendarInfo>('/calendar'))
// Reading it also finds out whether it still works.
const problem = ref('')
const check = async () => {
  problem.value = (await api.get<Meetings>(`/calendar/meetings?zone=${encodeURIComponent(timeZone())}`)).problem ?? ''
  await reload()
}
void check().catch(() => {})

const changing = ref(false)
const address = ref('')
const focusOn = async (what: 'input' | 'button') => {
  await nextTick()
  document.querySelector<HTMLElement>(`#calendar ${what}`)?.focus()
}
const change = (on: boolean) => {
  changing.value = on
  address.value = error.value = ''
  void focusOn(on ? 'input' : 'button')
}
const { busy, error, run } = useAction()
const save = () =>
  run(async () => {
    await api.put('/calendar', { address: address.value, zone: timeZone() })
    address.value = ''
    problem.value = ''
    changing.value = false
    await reload()
    void focusOn('button')
    toast.success('Calendar connected. Your meetings are on your week.')
  })

const removing = ref(false)
const remove = async () => {
  await api.delete('/calendar')
  problem.value = ''
  await reload()
  keepFocus()
}
</script>

<template>
  <Card id="calendar">
    <CardHeader>
      <CardTitle>Your calendar</CardTitle>
      <CardDescription>See your meetings on your week, and add them to your time in one click. Nobody else sees them, and Hoursettle does not keep them.</CardDescription>
      <CardAction v-if="info?.connected && !changing" class="flex gap-2">
        <Button variant="outline" size="sm" @click="change(true)">Change</Button>
        <Button variant="outline" size="sm" @click="removing = true">Remove</Button>
      </CardAction>
    </CardHeader>
    <CardContent class="space-y-4">
      <ErrorNote :message="loadError" />
      <template v-if="info?.connected">
        <p class="text-sm">Connected to <span class="font-medium break-words">{{ info.site }}</span>. <span v-if="info.readAt" class="text-muted-foreground">Last read {{ moment(info.readAt) }}.</span></p>
        <ErrorNote :message="problem" />
      </template>
      <form v-if="info && (!info.connected || changing)" class="space-y-4" @submit.prevent="save">
        <div class="grid gap-4 text-sm sm:grid-cols-2">
          <section>
            <h3 class="font-medium">Google Calendar</h3>
            <ol class="mt-1 list-decimal space-y-0.5 pl-4 text-muted-foreground">
              <li>On a computer, open Settings.</li>
              <li>Choose your calendar on the left.</li>
              <li>Under Integrate calendar, copy the <span class="text-foreground">Secret address in iCal format</span>.</li>
            </ol>
          </section>
          <section>
            <h3 class="font-medium">Outlook</h3>
            <ol class="mt-1 list-decimal space-y-0.5 pl-4 text-muted-foreground">
              <li>On the web, open Settings, then Calendar.</li>
              <li>Choose Shared calendars, and publish yours with all details.</li>
              <li>Copy the <span class="text-foreground">ICS</span> link.</li>
            </ol>
          </section>
        </div>
        <TextField v-model="address" label="Private address" type="password" placeholder="https://" hint="Anyone with this address can read your calendar, so treat it like a password. It is encrypted here and never shown again." autocomplete="off" spellcheck="false" maxlength="2000" required />
        <p class="text-xs text-muted-foreground">If you cannot find it, your company may have turned these addresses off.</p>
        <ErrorNote :message="error" />
        <div class="flex gap-2">
          <Button :aria-disabled="busy">{{ busy ? 'Reading it…' : 'Connect' }}</Button>
          <Button v-if="changing" type="button" variant="outline" @click="change(false)">Cancel</Button>
        </div>
      </form>
    </CardContent>
    <ConfirmDialog v-model:open="removing" title="Remove your calendar?" description="Its address is deleted. Time you added from it stays." confirm="Remove" destructive :action="remove" />
  </Card>
</template>
