<script setup lang="ts">
import { CircleAlertIcon } from '@lucide/vue'
import { computed, nextTick, reactive, ref, useTemplateRef, watch } from 'vue'
import { toast } from 'vue-sonner'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { api, keepFocus, useAction, useLoad } from '../api'
import { listed, moment } from '../format'
import type { AccountingChoices, AccountingPanel, Provider } from '../types'
import AppCombobox from './AppCombobox.vue'
import AppSelect from './AppSelect.vue'
import ConfirmDialog from './ConfirmDialog.vue'
import CopyField from './CopyField.vue'
import ErrorNote from './ErrorNote.vue'
import FormField from './FormField.vue'
import SwitchField from './SwitchField.vue'
import TextField from './TextField.vue'

const names: Record<Provider, string> = { xero: 'Xero', quickbooks: 'QuickBooks' }
const chosen = ref<Provider | ''>('')
const app = reactive({ clientId: '', clientSecret: '', sandbox: false })
const settings = reactive({ account: '', taxes: {} as Record<string, string>, send: true })
const notice = ref('')

/** What the form was filled in from. Reloading for anything else leaves it as somebody has it. */
let filled = ''
const { data: panel, error: loadError, reload } = useLoad(async () => {
  const p = await api.get<AccountingPanel>('/accounting')
  if (p.notice) notice.value = p.notice // it is only told once
  const from = [p.provider, p.connected, p.signedOut, p.books].join('\n')
  if (from === filled) return p
  filled = from
  chosen.value = p.provider
  Object.assign(app, { clientId: p.clientId, clientSecret: '', sandbox: p.sandbox })
  // Sending is what somebody connects for, so it is on until they say not.
  Object.assign(settings, { account: p.account, taxes: Object.fromEntries(p.taxes.map((t) => [t.rateBasisPoints, t.code])), send: p.account ? p.send : true })
  return p
})
const name = computed(() => (chosen.value ? names[chosen.value] : ''))
/** The saved secret is only for the app it was entered for. */
const kept = computed(() => {
  const p = panel.value
  return !!p?.hasSecret && p.provider === chosen.value && p.clientId === app.clientId && p.sandbox === app.sandbox
})
const title = useTemplateRef<{ $el: HTMLElement }>('title')
const pick = (p: Provider) => {
  chosen.value = p
  void nextTick(() => title.value?.$el.focus()) // the button that was pressed has gone
  notice.value = ''
  const same = p === panel.value?.provider
  Object.assign(app, { clientId: same ? panel.value!.clientId : '', clientSecret: '', sandbox: same && panel.value!.sandbox })
}

const { busy, error, run } = useAction()
const connect = () =>
  run(async () => {
    notice.value = ''
    if (app.clientSecret || !kept.value) await api.put('/accounting/app', { provider: chosen.value, ...app })
    location.assign((await api.post<{ url: string }>('/accounting/connect')).url)
  })
const checking = useAction()
const check = async () => {
  if (await checking.run(() => api.post('/books/check'))) toast.success('Payments checked')
  await reload()
}
const leaving = ref(false)
const disconnect = async () => {
  await api.delete('/accounting/connection')
  toast.success(`Disconnected from ${name.value}`)
  await reload()
  keepFocus()
}

const choices = ref<AccountingChoices>()
const asking = useAction()
const ask = () =>
  asking.run(async () => {
    choices.value = await api.get('/accounting/choices')
    // If there is only one rate it can be, it is that.
    for (const t of panel.value!.taxes) {
      const fits = rates(t.rateBasisPoints)
      if (!settings.taxes[t.rateBasisPoints] && fits.length === 1) settings.taxes[t.rateBasisPoints] = fits[0]!.value
    }
  })
watch(() => !!panel.value?.connected && !panel.value.signedOut && !panel.value.off, (ready) => {
  choices.value = undefined
  if (ready) void ask()
}, { immediate: true })
const accounts = computed(() => (choices.value?.accounts ?? []).map((a) => ({ value: a.code, label: a.name })))
const percent = (basisPoints: number) => `${basisPoints / 100}%`
const rates = (basisPoints: number) => (choices.value?.taxes ?? []).filter((t) => t.rateBasisPoints === basisPoints).map((t) => ({ value: t.code, label: t.name }))
const saving = useAction()
const save = () =>
  saving.run(async () => {
    await api.put('/accounting/settings', settings)
    toast.success('Saved')
    filled = ''
    await reload()
  })
</script>

