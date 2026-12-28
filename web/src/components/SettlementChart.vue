<script setup lang="ts">
import { computed } from 'vue'
import { monthName, shortMonth, signed, short, words } from '../format'
import type { Window } from '../types'

// Each month's bar starts where the last one ended, so the final bar is what
// is left once busy and quiet months have cancelled out.
const props = defineProps<{
  window: Window
  /** Also says under each month how much of what was allowed it used. */
  hours?: boolean
}>()

const outcome = computed(() => {
  const w = props.window
  if (!w.settled) return 'So far'
  if (w.billedMinutes) return 'To bill'
  if (w.absorbedMinutes) return 'Not billed'
  if (w.carriedOutMinutes) return 'Left over'
  if (w.balanceMinutes > 0) return 'Over' // and charged for somewhere else, if at all
  return w.balanceMinutes < 0 ? 'Unused' : 'Even'
})

const bars = computed(() => {
  const w = props.window
  const steps = w.months.map((m) => ({ name: shortMonth(m.month), full: monthName(m.month), change: m.varianceMinutes, note: `${short(m.usedMinutes)} of ${short(m.allowedMinutes)}` }))
  if (w.carriedInMinutes) steps.unshift({ name: 'Before', full: 'Carried in', change: -w.carriedInMinutes, note: '' })
  let at = 0
  const out = steps.map((s) => ({ ...s, from: at, to: (at += s.change), label: signed(s.change) }))
  out.push({ name: outcome.value, full: outcome.value === 'Over' ? 'Invoiced elsewhere' : outcome.value, change: at, from: 0, to: at, label: props.window.settled ? short(Math.abs(at)) : signed(at), note: '' })

  const points = out.flatMap((b) => [b.from, b.to])
  const range = Math.max(...points, 0) - Math.min(...points, 0) || 60
  const top = Math.max(...points, 0) + range * 0.14
  const bottom = Math.min(...points, 0) - range * 0.14
  const y = (v: number) => ((top - v) / (top - bottom)) * 100
  return {
    zero: y(0),
    items: out.map((b) => ({
      ...b,
      over: b.change > 0,
      y: y(Math.max(b.from, b.to)),
      height: (Math.abs(b.change) / (top - bottom)) * 100,
      end: y(b.to),
    })),
  }
})

const spoken = computed(() =>
  bars.value.items
    .map((b) => `${b.full}: ${b.change === 0 ? 'even' : `${words(Math.abs(b.change))} ${b.over ? 'over' : 'under'}`}`)
    .join('. '),
)
</script>

<template>
  <figure>
    <div role="img" :aria-label="spoken" class="relative h-56" :class="hours ? 'mb-14' : 'mb-8'">
      <div class="absolute inset-x-0 h-px bg-muted-foreground/60" :style="{ top: bars.zero + '%' }" />
      <div class="absolute inset-0 flex">
        <div v-for="(b, i) in bars.items" :key="i" class="relative min-w-0 flex-1" :title="`${b.full}: ${b.label}`">
          <div
            v-if="i < bars.items.length - 1"
            class="absolute left-1/2 h-px w-full bg-border"
            :style="{ top: b.end + '%' }"
          />
          <div
            class="absolute left-1/2 w-[min(44px,62%)] -translate-x-1/2"
            :class="b.over ? 'rounded-t-[5px] bg-over' : 'rounded-b-[5px] bg-under'"
            :style="{ top: b.y + '%', height: b.height + '%' }"
          />
          <span
            class="absolute left-1/2 -translate-x-1/2 text-sm font-semibold whitespace-nowrap"
            :style="{ top: b.change < 0 ? `calc(${b.end}% + 2px)` : `calc(${b.end}% - 1.45em)` }"
            >{{ b.label }}</span
          >
          <span
            class="absolute -bottom-7 left-1/2 -translate-x-1/2 text-sm whitespace-nowrap"
            :class="i === bars.items.length - 1 ? 'font-semibold' : 'text-muted-foreground'"
            >{{ b.name }}</span
          >
          <span v-if="hours" class="absolute -bottom-12.5 left-1/2 -translate-x-1/2 text-xs whitespace-nowrap text-muted-foreground">{{ b.note }}</span>
        </div>
      </div>
    </div>
    <figcaption class="flex gap-5 text-sm text-muted-foreground">
      <span><i class="mr-1.5 inline-block size-2.5 rounded-xs bg-over" />Hours over</span>
      <span><i class="mr-1.5 inline-block size-2.5 rounded-xs bg-under" />Hours under</span>
    </figcaption>
  </figure>
</template>
