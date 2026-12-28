<script setup lang="ts">
import { ChevronRightIcon } from '@lucide/vue'
import { watchEffect } from 'vue'

// The title and buttons go in the bar at the top of the window.
const props = defineProps<{
  title: string
  description?: string
  /** Pages above this one, as an address and a name. */
  trail?: [string, string][]
  /** The name of the browser tab, and of a saved PDF, if not the title. */
  tab?: string
}>()
watchEffect(() => (document.title = props.tab ?? `${props.title}, Hoursettle`))
</script>

<template>
  <Teleport defer to="#bar">
    <div class="flex max-w-full min-w-0 items-center gap-1.5 text-sm max-sm:group-has-data-running/top:min-h-8 max-sm:group-has-data-running/top:flex-1">
      <nav v-if="trail?.length" aria-label="Pages above" class="flex min-w-14 shrink-[9] items-center gap-1.5 sm:shrink" :class="trail.every(([, name]) => name.length < 12) ? 'sm:min-w-fit' : 'sm:min-w-32'">
        <template v-for="([to, name], i) in trail" :key="to">
          <!-- A phone has room for the page just above. -->
          <RouterLink :to="to" class="max-w-28 truncate text-muted-foreground hover:text-foreground sm:max-w-64" :class="{ 'max-sm:hidden': i < trail.length - 1, 'sm:shrink-0': name.length < 12 }" :title="name">{{ name }}</RouterLink>
          <ChevronRightIcon class="size-3.5 shrink-0 text-muted-foreground" :class="{ 'max-sm:hidden': i < trail.length - 1 }" />
        </template>
      </nav>
      <h1 tabindex="-1" class="min-w-0 truncate font-semibold outline-none" :class="{ 'sm:min-w-28': title.length > 14 }" :title="title">{{ title }}</h1>
      <slot name="badges" />
    </div>
    <div v-if="$slots.default" class="flex flex-wrap items-center gap-2 max-sm:group-has-data-running/top:order-last max-sm:group-has-data-running/top:basis-full"><slot /></div>
  </Teleport>
  <p v-if="description || $slots.description" class="mb-3 text-sm text-muted-foreground"><slot name="description">{{ description }}</slot></p>
</template>
