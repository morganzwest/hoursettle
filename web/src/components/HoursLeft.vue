<script setup lang="ts">
import { monthName, short } from '../format'
import type { Balance } from '../types'

defineProps<{ balances: Balance[] }>()

const left = (b: Balance) => b.allowedMinutes - b.usedMinutes
// When over, the bar is all the time used and the tick marks the allowance.
const share = (part: number, whole: number) => (whole ? Math.min(100, (part / whole) * 100) : 100) + '%'
</script>

<template>
  <ul class="grid gap-x-8 gap-y-6 sm:grid-cols-2 lg:grid-cols-3">
    <li v-for="b in balances" :key="b.agreementId">
      <div class="flex items-baseline justify-between gap-3">
        <span class="truncate" :title="`${b.clientName}: ${b.agreementName}`">{{ b.clientName }}: {{ b.agreementName }}</span>
        <strong class="text-[1.35rem] tracking-[-0.01em] whitespace-nowrap">
          {{ short(Math.abs(left(b))) }} {{ left(b) < 0 ? 'over' : 'left' }}
        </strong>
      </div>
      <div class="relative my-1.5">
        <div class="h-2 overflow-hidden rounded bg-faint">
          <div
            class="h-full rounded"
            :class="left(b) < 0 ? 'bg-over' : 'bg-under'"
            :style="{ width: left(b) < 0 ? '100%' : share(b.usedMinutes, b.allowedMinutes) }"
          />
        </div>
        <div
          v-if="left(b) < 0"
          class="absolute -top-1 h-4 w-0.5 bg-ink"
          :style="{ left: share(b.allowedMinutes, b.usedMinutes) }"
        />
      </div>
      <p class="note">
        {{ short(b.usedMinutes) }} used of {{ short(b.allowedMinutes)
        }}{{ b.last ? `, to the end of ${monthName(b.last)}` : ' estimated' }}
      </p>
    </li>
  </ul>
</template>
