<script setup lang="ts">
import { reactive } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Button } from '@/components/ui/button'
import { api, useAction } from '../api'
import ErrorNote from '../components/ErrorNote.vue'
import TextField from '../components/TextField.vue'
import PortalFrame from './PortalFrame.vue'
import { loadPortal, portal } from './session'

const route = useRoute()
const router = useRouter()
document.title = portal.value!.open ? `Sign in, ${portal.value!.company}` : 'Client portal'
const form = reactive({ email: '', password: '' })
const { busy, error, run } = useAction()
const signIn = () =>
  run(async () => {
    await api.post('/portal/login', form)
    await loadPortal(true)
    const to = route.query.next
    await router.push(typeof to === 'string' && /^\/portal(\/|$)/.test(to) ? to : '/portal')
  })
</script>

<template>
  <PortalFrame v-if="!portal!.open" title="Not available" description="The client portal is not in use. Get in touch with the company you work with." />
  <PortalFrame v-else title="Client sign in">
    <form class="space-y-4" @submit.prevent="signIn">
      <TextField v-model="form.email" label="Email" type="email" autocomplete="username" required autofocus />
      <TextField v-model="form.password" label="Password" type="password" autocomplete="current-password" required />
      <ErrorNote :message="error" />
      <Button class="w-full" size="lg" :disabled="busy">Sign in</Button>
      <p class="text-center text-xs text-muted-foreground">
        <RouterLink v-if="portal!.email" to="/portal/forgot" class="underline underline-offset-4">Forgotten your password?</RouterLink>
        <template v-else>Forgotten your password? Ask {{ portal!.company }} for a new link.</template>
      </p>
    </form>
  </PortalFrame>
</template>
