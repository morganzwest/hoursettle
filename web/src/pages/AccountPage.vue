<script setup lang="ts">
import { KeyRoundIcon } from '@lucide/vue'
import { reactive, ref } from 'vue'
import { toast } from 'vue-sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { api, useAction, useLoad } from '../api'
import AppDialog from '../components/AppDialog.vue'
import CalendarCard from '../components/CalendarCard.vue'
import CodeSetup from '../components/CodeSetup.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import ErrorNote from '../components/ErrorNote.vue'
import PageHeader from '../components/PageHeader.vue'
import PageLoading from '../components/PageLoading.vue'
import RecoveryCodes from '../components/RecoveryCodes.vue'
import TextField from '../components/TextField.vue'
import { shortDate } from '../format'
import { addPasskey, canUsePasskeys } from '../passkeys'
import { user } from '../session'
import { features } from '../time'
import type { Account } from '../types'

const { data: account, error: loadError, reload } = useLoad(() => api.get<Account>('/account'))
const { busy, error, run } = useAction()

const password = reactive({ current: '', new: '' })
const passwordAction = useAction()
async function changePassword() {
  if (!(await passwordAction.run(() => api.post('/account/password', password)))) return
  Object.assign(password, { current: '', new: '' })
  toast.success('Password changed. Other devices have been signed out.')
}

const naming = ref(false)
const name = ref('')
function startPasskey() {
  name.value = /iPhone|iPad|Android|Windows|Mac|Linux/.exec(navigator.userAgent)?.[0] ?? 'Passkey'
  error.value = ''
  naming.value = true
}
const savePasskey = () =>
  run(async () => {
    if (!(await addPasskey(name.value))) return
    naming.value = false
    await reload()
    toast.success('Passkey added')
  })
const doomed = ref<Account['passkeys'][number]>()
const removing = ref(false)
const removePasskey = async () => {
  await api.delete(`/account/passkeys/${doomed.value!.id}`)
  await reload()
}

const settingUp = ref(false)
const turningOff = ref(false)
const fresh = ref<string[]>([])
const renewing = ref(false)
const turnOff = async () => {
  await api.delete('/account/codes')
  await reload()
}
const renew = async () => {
  fresh.value = (await api.post<{ recoveryCodes: string[] }>('/account/recovery-codes')).recoveryCodes
  await reload()
}
const finishSetup = async () => {
  settingUp.value = false
  await reload()
}
</script>

