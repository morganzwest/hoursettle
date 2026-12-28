<script setup lang="ts">
import { LogInIcon } from '@lucide/vue'
import { reactive } from 'vue'
import { useRouter } from 'vue-router'
import { Button } from '@/components/ui/button'
import { FieldSeparator } from '@/components/ui/field'
import { api, useAction, useLoad } from '../api'
import AuthLayout from '../components/AuthLayout.vue'
import ErrorNote from '../components/ErrorNote.vue'
import TextField from '../components/TextField.vue'
import { session } from '../session'
import type { Session, SignInOptions } from '../types'

const props = defineProps<{ secret: string }>()
const router = useRouter()
const path = '/links/' + encodeURIComponent(props.secret)
const { data: link, error: linkError } = useLoad(() => api.get<{ email: string; reset: boolean; options: SignInOptions }>(path))
const form = reactive({ name: '', password: '' })
const { busy, error, run } = useAction()
const submit = () =>
  run(async () => {
    const s = await api.post<Session>(path, form)
    // The sign-in page takes over if they still have a code to enter.
    session.value = s.step ? await api.get<Session>('/session') : s
    await router.push(s.step ? '/login' : '/')
  })
const sso = (provider: 'oidc' | 'saml') => location.assign(`/api/sso/${provider}`)
</script>

<template>
  <AuthLayout :title="link?.reset ? 'Choose a new password' : 'Join Hoursettle'" :description="link?.email">
    <div class="space-y-4">
      <ErrorNote :message="linkError" />
      <template v-if="link">
        <div v-if="!link.reset && (link.options.oidc || link.options.saml)" class="grid gap-2">
          <Button v-if="link.options.oidc" variant="outline" size="lg" @click="sso('oidc')"><LogInIcon />Continue with {{ link.options.oidc }}</Button>
          <Button v-if="link.options.saml" variant="outline" size="lg" @click="sso('saml')"><LogInIcon />Continue with {{ link.options.saml }}</Button>
          <FieldSeparator v-if="link.options.password" class="mt-2 *:data-[slot=field-separator-content]:bg-card">or with a password</FieldSeparator>
        </div>
        <form v-if="link.options.password" class="space-y-4" @submit.prevent="submit">
          <input type="email" :value="link.email" autocomplete="username" hidden readonly />
          <TextField v-if="!link.reset" v-model="form.name" label="Your name" autocomplete="name" required autofocus />
          <TextField v-model="form.password" label="Password" hint="At least 10 characters." type="password" autocomplete="new-password" minlength="10" required />
          <ErrorNote :message="error" />
          <Button class="w-full" size="lg" :disabled="busy">{{ link.reset ? 'Save password' : 'Create account' }}</Button>
        </form>
      </template>
    </div>
  </AuthLayout>
</template>
