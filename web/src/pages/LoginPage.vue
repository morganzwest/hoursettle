<script setup lang="ts">
import { KeyRoundIcon, LogInIcon } from '@lucide/vue'
import { computed, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Button } from '@/components/ui/button'
import { FieldSeparator } from '@/components/ui/field'
import { api, useAction } from '../api'
import AuthLayout from '../components/AuthLayout.vue'
import CodeInput from '../components/CodeInput.vue'
import CodeSetup from '../components/CodeSetup.vue'
import ErrorNote from '../components/ErrorNote.vue'
import TextField from '../components/TextField.vue'
import { canUsePasskeys, passkeySignIn } from '../passkeys'
import { session } from '../session'
import type { Session } from '../types'

const route = useRoute()
const router = useRouter()
const next = computed(() => {
  const to = route.query.next
  // Only ever a path within the app.
  return typeof to === 'string' && /^\/(?![/\\])/.test(to) ? to : '/'
})

const start = session.value!
const options = start.options!
const step = ref(start.step)
const form = reactive({ email: '', password: '' })
const code = ref('')
const recovering = ref(false)
const { busy, error, run } = useAction()
error.value = start.notice ?? ''

async function arrive(s: Session) {
  if (s.step) {
    step.value = s.step
    form.password = code.value = ''
  } else {
    session.value = s
    await router.push(next.value)
  }
}
const signIn = () => run(async () => arrive(await api.post<Session>('/login', form)))
const passkey = () =>
  run(async () => {
    const s = await passkeySignIn()
    if (s) await arrive(s)
  })
const sendCode = async () => {
  const ok = await run(async () => arrive(await api.post<Session>('/login/code', { code: code.value })))
  if (!ok) code.value = ''
}
/** After setting codes up, the server has already signed them in. */
const enrolled = () => run(async () => arrive(await api.get<Session>('/session')))
const startAgain = async () => {
  await run(() => api.post('/logout'))
  step.value = undefined
  recovering.value = false
}
const sso = (provider: 'oidc' | 'saml') => location.assign(`/api/sso/${provider}?next=${encodeURIComponent(next.value)}`)
</script>

<template>
  <AuthLayout v-if="step === 'code'" title="Enter your code" :description="recovering ? 'Use one of the recovery codes you saved.' : 'It is in your authenticator app, under Hoursettle.'">
    <form class="space-y-4" @submit.prevent="sendCode">
      <TextField v-if="recovering" v-model="code" label="Recovery code" class="font-mono" autocomplete="off" autofocus required />
      <CodeInput v-else v-model="code" :disabled="busy" @complete="sendCode" />
      <ErrorNote :message="error" />
      <Button class="w-full" :disabled="busy || code.length < 6">Continue</Button>
      <div class="flex justify-between">
        <Button type="button" variant="link" class="h-auto p-0 text-muted-foreground" @click="((recovering = !recovering), (code = ''))">
          {{ recovering ? 'Use the app instead' : 'Use a recovery code' }}
        </Button>
        <Button type="button" variant="link" class="h-auto p-0 text-muted-foreground" @click="startAgain">Start again</Button>
      </div>
    </form>
  </AuthLayout>

  <AuthLayout v-else-if="step === 'enrol'" title="Protect your account" description="Everyone here signs in with a code from their phone as well as a password.">
    <CodeSetup path="/login/enrol" @done="enrolled" />
  </AuthLayout>

  <AuthLayout v-else title="Sign in">
    <div class="space-y-4">
      <ErrorNote :message="error" />
      <div v-if="options.oidc || options.saml || (options.passkeys && canUsePasskeys)" class="grid gap-2">
        <Button v-if="options.oidc" variant="outline" size="lg" @click="sso('oidc')"><LogInIcon />Continue with {{ options.oidc }}</Button>
        <Button v-if="options.saml" variant="outline" size="lg" @click="sso('saml')"><LogInIcon />Continue with {{ options.saml }}</Button>
        <Button v-if="options.passkeys && canUsePasskeys" variant="outline" size="lg" :disabled="busy" @click="passkey"><KeyRoundIcon />Use a passkey</Button>
      </div>
      <template v-if="options.password">
        <FieldSeparator v-if="options.oidc || options.saml || (options.passkeys && canUsePasskeys)" class="my-1 *:data-[slot=field-separator-content]:bg-card">or with a password</FieldSeparator>
        <form class="space-y-4" @submit.prevent="signIn">
          <TextField v-model="form.email" label="Email" type="email" autocomplete="username" required autofocus />
          <TextField v-model="form.password" label="Password" type="password" autocomplete="current-password" required />
          <Button class="w-full" size="lg" :disabled="busy">Sign in</Button>
        </form>
        <p class="text-center text-xs text-muted-foreground">
          <RouterLink v-if="start.email" to="/forgot" class="underline underline-offset-4">Forgotten your password?</RouterLink>
          <template v-else>Forgotten your password? Ask an admin for a reset link.</template>
        </p>
      </template>
      <p v-if="start.portal" class="text-center text-xs text-muted-foreground">Are you a client? <RouterLink to="/portal/login" class="underline underline-offset-4">Go to the client portal</RouterLink></p>
    </div>
  </AuthLayout>
</template>
