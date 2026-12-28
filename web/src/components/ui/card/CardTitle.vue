<script setup lang="ts">
import type { HTMLAttributes } from 'vue'
import { cn } from 'cn'

const props = defineProps<{
  class?: HTMLAttributes['class']
}>()
</script>

<template>
  <div
    data-slot="card-title"
    :class="cn('text-[1.0625rem] leading-snug tracking-[-0.005em] font-semibold cn-font-heading', props.class)"
  >
    <slot />
  </div>
</template>
