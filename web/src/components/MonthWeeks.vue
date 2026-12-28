<script setup lang="ts">
import { computed } from 'vue'
import { listed, monthName, shortDate } from '../format'
import type { MonthEndItem } from '../types'

// What approval has to say about a month to close.
const props = defineProps<{ item: MonthEndItem }>()
const n = computed(() => props.item.unapproved.length)
const shown = computed(() => props.item.unapproved.slice(0, 5))
</script>

<template>
  <div v-if="n || item.unsubmitted.length" class="space-y-1 rounded-lg border bg-background px-3 py-2 text-sm">
    <template v-if="n">
      <p class="font-medium">{{ n === 1 ? '1 week is' : `${n} weeks are` }} not approved yet{{ item.blocked ? `, so ${monthName(item.month)} cannot be closed` : '' }}</p>
      <ul class="flex flex-wrap gap-x-4 gap-y-0.5">
        <li v-for="w in shown" :key="w.userId + w.first">
          <RouterLink :to="{ path: '/approvals', query: { person: w.userId, week: w.first } }" class="underline underline-offset-4">{{ w.userName }}, {{ shortDate(w.first) }}</RouterLink>
        </li>
        <li v-if="n > shown.length"><RouterLink to="/approvals" class="underline underline-offset-4">{{ n - shown.length }} more</RouterLink></li>
      </ul>
    </template>
    <p v-if="item.unsubmitted.length" class="text-muted-foreground">{{ listed(item.unsubmitted.slice(0, 5)) }}{{ item.unsubmitted.length > 5 ? ` and ${item.unsubmitted.length - 5} more` : '' }} {{ item.unsubmitted.length === 1 ? 'has' : 'have' }} not submitted every week in {{ monthName(item.month) }}, so some time may be missing.</p>
  </div>
</template>
