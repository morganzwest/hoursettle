<script setup lang="ts">
defineProps<{ title: string; description?: string }>()
</script>

<template>
  <div class="flex flex-col items-center gap-1 rounded-xl border border-dashed px-6 py-10 text-center">
    <p class="font-medium">{{ title }}</p>
    <p v-if="description" class="max-w-prose text-sm text-muted-foreground">{{ description }}</p>
    <div v-if="$slots.default" class="mt-3 flex gap-2"><slot /></div>
  </div>
</template>
