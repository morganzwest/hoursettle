<script setup lang="ts">
import { computed } from 'vue'
import { listed, monday, monthName, shortDate } from '../format'
import { user } from '../session'
import type { MonthEndItem } from '../types'

// What approval has to say about a month to close.
const props = defineProps<{ item: MonthEndItem; id?: string }>()
const n = computed(() => props.item.unapproved.length)
const shown = computed(() => props.item.unapproved.slice(0, 5))
type Week = MonthEndItem['unapproved'][number]
const states = { open: 'not submitted', returned: 'sent back', submitted: 'to approve', approved: '' }
/** Nobody approves their own, so theirs opens the board. */
const link = (w: Week) =>
  w.userId === user.value?.id ? { path: '/week', query: { week: monday(w.first) } } : { path: '/approvals', query: { person: w.userId, week: w.first } }
</script>

<template>
  <div v-if="n || item.unsubmitted.length" class="space-y-1 rounded-lg border bg-background px-3 py-2 text-sm">
    <template v-if="n">
      <p :id="id" class="font-medium">{{ n === 1 ? '1 week is' : `${n} weeks are` }} not approved yet{{ item.blocked ? `, so ${monthName(item.month)} cannot be closed` : '' }}</p>
      <ul class="flex flex-wrap gap-x-4 gap-y-0.5">
        <li v-for="w in shown" :key="w.userId + w.first">
          <RouterLink :to="link(w)" class="underline underline-offset-4">{{ w.userName }}, {{ shortDate(w.first) }}</RouterLink>
          <span class="text-muted-foreground">, {{ states[w.status] }}</span>
        </li>
        <li v-if="n > shown.length"><RouterLink to="/approvals" class="underline underline-offset-4">{{ n - shown.length }} more</RouterLink></li>
      </ul>
    </template>
    <p v-if="item.unsubmitted.length" class="text-muted-foreground">{{ listed(item.unsubmitted.slice(0, 5)) }}{{ item.unsubmitted.length > 5 ? ` and ${item.unsubmitted.length - 5} more` : '' }} {{ item.unsubmitted.length === 1 ? 'has' : 'have' }} not submitted every week in {{ monthName(item.month) }}, so some time may be missing.</p>
  </div>
</template>
