<script setup lang="ts">
import { CircleAlertIcon } from '@lucide/vue'
import { computed, reactive, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api, keepFocus, useAction, useChoice, useLoad } from '../api'
import AppDialog from '../components/AppDialog.vue'
import AppSelect from '../components/AppSelect.vue'
import ErrorNote from '../components/ErrorNote.vue'
import FormField from '../components/FormField.vue'
import LeaveGuard from '../components/LeaveGuard.vue'
import PageHeader from '../components/PageHeader.vue'
import PageLoading from '../components/PageLoading.vue'
import SwitchField from '../components/SwitchField.vue'
import TextField from '../components/TextField.vue'
import { dayMonth, invoiceNumber, moment, weekday } from '../format'
import { session, user } from '../session'
import type { EmailPanel, EmailSettings, EmailState, SentEmail, SentPage } from '../types'

const form = reactive<EmailSettings & { days: (string | number)[] }>({
  enabled: false, host: '', port: 587, security: 'starttls', username: '', password: '', fromName: '', fromAddress: '', replyTo: '', copyTo: '',
  reminders: false, reminderDays: [], reminderNote: '', staffAlerts: true, clientAlerts: false, alertNote: '', days: ['', '', ''],
})
const body = (): EmailSettings => {
  const { days, password, ...rest } = form
  return { ...rest, port: Number(rest.port), reminderDays: days.map(Number).filter(Boolean), ...(password && { password }) }
}
const saved = ref('')
const { data: panel, error: loadError, reload } = useLoad(async () => {
  const p = await api.get<EmailPanel>('/email')
  const { hasPassword: _, blocked: _b, problem: _p, late: _l, next: _n, hidden: _h, ...settings } = p
  Object.assign(form, settings, { password: '', days: [0, 1, 2].map((i) => settings.reminderDays[i] ?? '') })
  saved.value = JSON.stringify(body())
  return p
})
const changed = computed(() => !!panel.value && JSON.stringify(body()) !== saved.value)
/** The saved password is only for the server it was entered for. */
const again = computed(() => !!panel.value?.hasPassword && (['host', 'port', 'security', 'username'] as const).some((k) => String(form[k]) !== String(panel.value![k])))

const usual = { starttls: 587, tls: 465, none: 25 }
const security = [
  { value: 'starttls' as const, label: 'STARTTLS', hint: 'Usually port 587.' },
  { value: 'tls' as const, label: 'TLS', hint: 'Usually port 465.' },
  { value: 'none' as const, label: 'None', hint: 'Only for a server on the same machine or private network.' },
]
watch(() => form.security, (now, before) => {
  if (Number(form.port) === usual[before]) form.port = usual[now]
})

const { busy, error, run } = useAction()
/** The button is at the top and the form is long, so an error may be out of sight. */
const attempt = async (action: () => Promise<unknown>) => {
  if (!busy.value && !(await run(action))) toast.error(error.value)
  keepFocus()
}
const save = () =>
  attempt(async () => {
    await api.put('/email', body())
    await Promise.all([reload(), list.reload()])
    Object.assign(session.value!, { email: panel.value!.enabled, reminders: panel.value!.enabled && panel.value!.reminders })
    tested.value = ''
    toast.success('Email settings saved')
  })
const test = useAction()
const tested = ref('')
const sendTest = async () => {
  tested.value = ''
  if (await test.run(() => api.post('/email/test', body()))) tested.value = `Sent to ${user.value!.email}. Check that it arrived.`
}

// An answer is only about the settings that were tried.
watch(() => JSON.stringify(body()), () => {
  tested.value = test.error.value = ''
})

const previewing = ref(false)
const previewOf = ref('')
const previews = ref<{ day?: number; subject: string; text: string }[]>([])
const preview = () =>
  attempt(async () => {
    const { reminderDays: days, reminderNote: note } = body()
    previews.value = await api.post('/email/reminders', { days, note })
    previewOf.value = 'reminders'
    previewing.value = true
  })
const previewAlerts = () =>
  attempt(async () => {
    previews.value = await api.post('/email/alerts', { note: form.alertNote })
    previewOf.value = 'alerts'
    previewing.value = true
  })

