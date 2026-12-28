<script setup lang="ts">
// One figure in a StatStrip.
defineProps<{ label: string; value: string | number; note?: string; bad?: boolean }>()
</script>

<template>
  <div class="min-w-0 bg-card px-3.5 py-2.5">
    <dt class="truncate text-xs text-muted-foreground">{{ label }}</dt>
    <dd class="flex flex-wrap items-baseline gap-x-2">
      <span class="text-lg font-semibold tracking-tight" :class="{ 'text-over-text': bad }">{{ value }}</span>
      <span v-if="note" class="min-w-0 truncate text-xs text-muted-foreground" :title="note">{{ note }}</span>
    </dd>
  </div>
</template>
