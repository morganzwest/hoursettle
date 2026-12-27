<script setup lang="ts">
import { onMounted, useId, useTemplateRef } from 'vue'

defineProps<{ title: string }>()
const emit = defineEmits<{ close: [] }>()
const dialog = useTemplateRef('dialog')
const id = useId()
onMounted(() => dialog.value?.showModal())
</script>

<template>
  <dialog
    ref="dialog"
    :aria-labelledby="id"
    class="sheet m-auto max-h-[calc(100dvh-2rem)] w-[min(36rem,calc(100vw-2rem))] overflow-y-auto p-6 text-ink backdrop:bg-black/45"
    @close="emit('close')"
  >
    <h2 :id="id" class="mb-4 text-[1.35rem] tracking-[-0.01em]">{{ title }}</h2>
    <slot />
  </dialog>
</template>
