<script setup lang="ts">
defineProps<{ title: string; description?: string }>()
</script>

<template>
  <div class="mb-6 flex flex-wrap items-end justify-between gap-x-6 gap-y-3">
    <div class="min-w-0">
      <slot name="above" />
      <h1 class="text-2xl font-semibold tracking-tight text-balance">{{ title }}</h1>
      <p v-if="description || $slots.description" class="mt-1 text-sm text-muted-foreground"><slot name="description">{{ description }}</slot></p>
    </div>
    <div v-if="$slots.default" class="flex flex-wrap items-center gap-2"><slot /></div>
  </div>
</template>
