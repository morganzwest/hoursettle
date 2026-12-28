<script setup lang="ts">
import { Button } from '@/components/ui/button'
import EmptyState from '../components/EmptyState.vue'
</script>

<template>
  <EmptyState title="Page not found" description="There is nothing at this address.">
    <Button as-child><RouterLink to="/">Go to your home page</RouterLink></Button>
  </EmptyState>
</template>
