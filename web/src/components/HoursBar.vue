<script setup lang="ts">
import { computed } from 'vue'
import { short } from '../format'

// When over, the bar is all the time used and the tick marks the most that was
// agreed. Extra hours were agreed on top, and are marked off by a tick until
// then. Compact puts it on one line, for tables.
const props = defineProps<{ used: number; allowed: number; extra?: number; compact?: boolean }>()
const limit = computed(() => props.allowed + (props.extra ?? 0))
const over = computed(() => props.used > limit.value)
const note = computed(() => {
  if (over.value) return `${short(props.used - limit.value)} over`
  if (props.used > props.allowed) return `${short(limit.value - props.used)} extra left`
  return `${short(props.allowed - props.used)} left`
})
const share = (part: number, whole: number) => (whole ? Math.min(100, (part / whole) * 100) : 100) + '%'
</script>

<template>
  <div :class="{ 'flex items-center gap-2.5': compact }">
    <div class="flex items-baseline justify-between gap-x-2 text-xs" :class="{ 'order-last whitespace-nowrap': compact }">
      <span class="shrink-0 font-medium whitespace-nowrap" :class="{ 'text-over-text': over, 'order-last': !compact }">{{ note }}</span>
      <span class="text-muted-foreground" :class="{ 'max-sm:hidden': compact }">{{ short(used) }} of {{ short(allowed) }}{{ compact ? (extra ? ` + ${short(extra)}` : '') : ` hours${extra ? `, and ${short(extra)} extra agreed` : ''}` }}</span>
    </div>
    <div class="relative" :class="compact ? 'w-14 shrink-0 sm:w-20' : 'mt-1'" aria-hidden="true">
      <div class="h-1.5 overflow-hidden rounded-full bg-muted">
        <div class="h-full rounded-full" :class="over ? 'bg-over' : 'bg-under'" :style="{ width: over ? '100%' : share(used, limit) }" />
      </div>
      <div v-if="over || extra" class="absolute -top-0.5 h-2.5 w-0.5 bg-foreground ring-2 ring-card" :style="{ left: over ? share(limit, used) : share(allowed, limit) }" />
    </div>
  </div>
</template>
