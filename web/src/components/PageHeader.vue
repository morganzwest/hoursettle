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
    <div class="flex max-w-full min-w-0 items-center gap-1.5 text-sm">
      <nav v-if="trail?.length" aria-label="Pages above" class="flex shrink-0 items-center gap-1.5">
        <template v-for="[to, name] in trail" :key="to">
          <RouterLink :to="to" class="text-muted-foreground hover:text-foreground">{{ name }}</RouterLink>
          <ChevronRightIcon class="size-3.5 text-muted-foreground" />
        </template>
      </nav>
      <h1 tabindex="-1" class="truncate font-semibold outline-none">{{ title }}</h1>
      <slot name="badges" />
    </div>
    <div v-if="$slots.default" class="flex flex-wrap items-center gap-2"><slot /></div>
  </Teleport>
  <p v-if="description || $slots.description" class="mb-3 text-sm text-muted-foreground"><slot name="description">{{ description }}</slot></p>
</template>
