<script setup lang="ts">
// The company's logo, or its name if it has none. The white behind it keeps
// dark lettering readable in the dark theme.
defineProps<{ version?: string; name: string }>()
</script>

<template>
  <img v-if="version" :src="`/api/logo?v=${version}`" :alt="name" class="w-auto max-w-52 object-contain object-left dark:rounded dark:bg-white dark:p-1 print:bg-transparent print:p-0" />
  <span v-else class="truncate font-semibold">{{ name }}</span>
</template>
