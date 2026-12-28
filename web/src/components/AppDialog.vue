<script setup lang="ts">
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'

import type { HTMLAttributes } from 'vue'

defineProps<{ title: string; description?: string; wide?: boolean; class?: HTMLAttributes['class'] }>()
const open = defineModel<boolean>('open', { required: true })
</script>

<template>
  <Dialog v-model:open="open">
    <DialogContent class="max-h-[calc(100dvh-2rem)] overflow-y-auto" :class="[wide ? 'sm:max-w-2xl' : 'sm:max-w-md', $props.class]" :aria-describedby="description ? undefined : ''">
      <DialogHeader>
        <DialogTitle class="pr-8 leading-snug wrap-anywhere">{{ title }}</DialogTitle>
        <DialogDescription v-if="description">{{ description }}</DialogDescription>
      </DialogHeader>
      <slot />
    </DialogContent>
  </Dialog>
</template>
