<script setup lang="ts">
// Headline figures side by side. The gaps show through as dividing lines.
</script>

<template>
  <dl class="grid grid-cols-2 gap-px overflow-hidden rounded-xl bg-border ring-1 ring-foreground/10 *:last:odd:col-span-2 lg:auto-cols-fr lg:grid-flow-col lg:grid-cols-none lg:*:last:odd:col-span-1"><slot /></dl>
</template>
