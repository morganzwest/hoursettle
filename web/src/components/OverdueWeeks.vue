<script setup lang="ts">
import { computed } from 'vue'
import { Button } from '@/components/ui/button'
import { dayMonth, monday } from '../format'
import type { WeekRef } from '../types'

// Weeks other than the one in view that need something from this person.
const props = defineProps<{ weeks: WeekRef[] }>()
const returned = computed(() => props.weeks.filter((w) => w.status === 'returned'))
const next = computed(() => returned.value[0] ?? props.weeks[0]!)
const text = computed(() => {
  const name = `Your week of ${dayMonth(monday(next.value.first))}`
  const others = props.weeks.length - 1
  return `${name} ${next.value.status === 'returned' ? 'was sent back' : 'is not submitted'}${others ? `, and ${others} more ${others === 1 ? 'is' : 'are'} waiting` : ''}.`
})
</script>

<template>
  <p class="flex flex-wrap items-center gap-x-3 gap-y-1.5 rounded-lg border bg-muted/50 px-3 py-1.5 text-sm">
    {{ text }}
    <Button variant="outline" size="sm" as-child><RouterLink :to="{ path: '/week', query: { week: monday(next.first) } }" aria-current-value="false">Open it</RouterLink></Button>
  </p>
</template>