const status = ref<'' | EmailState>('')
const older = ref<SentEmail[]>([])
const more = ref(false)
const list = useChoice(() => status.value, (chosen) => api.get<SentPage>('/email/sent' + (chosen && `?status=${chosen}`)))
watch(list.data, (page) => {
  older.value = []
  more.value = page!.more
})
const emails = computed(() => [...(list.data.value?.emails ?? []), ...older.value])
const showMore = () =>
  run(async () => {
    const chosen = status.value
    const page = await api.get<SentPage>(`/email/sent?before=${emails.value.at(-1)!.id}${chosen && `&status=${chosen}`}`)
    if (chosen !== status.value) return
    older.value.push(...page.emails)
    more.value = page.more
  })
const kinds: Record<SentEmail['kind'], string> = {
  invite: 'Invite', reset: 'Password link', sso: 'Note about signing in', 'portal-invite': 'Portal invite', 'portal-reset': 'Portal password link', invoice: 'Invoice', reminder: 'Reminder', hours: 'Hours used', 'hours-client': 'Hours used, to the client', nudge: 'Missing time', 'week-returned': 'Week sent back',
  'extra-hours': 'Request for extra hours', 'extra-hours-answer': 'Answer about extra hours',
}
const what = (e: SentEmail) => kinds[e.kind] + (e.number ? (e.kind === 'reminder' ? ', invoice ' : ' ') + invoiceNumber(e.number) : '') + (e.copy ? ' (copy)' : '')
const states: Record<EmailState, string> = { waiting: 'Waiting', sent: 'Sent', failed: 'Failed', cancelled: 'Cancelled' }
const reason = (e: SentEmail) => (e.status === 'sent' || !e.problem ? '' : e.problem + (e.nextAt ? ` The next try is ${moment(e.nextAt)}.` : ''))
const capital = (s: string) => s[0]!.toUpperCase() + s.slice(1)
</script>

