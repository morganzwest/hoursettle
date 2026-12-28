<script setup lang="ts">
import { nextTick, ref } from 'vue'
import { Button } from '@/components/ui/button'
import { api, useAction } from '../api'
import ErrorNote from './ErrorNote.vue'
import TextField from './TextField.vue'

// Asks for a link to choose a new password. What it says next is the same
// whether or not the address is known.
const props = defineProps<{ path: string; back: string }>()
const email = ref('')
const sent = ref('')
const answer = ref<HTMLElement>()
const { busy, error, run } = useAction()
const ask = () =>
  run(async () => {
    await api.post(props.path, { email: email.value })
    sent.value = email.value
    await nextTick()
    answer.value?.focus()
  })
</script>

<template>
  <div class="space-y-4">
    <p v-if="sent" ref="answer" tabindex="-1" class="wrap-anywhere outline-none">If {{ sent }} has an account, a link is on its way. It works for 24 hours. If nothing arrives in a few minutes, look in your junk mail.</p>
    <form v-else class="space-y-4" @submit.prevent="ask">
      <p class="text-muted-foreground">We will email you a link to choose a new one.</p>
      <TextField v-model="email" label="Email" type="email" autocomplete="username" required autofocus />
      <ErrorNote :message="error" />
      <Button class="w-full" size="lg" :disabled="busy">Send the link</Button>
    </form>
    <p class="text-center text-xs text-muted-foreground"><RouterLink :to="back" class="underline underline-offset-4">Back to sign in</RouterLink></p>
  </div>
</template>
