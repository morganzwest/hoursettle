<script setup lang="ts">
import { computed } from 'vue'
import { monday, monthName, shortDate } from '../format'
import { user } from '../session'
import type { MonthEndItem, PersonWeek } from '../types'

// What approval has to say about a month to close.
const props = defineProps<{ item: MonthEndItem; id?: string }>()
const n = computed(() => props.item.unapproved.length)
const shown = computed(() => props.item.unapproved.slice(0, 5))
/** By person, as it is them to ask. */
const people = computed(() => {
  const out = new Map<number, PersonWeek[]>()
  for (const w of props.item.unsubmitted) out.set(w.userId, [...(out.get(w.userId) ?? []), w])
  return [...out.values()]
})
const states = { open: 'not submitted', returned: 'sent back', submitted: 'to approve', approved: '' }
/** Nobody approves their own, so theirs opens the board. */
const link = (w: PersonWeek) =>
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
    <template v-if="people.length">
      <p class="text-muted-foreground">Some time may be missing. These weeks are not submitted:</p>
      <ul class="flex flex-wrap gap-x-4 gap-y-0.5 text-muted-foreground">
        <li v-for="weeks in people.slice(0, 5)" :key="weeks[0]!.userId">
          {{ weeks[0]!.userName }}<template v-for="w in weeks" :key="w.first">, <RouterLink :to="link(w)" class="whitespace-nowrap underline underline-offset-4" :aria-label="`${w.userName}, ${shortDate(w.first)}`">{{ shortDate(w.first) }}</RouterLink>{{ w.status === 'returned' ? ' (sent back)' : '' }}</template>
        </li>
        <li v-if="people.length > 5">and {{ people.length - 5 }} more {{ people.length === 6 ? 'person' : 'people' }}</li>
      </ul>
    </template>
  </div>
</template>