<template>
  <PageHeader title="Email" description="Sends invoices, invites and password links from your own address.">
    <Button v-if="panel" form="email" :disabled="!changed" :aria-disabled="busy">Save changes</Button>
  </PageHeader>
  <LeaveGuard :changed="changed" />
  <ErrorNote :message="loadError || error" class="mb-3" />
  <PageLoading v-if="!panel && !loadError" />
  <template v-if="panel">
    <Alert v-if="panel.blocked" class="mb-3"><CircleAlertIcon /><AlertTitle>{{ panel.enabled ? 'Email is stopped' : 'Email cannot be turned on yet' }}</AlertTitle><AlertDescription>{{ panel.blocked }}</AlertDescription></Alert>
    <Alert v-else-if="panel.problem" variant="destructive" class="mb-3"><CircleAlertIcon /><AlertTitle>Email is not getting through</AlertTitle><AlertDescription>{{ panel.problem }} Everything waits, for up to a day, and is tried again every few minutes.</AlertDescription></Alert>
    <form id="email" class="grid items-start gap-x-14 gap-y-10 lg:grid-cols-2" @submit.prevent="save">
      <Card>
        <CardHeader><CardTitle>Mail server</CardTitle><CardDescription>Your own, or the one your email provider gives you for SMTP.</CardDescription></CardHeader>
        <CardContent class="space-y-4">
          <SwitchField v-model="form.enabled" label="Send email" hint="Saving checks that the server can be used." :disabled="!!panel.blocked && !form.enabled" />
          <div class="grid items-start gap-4 sm:grid-cols-[1fr_9rem_5.5rem]">
            <TextField v-model="form.host" label="Server" placeholder="smtp.example.com" spellcheck="false" autocomplete="off" :required="form.enabled" />
            <FormField v-slot="{ id }" label="Encryption"><AppSelect :id="id" v-model="form.security" :options="security" /></FormField>
            <TextField v-model="form.port" label="Port" type="number" min="1" max="65535" required />
          </div>
          <div class="grid items-start gap-4 sm:grid-cols-2">
            <TextField v-model="form.username" label="Username" hint="Leave empty if it needs no sign-in." autocomplete="off" spellcheck="false" />
            <TextField v-model="form.password" label="Password" type="password" autocomplete="new-password" :placeholder="panel.hasPassword && !again ? 'Saved. Type to replace it' : ''" :hint="again && form.username ? 'Enter it again. The saved one is for the old server.' : undefined" :disabled="!form.username" />
          </div>
          <div class="grid items-start gap-4 sm:grid-cols-2">
            <TextField v-model="form.fromName" label="From name" maxlength="100" :required="form.enabled" />
            <TextField v-model="form.fromAddress" label="From address" type="email" :required="form.enabled" hint="Mail that bounces goes back here." />
            <TextField v-model="form.replyTo" label="Replies go to" type="email" hint="Leave empty to use the from address." />
            <TextField v-model="form.copyTo" label="Send a copy to" type="email" hint="Of every invoice and reminder. Optional." />
          </div>
          <div class="flex flex-wrap items-center gap-x-3 gap-y-2">
            <Button type="button" variant="outline" :aria-disabled="test.busy.value" :disabled="!!panel.blocked || !form.host || !form.fromAddress" @click="sendTest">{{ test.busy.value ? 'Sending' : 'Send a test' }}</Button>
            <p role="status" class="min-w-0 flex-1" :class="test.error.value ? 'text-destructive' : 'text-muted-foreground'">{{ test.error.value || tested }}</p>
          </div>
        </CardContent>
      </Card>

      <div v-if="form.enabled" class="space-y-10">
        <Card>
          <CardHeader><CardTitle>Hours alerts</CardTitle><CardDescription>When 75%, 90% and 100% of an agreement's hours are used. Each is sent once in a period.</CardDescription></CardHeader>
          <CardContent class="space-y-4">
            <SwitchField v-model="form.staffAlerts" label="Tell your team" hint="Whoever looks after the client, or managers if nobody does." />
            <SwitchField v-model="form.clientAlerts" label="Tell clients" hint="Their contact, after one whole working day. You can stop each one first, or pause them for a client." />
            <template v-if="form.clientAlerts">
              <p v-if="panel.hidden" class="text-muted-foreground">
                {{ panel.hidden === 1 ? 'One client is' : `${panel.hidden} clients are` }} not told, because their portal does not show hours left in open months.
                <RouterLink to="/client-portal" class="underline underline-offset-4">Portal settings</RouterLink>
              </p>
              <TextField v-model="form.alertNote" label="Add to every client's email" hint="Such as how to agree more hours. Optional." multiline maxlength="1000" />
              <Button type="button" variant="outline" size="sm" :aria-disabled="busy" @click="previewAlerts">See what they say</Button>
            </template>
          </CardContent>
        </Card>
        <Card>
          <CardHeader><CardTitle>Late payment reminders</CardTitle><CardDescription>Sent to clients on weekdays from 9 am to 6 pm, with the invoice attached.</CardDescription></CardHeader>
          <CardContent class="space-y-4">
            <SwitchField v-model="form.reminders" label="Send reminders" hint="You can pause them for any client, or stop them for one invoice." />
            <template v-if="form.reminders">
              <fieldset>
                <legend class="mb-1.5 font-medium">Days after the due date</legend>
                <div class="flex gap-2">
                  <Input v-for="(name, i) in ['First', 'Second', 'Third']" :key="name" v-model="form.days[i]" type="number" min="1" max="180" class="w-20" :aria-label="`${name} reminder, days after the due date`" />
                </div>
                <p class="mt-1.5 text-xs text-muted-foreground">Leave one empty to send fewer. A reminder due at a weekend goes on Monday.</p>
              </fieldset>
              <TextField v-model="form.reminderNote" label="Add to every reminder" hint="Such as how to pay. Optional." multiline maxlength="1000" />
              <Button type="button" variant="outline" size="sm" :aria-disabled="busy" @click="preview">See what they say</Button>
            </template>
            <p v-if="panel.enabled && !panel.blocked && panel.reminders && !changed" class="text-muted-foreground">
              {{ panel.late === 0 ? 'No invoice is late.' : panel.late === 1 ? 'One invoice is late.' : `${panel.late} invoices are late.` }}
              {{ panel.next ? `The next reminder goes on ${weekday(panel.next)} ${dayMonth(panel.next)}.` : 'No reminder is due.' }}
            </p>
          </CardContent>
        </Card>
      </div>
    </form>

    <Card v-if="panel.enabled || list.data.value?.all" class="mt-10 border-t pt-8">
      <CardHeader><CardTitle>Recent email</CardTitle><CardDescription>The last 90 days.</CardDescription></CardHeader>
      <CardContent>
        <ErrorNote :message="list.error.value" />
        <Tabs v-if="list.data.value" v-model="status" class="mb-3 max-w-full overflow-x-auto">
          <TabsList>
            <TabsTrigger value="">All {{ list.data.value.all }}</TabsTrigger>
            <TabsTrigger value="waiting">Waiting {{ list.data.value.waiting }}</TabsTrigger>
            <TabsTrigger value="failed">Failed {{ list.data.value.failed }}</TabsTrigger>
          </TabsList>
        </Tabs>
        <div v-if="!(list.old.value && list.error.value)" class="transition-opacity" :class="{ 'opacity-50': list.old.value }" :aria-busy="list.old.value">
        <Table v-if="emails.length">
          <TableHeader><TableRow><TableHead>What</TableHead><TableHead class="max-sm:hidden">To</TableHead><TableHead class="max-md:hidden">When</TableHead><TableHead>Status</TableHead></TableRow></TableHeader>
          <TableBody>
            <TableRow v-for="e in emails" :key="e.id">
              <TableCell class="align-top whitespace-normal">
                <RouterLink v-if="e.invoiceId" :to="`/invoices/${e.invoiceId}`" class="font-medium hover:underline">{{ what(e) }}</RouterLink><span v-else class="font-medium">{{ what(e) }}</span>
                <p v-if="e.clientName" class="text-xs text-muted-foreground">{{ e.clientName }}{{ e.agreementName ? `, ${e.agreementName}` : '' }}</p>
                <p class="text-xs wrap-anywhere text-muted-foreground sm:hidden">{{ e.to }}</p>
                <p class="text-xs text-muted-foreground md:hidden">{{ capital(moment(e.sentAt ?? e.at)) }}</p>
                <p v-if="reason(e)" class="text-xs text-muted-foreground sm:hidden">{{ reason(e) }}</p>
              </TableCell>
              <TableCell class="align-top wrap-anywhere whitespace-normal max-sm:hidden">{{ e.to }}</TableCell>
              <TableCell class="align-top text-muted-foreground max-md:hidden">{{ capital(moment(e.sentAt ?? e.at)) }}</TableCell>
              <TableCell class="align-top whitespace-normal">
                <Badge :variant="e.status === 'failed' ? 'destructive' : e.status === 'sent' ? 'secondary' : 'outline'">{{ states[e.status] }}</Badge>
                <p v-if="reason(e)" class="mt-0.5 text-xs text-muted-foreground max-sm:hidden">{{ reason(e) }}</p>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
        <p v-else class="text-muted-foreground">{{ status ? 'None.' : 'Nothing yet.' }}</p>
        <Button v-if="more" variant="ghost" class="w-full" :disabled="busy || list.old.value" @click="showMore">Show earlier</Button>
        </div>
      </CardContent>
    </Card>
  </template>

  <AppDialog v-model:open="previewing" :title="previewOf === 'alerts' ? 'What clients are told' : 'What the reminders say'" :description="previewOf === 'alerts' ? 'With hours that are made up.' : 'With an invoice that is made up.'" wide>
    <section v-for="p in previews" :key="p.subject" class="rounded-lg border p-3">
      <p class="mb-2 text-xs text-muted-foreground"><template v-if="p.day">{{ p.day }} {{ p.day === 1 ? 'day' : 'days' }} late. </template>Subject: {{ p.subject }}</p>
      <p class="whitespace-pre-line">{{ p.text }}</p>
    </section>
  </AppDialog>
</template>
