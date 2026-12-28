<script setup lang="ts">
import { computed } from 'vue'
import { PinInput, PinInputGroup, PinInputSlot } from '@/components/ui/pin-input'

// Six boxes for a code from an authenticator app.
defineProps<{ id?: string; disabled?: boolean }>()
const model = defineModel<string>({ required: true })
const emit = defineEmits<{ complete: [] }>()
const digits = computed({ get: () => model.value.split(''), set: (d) => (model.value = d.join('')) })
</script>

<template>
  <PinInput :id="id" v-model="digits" :disabled="disabled" placeholder="" class="justify-center" otp @complete="emit('complete')">
    <PinInputGroup>
      <PinInputSlot v-for="i in 6" :key="i" :index="i - 1" :autofocus="i === 1" inputmode="numeric" class="size-10 text-base" />
    </PinInputGroup>
  </PinInput>
</template>
