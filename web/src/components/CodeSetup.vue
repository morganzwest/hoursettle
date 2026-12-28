<script setup lang="ts">
import { nextTick, ref } from 'vue'
import { Button } from '@/components/ui/button'
import { api, useAction, useLoad } from '../api'
import CodeInput from './CodeInput.vue'
import ErrorNote from './ErrorNote.vue'
import RecoveryCodes from './RecoveryCodes.vue'

// Sets up an authenticator app, from an account or part way through signing in.
const props = defineProps<{ path: '/account/codes' | '/login/enrol' }>()
const emit = defineEmits<{ done: [] }>()

const { data: setup, error: startError } = useLoad(() => api.post<{ qr: string; secret: string }>(props.path))
const code = ref('')
const recovery = ref<string[]>([])
const { busy, error, run } = useAction()
const finish = async () => {
  const ok = await run(async () => {
    recovery.value = (await api.post<{ recoveryCodes: string[] }>(props.path + '/finish', { code: code.value })).recoveryCodes
  })
  if (!ok) await nextTick(() => (code.value = ''))
}
</script>

<template>
  <RecoveryCodes v-if="recovery.length" :codes="recovery" @done="emit('done')" />
  <form v-else class="space-y-5" @submit.prevent="finish">
    <ErrorNote :message="startError" />
    <template v-if="setup">
      <div>
        <p class="mb-3 text-sm"><span class="font-medium">1.</span> Scan this with an authenticator app, such as Google Authenticator, 1Password or Microsoft Authenticator.</p>
        <img :src="setup.qr" alt="QR code for your authenticator app" class="mx-auto size-44 rounded-lg border bg-white p-1" />
        <details class="mt-2 text-center text-xs text-muted-foreground">
          <summary class="cursor-pointer">Cannot scan it?</summary>
          <p class="mt-1">Type this key into the app instead.</p>
          <code class="text-foreground select-all">{{ setup.secret.match(/.{1,4}/g)!.join(' ') }}</code>
        </details>
      </div>
      <div>
        <p class="mb-3 text-sm"><span class="font-medium">2.</span> Enter the six digits it shows.</p>
        <CodeInput v-model="code" :disabled="busy" @complete="finish" />
      </div>
      <ErrorNote :message="error" />
      <Button class="w-full" :disabled="busy || code.length < 6">Turn on codes</Button>
    </template>
  </form>
</template>
