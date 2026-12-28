<script setup lang="ts">
import { CircleAlertIcon } from '@lucide/vue'
import { computed, reactive, ref } from 'vue'
import { toast } from 'vue-sonner'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { api, keepFocus, useAction, useLoad, useWatching } from '../api'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import CopyField from '../components/CopyField.vue'
import ErrorNote from '../components/ErrorNote.vue'
import LeaveGuard from '../components/LeaveGuard.vue'
import PageHeader from '../components/PageHeader.vue'
import PageLoading from '../components/PageLoading.vue'
import SwitchField from '../components/SwitchField.vue'
import TextField from '../components/TextField.vue'
import { moment } from '../format'
import type { StripePanel } from '../types'

const form = reactive({ enabled: false, key: '', webhookSecret: '' })
const loading = useLoad(() => api.get<StripePanel>('/online-payment'))
const { data: panel, error: loadError, reload } = loading
// Saving makes Stripe send a message. It is usually here within seconds.
const watchAgain = useWatching(loading, (p) => p.enabled && !p.heardAt)
const fill = () => Object.assign(form, { enabled: panel.value!.enabled, key: '', webhookSecret: '' })
void reload().then(() => panel.value && fill())

const changed = computed(() => !!panel.value && (form.enabled !== panel.value.enabled || !!form.key || !!form.webhookSecret))
/** Saving tries the key, so it can also be used to see whether something is mended. */
const again = computed(() => !changed.value && !!panel.value?.enabled && !!panel.value.problem)
const { busy, error, run } = useAction()
const save = async () => {
  if (busy.value) return
  const checked = again.value
  const saved = await run(async () => {
    await api.put('/online-payment', form)
    watchAgain()
    await reload()
    fill()
  })
  // The button is at the top, so an error there may be out of sight.
  if (saved) toast.success(checked ? 'The key works' : 'Online payment settings saved')
  else toast.error(error.value)
  keepFocus()
}
const removing = ref(false)
const remove = async () => {
  await api.put('/online-payment', { enabled: false, key: '', webhookSecret: '', remove: true })
  await reload()
  fill()
  keepFocus()
}
const status = computed(() => {
  const p = panel.value!
  if (!p.enabled) return p.unfinished && !p.problem && !p.blocked ? `${p.unfinished === 1 ? 'One payment is' : `${p.unfinished} payments are`} not finished. ${p.unfinished === 1 ? 'It is' : 'They are'} still followed to the end.` : ''
  if (!p.heardAt) return 'Nothing has come from Stripe yet. A message should arrive within a minute of saving. If it does not, check the address and the signing secret of the webhook.'
  return `Stripe last sent a message ${moment(p.heardAt)}.`
})
</script>

