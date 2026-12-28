<script setup lang="ts">
import { computed } from 'vue'
import { short } from '../format'

// When over, the bar is all the time used and the tick marks the allowance.
// Compact puts it on one line, for tables.
const props = defineProps<{ used: number; allowed: number; compact?: boolean }>()
const left = computed(() => props.allowed - props.used)
const share = (part: number, whole: number) => (whole ? Math.min(100, (part / whole) * 100) : part ? 100 : 0) + '%'
</script>

<template>
  <div :class="{ 'flex items-center gap-2.5': compact }">
    <div class="flex items-baseline justify-between gap-x-2 text-xs" :class="{ 'order-last whitespace-nowrap': compact }">
      <span class="font-medium" :class="{ 'text-over-text': left < 0, 'order-last': !compact }">{{ short(Math.abs(left)) }} {{ left < 0 ? 'over' : 'left' }}</span>
      <span class="text-muted-foreground" :class="{ 'max-sm:hidden': compact }">{{ short(used) }} of {{ short(allowed) }}{{ compact ? '' : ' hours' }}</span>
    </div>
    <div class="relative" :class="compact ? 'w-14 shrink-0 sm:w-20' : 'mt-1'" aria-hidden="true">
      <div class="h-1.5 overflow-hidden rounded-full bg-muted">
        <div class="h-full rounded-full" :class="left < 0 ? 'bg-over' : 'bg-under'" :style="{ width: left < 0 ? '100%' : share(used, allowed) }" />
      </div>
      <div v-if="left < 0" class="absolute -top-0.5 h-2.5 w-0.5 bg-foreground ring-2 ring-card" :style="{ left: share(allowed, used) }" />
    </div>
  </div>
</template>
