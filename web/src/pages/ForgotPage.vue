<script setup lang="ts">
import AuthLayout from '../components/AuthLayout.vue'
import ForgotForm from '../components/ForgotForm.vue'
</script>

<template>
  <AuthLayout title="Forgotten your password?"><ForgotForm path="/forgot" back="/login" /></AuthLayout>
</template>