<template>
  <PageHeader title="Account and security" :description="user?.email" />
  <ErrorNote :message="loadError" />
  <PageLoading v-if="!account && !loadError" />
  <div v-if="account" class="max-w-2xl space-y-3">
    <CalendarCard v-if="features.calendar" />
    <Card v-if="account.allowPasskeys">
      <CardHeader>
        <CardTitle>Passkeys</CardTitle>
        <CardDescription>Sign in with your fingerprint, face or device PIN instead of a password and code.</CardDescription>
        <CardAction v-if="canUsePasskeys"><Button variant="outline" size="sm" @click="startPasskey">Add passkey</Button></CardAction>
      </CardHeader>
      <CardContent>
        <ul v-if="account.passkeys.length" class="divide-y rounded-lg border">
          <li v-for="p in account.passkeys" :key="p.id" class="flex items-center gap-3 px-3 py-2.5">
            <KeyRoundIcon class="size-4 text-muted-foreground" />
            <div class="min-w-0 flex-1">
              <p class="truncate font-medium">{{ p.name }}</p>
              <p class="text-xs text-muted-foreground">Added {{ shortDate(p.createdAt.slice(0, 10)) }}, {{ p.lastUsedAt ? `last used ${shortDate(p.lastUsedAt.slice(0, 10))}` : 'not used yet' }}</p>
            </div>
            <Button variant="ghost" size="sm" :aria-label="`Remove ${p.name}`" @click="((doomed = p), (removing = true))">Remove</Button>
          </li>
        </ul>
        <p v-else class="text-muted-foreground">{{ canUsePasskeys ? 'You have no passkeys yet.' : 'This browser cannot use passkeys.' }}</p>
      </CardContent>
    </Card>

    <Card v-if="account.hasPassword && account.allowPasswords && (account.codes || account.allowCodes !== 'off')">
      <CardHeader>
        <CardTitle class="flex items-center gap-2">Authenticator app<Badge v-if="account.codes" variant="secondary">On</Badge></CardTitle>
        <CardDescription>Asks for a six-digit code from your phone after your password.</CardDescription>
        <CardAction v-if="!account.codes"><Button variant="outline" size="sm" @click="settingUp = true">Set up</Button></CardAction>
      </CardHeader>
      <CardContent v-if="account.codes" class="flex flex-wrap items-center justify-between gap-3">
        <p :class="account.recoveryCodes < 3 ? 'text-over-text' : 'text-muted-foreground'">{{ account.recoveryCodes }} recovery {{ account.recoveryCodes === 1 ? 'code' : 'codes' }} left</p>
        <div class="flex flex-wrap gap-2">
          <Button variant="outline" size="sm" @click="renewing = true">New recovery codes</Button>
          <Button v-if="account.allowCodes !== 'required'" variant="outline" size="sm" @click="turningOff = true">Turn off</Button>
        </div>
      </CardContent>
    </Card>

    <Card v-if="account.hasPassword && account.allowPasswords">
      <CardHeader>
        <CardTitle>Password</CardTitle>
        <CardDescription>Changing it signs you out everywhere else.</CardDescription>
      </CardHeader>
      <CardContent>
        <form class="space-y-4" @submit.prevent="changePassword">
          <input type="email" :value="user?.email" autocomplete="username" hidden readonly />
          <div class="grid gap-4 sm:grid-cols-2">
            <TextField v-model="password.current" label="Current password" type="password" autocomplete="current-password" required />
            <TextField v-model="password.new" label="New password" hint="At least 10 characters." type="password" autocomplete="new-password" minlength="10" required />
          </div>
          <ErrorNote :message="passwordAction.error.value" />
          <Button :disabled="passwordAction.busy.value">Change password</Button>
        </form>
      </CardContent>
    </Card>
    <p v-if="!account.hasPassword" class="text-sm text-muted-foreground">You sign in with your company account, so you have no password here.</p>
  </div>

  <AppDialog v-model:open="naming" title="Add a passkey" description="Give it a name you will recognise. Your browser then asks you to confirm.">
    <form class="space-y-4" @submit.prevent="savePasskey">
      <TextField v-model="name" label="Name" maxlength="60" required />
      <ErrorNote :message="error" />
      <Button class="w-full" :disabled="busy">Continue</Button>
    </form>
  </AppDialog>
  <!-- Codes may be on even if this is closed before the end, so reload either way. -->
  <AppDialog v-model:open="settingUp" title="Set up your authenticator app" @update:open="$event || reload()">
    <CodeSetup v-if="settingUp" path="/account/codes" @done="finishSetup" />
  </AppDialog>
  <AppDialog :open="!!fresh.length" title="New recovery codes" @update:open="$event || (fresh = [])"><RecoveryCodes :codes="fresh" @done="fresh = []" /></AppDialog>
  <ConfirmDialog v-model:open="removing" :title="`Remove ${doomed?.name}?`" description="You will not be able to sign in with it here. You can also delete it from your device." confirm="Remove passkey" destructive :action="removePasskey" />
  <ConfirmDialog v-model:open="turningOff" title="Turn off codes?" description="Your password alone will be enough to sign in. Your recovery codes stop working." confirm="Turn off" destructive :action="turnOff" />
  <ConfirmDialog v-model:open="renewing" title="Make new recovery codes?" description="The ones you have now stop working." confirm="Make new codes" :action="renew" />
</template>