<template>
  <PageHeader title="Online payment" description="Lets clients pay an invoice from the portal, through your own Stripe account.">
    <Button v-if="panel" form="payment" :disabled="!(changed || again)" :aria-disabled="busy">{{ again ? 'Check again' : 'Save changes' }}</Button>
  </PageHeader>
  <LeaveGuard :changed="changed" />
  <ErrorNote :message="loadError || (error === panel?.problem ? '' : error)" class="mb-3" />
  <PageLoading v-if="!panel && !loadError" />
  <template v-if="panel">
    <Alert v-if="panel.blocked" class="mb-3"><CircleAlertIcon /><AlertTitle>{{ panel.enabled ? 'Online payment is stopped' : 'Online payment cannot be turned on yet' }}</AlertTitle><AlertDescription>{{ panel.blocked }}</AlertDescription></Alert>
    <Alert v-else-if="panel.enabled && panel.problem" variant="destructive" class="mb-3"><CircleAlertIcon /><AlertTitle>Clients cannot pay at the moment</AlertTitle><AlertDescription>{{ panel.problem }}</AlertDescription></Alert>
    <Alert v-else-if="panel.enabled && panel.live && (panel.portalOff || panel.invoicesHidden)" class="mb-3">
      <CircleAlertIcon /><AlertTitle>{{ panel.portalOff ? 'Clients cannot see their invoices' : 'Most clients cannot see their invoices' }}</AlertTitle>
      <AlertDescription>{{ panel.portalOff ? 'They pay in the client portal, which is off.' : 'They pay in the client portal, which does not show invoices unless a client has settings of its own.' }} <RouterLink to="/client-portal">Open portal settings</RouterLink></AlertDescription>
    </Alert>
    <Alert v-else-if="!panel.enabled && panel.problem && panel.unfinished" class="mb-3"><CircleAlertIcon /><AlertTitle>Payments made before cannot be followed</AlertTitle><AlertDescription>{{ panel.problem }} {{ panel.unfinished === 1 ? 'One payment is' : `${panel.unfinished} payments are` }} not finished. If that lasts, {{ panel.unfinished === 1 ? 'it is' : 'they are' }} listed under <RouterLink to="/invoices">Invoices</RouterLink>, where a manager can say what became of {{ panel.unfinished === 1 ? 'it' : 'them' }}. The keys can be removed after that.</AlertDescription></Alert>
    <Alert v-if="panel.enabled && panel.missed" class="mb-3"><CircleAlertIcon /><AlertTitle>Stripe has stopped sending messages</AlertTitle><AlertDescription>Something was paid since the last one, and none came about it. Check the address and the signing secret of the webhook in Stripe. Until then, a payment that fails after some days is only noticed after two weeks.</AlertDescription></Alert>
    <div class="grid items-start gap-x-14 gap-y-10 lg:grid-cols-2">
      <Card>
        <CardHeader><CardTitle>Stripe</CardTitle><CardDescription>Card details go to Stripe and never reach Hoursettle.</CardDescription></CardHeader>
        <CardContent>
          <form id="payment" class="space-y-4" @submit.prevent="save">
            <SwitchField v-model="form.enabled" label="Take payments online" hint="Saving checks that the key works." :disabled="!!panel.blocked && !form.enabled" />
            <TextField v-model="form.key" label="Key" type="password" autocomplete="off" spellcheck="false" :placeholder="panel.hasKey ? `Saved, ending ${panel.keyHint}. Type to replace it` : ''" hint="A restricted key is safest. It starts with rk_live_." :required="form.enabled && !panel.hasKey" />
            <TextField v-model="form.webhookSecret" label="Webhook signing secret" type="password" autocomplete="off" spellcheck="false" :placeholder="panel.hasSecret ? 'Saved. Type to replace it' : ''" hint="It starts with whsec_." :required="form.enabled && !panel.hasSecret" />
            <p v-if="panel.enabled && !panel.live" class="rounded-xl bg-muted/70 px-4 py-3"><span class="font-medium">Test mode.</span> This key only tries the connection. Clients see nothing until you use a live one.</p>
            <p v-if="status" role="status" class="text-muted-foreground">{{ status }}</p>
            <Button v-if="!panel.enabled && (panel.hasKey || panel.hasSecret) && !panel.unfinished" type="button" variant="outline" size="sm" @click="removing = true">Remove the keys</Button>
          </form>
        </CardContent>
      </Card>
      <Card>
        <CardHeader><CardTitle>How to set it up</CardTitle><CardDescription>It takes a few minutes. You need to be able to change settings in Stripe.</CardDescription></CardHeader>
        <CardContent>
          <ol class="space-y-4">
            <li>
              <h2 class="font-medium">1. Make a key</h2>
              <p class="text-muted-foreground">In Stripe, find API keys and create a restricted key. Give it Write for Checkout Sessions and nothing else. Stripe shows it only once, so keep it somewhere safe until it is saved here.</p>
            </li>
            <li class="space-y-2">
              <div>
                <h2 class="font-medium">2. Add a webhook</h2>
                <p class="text-muted-foreground">Find Webhooks in Stripe and add an endpoint with this address, so that Stripe can say when an invoice is paid.</p>
              </div>
              <CopyField label="Address" :value="panel.webhook" />
              <div>
                <p class="text-muted-foreground">Choose these events:</p>
                <ul class="font-mono text-xs"><li v-for="e in panel.events" :key="e" class="wrap-anywhere">{{ e }}</li></ul>
              </div>
            </li>
            <li>
              <h2 class="font-medium">3. Paste both here</h2>
              <p class="text-muted-foreground">Paste the key and the webhook's signing secret, turn it on and save. You choose the ways to pay in Stripe. Refunds are made there too.</p>
            </li>
          </ol>
        </CardContent>
      </Card>
    </div>
    <ConfirmDialog v-model:open="removing" title="Remove the Stripe keys?" description="To take payments online again, you need to paste them again. Delete the key and the webhook in Stripe as well, if nothing else uses them." confirm="Remove keys" :action="remove" />
  </template>
</template>
