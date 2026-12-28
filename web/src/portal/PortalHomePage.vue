<script setup lang="ts">
import PortalHome from './PortalHome.vue'
import PortalLayout from './PortalLayout.vue'
import { portal } from './session'
</script>

<template>
  <PortalLayout :title="portal!.contact!.clientName">
    <h1 tabindex="-1" class="sr-only">{{ portal!.contact!.clientName }}</h1>
    <PortalHome api="/portal" invoices="/portal/invoices" />
  </PortalLayout>
</template>
