<script setup lang="ts">
import ForgotForm from '../components/ForgotForm.vue'
import PortalFrame from './PortalFrame.vue'
import { portal } from './session'

document.title = `Forgotten password, ${portal.value?.company ?? 'Client portal'}`
</script>

<template>
  <PortalFrame title="Forgotten your password?"><ForgotForm path="/portal/forgot" back="/portal/login" /></PortalFrame>
</template>
