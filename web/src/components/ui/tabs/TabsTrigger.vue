<script setup lang="ts">
import type { TabsTriggerProps } from 'reka-ui'
import type { HTMLAttributes } from 'vue'
import { reactiveOmit } from '@vueuse/core'
import { cn } from 'cn'
import { injectTabsRootContext, TabsTrigger, useForwardProps } from 'reka-ui'
import { onMounted, useTemplateRef, watch } from 'vue'

const props = defineProps<TabsTriggerProps & { class?: HTMLAttributes['class'] }>()

const delegatedProps = reactiveOmit(props, 'class')

const forwardedProps = useForwardProps(delegatedProps)

// Opened here, without the default, so that Enter does not also press what that moves
// focus to, such as a question about changes that are not saved.

// On a phone the chosen one can be out of sight, at the end of a long row.
const el = useTemplateRef<{ $el: HTMLElement }>('el')
const root = injectTabsRootContext()
onMounted(() => watch(root.modelValue, (now) => {
  const tab = el.value?.$el
  const row = tab?.closest('.overflow-x-auto')
  if (now !== props.value || !tab || !row) return
  // Only sideways, as the row may be further down the page than anyone has got to.
  const [t, r] = [tab.getBoundingClientRect(), row.getBoundingClientRect()]
  row.scrollLeft += Math.min(0, t.left - r.left) + Math.max(0, t.right - r.right)
}, { immediate: true, flush: 'post' }))
</script>

<template>
  <TabsTrigger
    ref="el"
    data-slot="tabs-trigger"
    :class="cn(
      'gap-2 rounded-lg border border-transparent px-4 py-0.5 text-sm font-medium group-data-[variant=default]/tabs-list:data-active:shadow-sm group-data-[variant=line]/tabs-list:data-active:shadow-none [&_svg:not([class*=size-])]:size-4 has-data-[icon=inline-end]:pr-1 has-data-[icon=inline-start]:pl-1 relative inline-flex h-full flex-1 items-center justify-center whitespace-nowrap text-foreground/60 transition-all group-data-vertical/tabs:w-full group-data-vertical/tabs:justify-start hover:text-foreground focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-1 focus-visible:outline-ring disabled:pointer-events-none disabled:opacity-50 dark:text-muted-foreground dark:hover:text-foreground [&_svg]:pointer-events-none [&_svg]:shrink-0',
      'group-data-[variant=line]/tabs-list:bg-transparent group-data-[variant=line]/tabs-list:data-active:bg-transparent dark:group-data-[variant=line]/tabs-list:data-active:border-transparent dark:group-data-[variant=line]/tabs-list:data-active:bg-transparent',
      'data-active:border-border data-active:bg-background data-active:text-foreground dark:data-active:border-input dark:data-active:bg-input/30 dark:data-active:text-foreground',
      props.class,
    )"
    v-bind="forwardedProps"
    @keydown.enter.prevent="root.changeModelValue(props.value)"
  >
    <slot />
  </TabsTrigger>
</template>