<template>
  <ErrorNote :message="loadError" />
  <template v-if="panel">
    <Alert v-if="panel.off" class="mb-3"><CircleAlertIcon /><AlertTitle>Connections are turned off on the server</AlertTitle><AlertDescription>Nothing is sent or read until <code>HOURSETTLE_CONNECTIONS</code> is on again.</AlertDescription></Alert>
    <Alert v-if="panel.noKey" class="mb-3"><CircleAlertIcon /><AlertTitle>This needs a secret key</AlertTitle><AlertDescription>Set <code>HOURSETTLE_SECRET_KEY</code> on the server and restart it. It encrypts what is saved here.</AlertDescription></Alert>
    <ErrorNote :message="notice" class="mb-3" />

    <div v-if="!chosen" class="grid gap-5 lg:grid-cols-2">
      <Card v-for="(label, p) in names" :key="p" boxed>
        <CardHeader>
          <CardTitle>{{ p === 'xero' ? 'Xero' : 'QuickBooks Online' }}</CardTitle>
          <CardDescription>{{ p === 'xero' ? 'Sends invoices when you issue them, and marks them as paid here when they are paid there.' : 'The same, for QuickBooks companies outside the United States.' }}</CardDescription>
        </CardHeader>
        <CardContent><Button variant="outline" :disabled="panel.noKey" @click="pick(p)">Set up {{ label }}</Button></CardContent>
      </Card>
    </div>

    <Card v-else-if="!panel.connected" class="max-w-2xl">
      <CardHeader><CardTitle ref="title" tabindex="-1" class="outline-none">Connect to {{ name }}</CardTitle></CardHeader>
      <CardContent>
        <form @submit.prevent="connect">
          <ol class="space-y-6">
            <li class="space-y-3">
              <div>
                <p class="font-medium">1. Make an app in {{ name }}</p>
                <p class="text-muted-foreground">
                  <template v-if="chosen === 'xero'">At <a href="https://developer.xero.com/app/manage" target="_blank" rel="noreferrer" class="underline underline-offset-4">developer.xero.com</a>, add a web app and paste in this redirect address.</template>
                  <template v-else>At <a href="https://developer.intuit.com" target="_blank" rel="noreferrer" class="underline underline-offset-4">developer.intuit.com</a>, add an app for accounting. Paste this redirect address into its production settings. Intuit asks some questions about the app before it gives you production keys.</template>
                </p>
              </div>
              <CopyField label="Redirect address" :value="panel.redirect" />
            </li>
            <li class="space-y-3">
              <div>
                <p class="font-medium">2. Enter its details</p>
                <p v-if="chosen === 'quickbooks'" class="text-muted-foreground">Use its production keys. The development keys only work with a sandbox.</p>
              </div>
              <div class="grid items-start gap-4 sm:grid-cols-2">
                <TextField v-model="app.clientId" label="Client ID" autocomplete="off" spellcheck="false" maxlength="200" required />
                <TextField v-model="app.clientSecret" label="Client secret" type="password" autocomplete="new-password" maxlength="500" :placeholder="kept ? 'Saved. Type to replace it' : ''" :required="!kept" />
              </div>
              <SwitchField v-if="chosen === 'quickbooks'" v-model="app.sandbox" label="These are for a sandbox" hint="A company for testing, from Intuit. It uses the development keys of the app." />
            </li>
            <li class="space-y-3">
              <div>
                <p class="font-medium">3. Connect</p>
                <p class="text-muted-foreground">You sign in to {{ name }} and choose whose accounts to use. Hoursettle can then {{ chosen === 'xero' ? 'see and add invoices and contacts, and read settings' : 'use the accounting part of that company' }}. {{ chosen === 'xero' ? '' : 'QuickBooks offers nothing narrower.' }}</p>
              </div>
              <ErrorNote :message="error" />
              <div class="flex flex-wrap gap-2">
                <Button :disabled="panel.noKey || panel.off" :aria-disabled="busy">Sign in to {{ name }}</Button>
                <Button type="button" variant="ghost" @click="pick(chosen === 'xero' ? 'quickbooks' : 'xero')">Use {{ chosen === 'xero' ? 'QuickBooks' : 'Xero' }} instead</Button>
              </div>
            </li>
          </ol>
        </form>
      </CardContent>
    </Card>

    <div v-else class="grid items-start gap-x-14 gap-y-10 lg:grid-cols-2">
      <Card>
        <CardHeader><CardTitle>{{ name }}</CardTitle></CardHeader>
        <CardContent class="space-y-3">
          <div>
            <p class="flex flex-wrap items-center gap-2"><span class="font-medium wrap-anywhere">{{ panel.books }}</span><Badge :variant="panel.signedOut ? 'destructive' : 'secondary'">{{ panel.signedOut ? 'Signed out' : 'Connected' }}</Badge><Badge v-if="panel.sandbox" variant="outline">Sandbox</Badge></p>
            <p class="text-muted-foreground">{{ panel.checkedAt ? `Payments were checked ${moment(panel.checkedAt)}.` : 'Payments have not been checked yet.' }} See <RouterLink to="/invoices" class="underline underline-offset-4">Invoices</RouterLink> for any that need you.</p>
          </div>
          <p v-if="panel.problem" role="status" class="text-destructive">{{ panel.problem }}{{ panel.signedOut ? ' Connect again to carry on. Nothing is lost meanwhile.' : ' Everything waits, and is tried again.' }}</p>
          <form v-if="panel.signedOut" class="space-y-3" @submit.prevent="connect">
            <TextField v-model="app.clientSecret" label="Client secret" type="password" autocomplete="new-password" maxlength="500" placeholder="Saved. Type to replace it" hint="Only if it has changed there." />
            <Button :disabled="panel.off" :aria-disabled="busy">Connect again</Button>
          </form>
          <ErrorNote :message="error || checking.error.value" />
          <div class="flex flex-wrap gap-2">
            <Button v-if="!panel.signedOut" variant="outline" :disabled="panel.off" :aria-disabled="checking.busy.value" @click="check">{{ checking.busy.value ? 'Checking' : 'Check for payments' }}</Button>
            <Button variant="outline" @click="leaving = true">Disconnect</Button>
          </div>
        </CardContent>
      </Card>

      <Card v-if="!panel.signedOut && !panel.off">
        <CardHeader><CardTitle>How invoices arrive</CardTitle><CardDescription v-if="!panel.account">Choose where sales go to start sending.</CardDescription></CardHeader>
        <CardContent>
          <div v-if="asking.error.value" class="space-y-3"><ErrorNote :message="asking.error.value" /><Button variant="outline" :aria-disabled="asking.busy.value" @click="ask">Try again</Button></div>
          <p v-else-if="!choices" role="status" class="text-muted-foreground">Asking {{ name }} what there is to choose from.</p>
          <form v-else class="space-y-4" @submit.prevent="save">
            <Alert v-if="choices.used.length">
              <CircleAlertIcon /><AlertTitle>Some of the next invoice numbers are taken</AlertTitle>
              <AlertDescription><p>{{ name }} already has {{ listed(choices.used) }}. Set a higher next number in <RouterLink to="/settings">Company</RouterLink> before issuing any more.</p></AlertDescription>
            </Alert>
            <FormField v-slot="{ id, hintId }" :label="chosen === 'xero' ? 'Account for sales' : 'Product or service'" :hint="chosen === 'xero' ? undefined : 'Every line of an invoice is sold as this.'">
              <AppCombobox :id="id" v-model="settings.account" :options="accounts" :aria-describedby="hintId" placeholder="Choose where sales go" />
            </FormField>
            <FormField v-for="t in panel.taxes" :key="t.rateBasisPoints" v-slot="{ id, hintId }" :label="`Tax rate for ${percent(t.rateBasisPoints)}`" :hint="rates(t.rateBasisPoints).length ? undefined : `There is no rate of ${percent(t.rateBasisPoints)} in ${name}. Add one there, then reload this page.`">
              <AppSelect :id="id" v-model="settings.taxes[t.rateBasisPoints]" :options="rates(t.rateBasisPoints)" :disabled="!rates(t.rateBasisPoints).length" :aria-describedby="hintId" />
            </FormField>
            <SwitchField v-model="settings.send" label="Send invoices when they are issued" :hint="panel.account ? 'If this is off, send them from each invoice.' : 'Ones that were issued before today are not sent. You can send those one at a time, from Invoices.'" />
            <ErrorNote :message="saving.error.value" />
            <Button :disabled="!settings.account" :aria-disabled="saving.busy.value">{{ panel.account ? 'Save changes' : 'Save and start' }}</Button>
          </form>
        </CardContent>
      </Card>
    </div>
  </template>
  <ConfirmDialog v-model:open="leaving" :title="`Disconnect from ${name}?`" :description="`Invoices already in ${name} stay there. Payments are no longer brought back, and voiding an invoice here will not void it there.`" confirm="Disconnect" destructive :action="disconnect" />
</template>
