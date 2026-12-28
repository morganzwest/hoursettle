<script setup lang="ts">
import { UploadIcon } from '@lucide/vue'
import { ref } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { api, useAction } from '../api'
import { session } from '../session'
import type { Session } from '../types'
import CompanyLogo from './CompanyLogo.vue'
import ErrorNote from './ErrorNote.vue'

// Saves straight away, unlike the form around it.
const file = ref<HTMLInputElement>()
const { busy, error, run } = useAction()
const change = (action: () => Promise<unknown>, done: string) =>
  run(async () => {
    await action()
    session.value = await api.get<Session>('/session')
    toast.success(done)
  })
const choose = (e: Event) => {
  const input = e.target as HTMLInputElement
  const picture = input.files?.[0]
  if (picture) void change(() => api.upload('/logo', picture), 'Logo saved')
  input.value = '' // so that choosing the same file again still counts
}
</script>

<template>
  <div class="space-y-2">
    <p class="font-medium">Logo</p>
    <div class="flex flex-wrap items-center gap-3">
      <div class="flex h-16 w-52 items-center justify-center rounded-lg border bg-white p-2">
        <CompanyLogo v-if="session?.logo" :version="session.logo" name="Your logo" class="max-h-full dark:p-0" />
        <span v-else class="text-xs text-neutral-500">No logo yet</span>
      </div>
      <div class="flex gap-2">
        <Button type="button" variant="outline" :disabled="busy" @click="file!.click()"><UploadIcon />{{ session?.logo ? 'Replace' : 'Choose a file' }}</Button>
        <Button v-if="session?.logo" type="button" variant="ghost" :disabled="busy" @click="change(() => api.delete('/logo'), 'Logo removed')">Remove</Button>
      </div>
      <input ref="file" type="file" accept="image/png,image/jpeg,image/webp" class="hidden" aria-label="Logo file" @change="choose" />
    </div>
    <p class="text-muted-foreground">Appears on invoices and in the client portal. PNG, JPEG or WebP, up to 1 MB.</p>
    <ErrorNote :message="error" />
  </div>
</template>
