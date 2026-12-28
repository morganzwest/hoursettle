<script setup lang="ts">
import { Skeleton } from '@/components/ui/skeleton'
</script>

<template>
  <!-- Most pages are there at once, so it only shows if one is not. -->
  <div aria-busy="true" class="animate-in space-y-3 fill-mode-both delay-300 fade-in">
    <span role="status" class="sr-only">Loading</span>
    <Skeleton class="h-9 max-w-md" />
    <Skeleton class="h-56 rounded-xl" />
  </div>
</template>
