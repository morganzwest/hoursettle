<script setup lang="ts">
import type { HTMLAttributes } from 'vue'
import { cn } from 'cn'

const props = defineProps<{
  class?: HTMLAttributes['class']
}>()
</script>

<template>
  <div
    data-slot="card-footer"
    :class="cn('border-t py-4 group-data-boxed/card:px-6 flex items-center', props.class)"
  >
    <slot />
  </div>
</template>
