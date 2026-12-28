<script setup lang="ts">
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'

defineProps<{ title: string; description?: string }>()
</script>

<template>
  <main class="flex min-h-svh flex-col items-center justify-center gap-6 bg-muted/60 p-4 sm:p-6 dark:bg-background">
    <p class="flex items-center gap-2 font-semibold"><img src="/icon.svg" alt="" class="size-7" />Hoursettle</p>
    <Card class="w-full max-w-sm py-6">
      <CardHeader class="px-6 text-center">
        <h1><CardTitle class="text-xl">{{ title }}</CardTitle></h1>
        <CardDescription v-if="description">{{ description }}</CardDescription>
      </CardHeader>
      <CardContent class="px-6"><slot /></CardContent>
    </Card>
  </main>
</template>
