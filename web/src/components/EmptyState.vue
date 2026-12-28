<script setup lang="ts">
defineProps<{ title: string; description?: string }>()
</script>

<template>
  <div class="flex flex-col items-center gap-1.5 rounded-2xl bg-muted/60 px-6 py-14 text-center">
    <p class="text-base font-semibold">{{ title }}</p>
    <p v-if="description" class="max-w-prose text-sm text-muted-foreground">{{ description }}</p>
    <div v-if="$slots.default" class="mt-4 flex gap-2"><slot /></div>
  </div>
</template>
