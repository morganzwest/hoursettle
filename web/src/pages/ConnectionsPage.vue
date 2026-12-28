<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import AccountingTab from '../components/AccountingTab.vue'
import KeysTab from '../components/KeysTab.vue'
import PageHeader from '../components/PageHeader.vue'
import WebhooksTab from '../components/WebhooksTab.vue'

const route = useRoute()
const router = useRouter()
const tab = computed({
  get: () => String(route.query.tab ?? 'accounting'),
  set: (t) => void router.replace({ query: t === 'accounting' ? {} : { tab: t } }),
})
const adding = ref(false)
</script>

<template>
  <PageHeader title="Connections">
    <Button v-if="tab === 'keys'" @click="adding = true">Make a key</Button>
    <Button v-if="tab === 'webhooks'" @click="adding = true">Add an address</Button>
  </PageHeader>
  <Tabs v-model="tab">
    <TabsList class="mb-1 max-w-full justify-start overflow-x-auto">
      <TabsTrigger value="accounting">Accounting</TabsTrigger>
      <TabsTrigger value="keys">API keys</TabsTrigger>
      <TabsTrigger value="webhooks">Webhooks</TabsTrigger>
    </TabsList>
    <TabsContent value="accounting"><AccountingTab /></TabsContent>
    <TabsContent value="keys"><KeysTab v-model:adding="adding" /></TabsContent>
    <TabsContent value="webhooks"><WebhooksTab v-model:adding="adding" /></TabsContent>
  </Tabs>
</template>
