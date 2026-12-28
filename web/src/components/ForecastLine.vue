<script setup lang="ts">
import { forecast, roughMoney, words } from '../format'
import type { Forecast } from '../types'

// Where the hours are heading. It goes under a HoursBar, and in full it also
// says what it would cost and what it rests on.
defineProps<{ of: Forecast; full?: boolean }>()
</script>

<template>
  <p v-if="!full" class="mt-1 text-xs" :class="of.state === 'over' ? 'text-over-text' : 'text-muted-foreground'">{{ forecast(of) }}</p>
  <div v-else class="text-sm">
    <p>
      <span :class="{ 'font-medium text-over-text': of.state === 'over' }">{{ forecast(of) }}</span>
      <template v-if="of.costPence">{{ ' ' }}About {{ roughMoney(of.costPence) }} to bill, before tax.</template>
    </p>
    <p v-if="of.state !== 'early' && of.state !== 'little'" class="text-xs text-muted-foreground">From {{ words(of.workedMinutes) }} in {{ of.days }} working {{ of.days === 1 ? 'day' : 'days' }}.</p>
  </div>
</template>
