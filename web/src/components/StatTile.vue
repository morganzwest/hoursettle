<script setup lang="ts">
import { Card, CardContent, CardDescription, CardHeader } from '@/components/ui/card'

defineProps<{ label: string; value: string | number; note?: string }>()
</script>

<template>
  <Card size="sm">
    <CardHeader>
      <CardDescription>{{ label }}</CardDescription>
      <p class="text-2xl font-semibold tracking-tight">{{ value }}</p>
    </CardHeader>
    <CardContent v-if="note" class="text-xs text-muted-foreground">{{ note }}</CardContent>
  </Card>
</template>
