<script setup lang="ts">
// One figure in a StatStrip.
defineProps<{ label: string; value: string | number; note?: string; bad?: boolean }>()
</script>

<template>
  <div class="min-w-0">
    <dt class="truncate text-sm text-muted-foreground">{{ label }}</dt>
    <dd class="flex flex-wrap items-baseline gap-x-2">
      <span class="text-2xl font-semibold tracking-tight" :class="{ 'text-over-text': bad }">{{ value }}</span>
      <span v-if="note" class="min-w-0 text-xs text-pretty text-muted-foreground">{{ note }}</span>
    </dd>
  </div>
</template>
