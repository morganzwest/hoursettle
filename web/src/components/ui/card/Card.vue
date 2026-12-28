<script setup lang="ts">
import type { HTMLAttributes } from 'vue'
import { cn } from 'cn'

// A section of the page, with no box around it. Boxed is for one thing among
// several like it, such as a team, and for what stands on its own.
const props = defineProps<{
  class?: HTMLAttributes['class']
  boxed?: boolean
}>()
</script>

<template>
  <div
    data-slot="card"
    :data-boxed="boxed ? '' : undefined"
    :class="cn('text-card-foreground gap-4 text-sm group/card flex min-w-0 flex-col', boxed && 'ring-foreground/10 bg-card overflow-hidden rounded-2xl py-6 ring-1 has-data-[slot=card-footer]:pb-0', props.class)"
  >
    <slot />
  </div>
</template>
