<script setup lang="ts">
import { computed } from 'vue'
import { short } from '../format'

// When over, the bar is all the time used and the tick marks the allowance.
const props = defineProps<{ used: number; allowed: number; compact?: boolean }>()
const left = computed(() => props.allowed - props.used)
const share = (part: number, whole: number) => (whole ? Math.min(100, (part / whole) * 100) : 100) + '%'
</script>

<template>
  <div>
    <div class="flex items-baseline justify-between gap-3" :class="compact ? 'text-xs' : 'text-sm'">
      <span class="text-muted-foreground">{{ short(used) }} of {{ short(allowed) }} hours</span>
      <span class="font-medium" :class="{ 'text-over-text': left < 0 }">{{ short(Math.abs(left)) }} {{ left < 0 ? 'over' : 'left' }}</span>
    </div>
    <div class="relative mt-1.5" aria-hidden="true">
      <div class="h-1.5 overflow-hidden rounded-full bg-muted">
        <div class="h-full rounded-full" :class="left < 0 ? 'bg-over' : 'bg-under'" :style="{ width: left < 0 ? '100%' : share(used, allowed) }" />
      </div>
      <div v-if="left < 0" class="absolute -top-0.5 h-2.5 w-0.5 bg-foreground ring-2 ring-card" :style="{ left: share(allowed, used) }" />
    </div>
  </div>
</template>
