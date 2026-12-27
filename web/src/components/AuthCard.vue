<script setup lang="ts">
defineProps<{ title: string }>()
</script>

<template>
  <div class="mx-auto mt-[12vh] max-w-sm">
    <p class="mb-3 px-1 text-[1.1rem] font-[750] tracking-[-0.01em] [font-stretch:112%]">Hoursettle</p>
    <div class="sheet p-6">
      <h1 class="mb-5 text-[1.6rem]">{{ title }}</h1>
      <slot />
    </div>
  </div>
</template>
