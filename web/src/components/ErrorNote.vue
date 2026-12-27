<script setup lang="ts">
defineProps<{ message: string }>()
</script>

<template>
  <p v-if="message" role="alert" class="font-medium text-over-text">{{ message }}</p>
</template>
