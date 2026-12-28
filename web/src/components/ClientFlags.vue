<script setup lang="ts">
import { CalendarClockIcon, CircleAlertIcon, CircleDashedIcon, GaugeIcon, MoonIcon, TrendingUpIcon } from '@lucide/vue'
import { Badge } from '@/components/ui/badge'
import type { Flag } from '../types'

defineProps<{ flags: Flag[] }>()
const about = {
  over: { icon: CircleAlertIcon, label: 'Over hours', class: 'border-over/40 text-over-text' },
  heading: { icon: TrendingUpIcon, label: 'Heading over', class: 'border-over/40 text-over-text' },
  near: { icon: GaugeIcon, label: 'Nearly used', class: '' },
  ending: { icon: CalendarClockIcon, label: 'Ending soon', class: '' },
  quiet: { icon: MoonIcon, label: 'Quiet', class: '' },
  nothing: { icon: CircleDashedIcon, label: 'No agreement', class: '' },
}
</script>

<template>
  <span class="flex flex-wrap gap-1">
    <Badge v-for="f in flags" :key="f" variant="outline" :class="about[f].class"><component :is="about[f].icon" />{{ about[f].label }}</Badge>
  </span>
</template>
