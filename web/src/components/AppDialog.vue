<script setup lang="ts">
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'

import { type HTMLAttributes, onUnmounted, watch } from 'vue'
import { keepFocus } from '../api'

/** Keep is for something that is shown once: only its own buttons close it. */
const props = defineProps<{ title: string; description?: string; wide?: boolean; keep?: boolean; class?: HTMLAttributes['class'] }>()
const open = defineModel<boolean>('open', { required: true })
// What opened it may have gone, such as a line of a menu.
watch(open, (now) => now || keepFocus())
onUnmounted(keepFocus)
const stay = (e: Event) => props.keep && e.preventDefault()
</script>

<template>
  <Dialog v-model:open="open">
    <DialogContent class="max-h-[calc(100dvh-2rem)] overflow-y-auto" :class="[wide ? 'sm:max-w-3xl' : 'sm:max-w-lg', $props.class]" :aria-describedby="description ? undefined : ''" @interact-outside="stay" @escape-key-down="stay">
      <DialogHeader>
        <DialogTitle class="pr-8 leading-snug wrap-anywhere">{{ title }}</DialogTitle>
        <DialogDescription v-if="description">{{ description }}</DialogDescription>
      </DialogHeader>
      <slot />
    </DialogContent>
  </Dialog>
</template>
