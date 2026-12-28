<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef, watch } from 'vue'
import { useRoute } from 'vue-router'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { api, message, useLoad } from '../api'
import ApprovalRow from '../components/ApprovalRow.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import PageHeader from '../components/PageHeader.vue'
import { features, loadTodo } from '../time'
import type { ApprovalDetail, Approvals, ApprovalWeek } from '../types'

const key = (w: { userId: number; first: string }) => `${w.userId} ${w.first}`
const route = useRoute()
/** The week that a link is for, such as one from month end. */
const wanted = computed(() => (Number(route.query.person) ? { userId: Number(route.query.person), first: String(route.query.week) } : null))
const otherError = ref('')
const open = ref(new Set(wanted.value ? [key(wanted.value)] : []))
const toggle = (w: ApprovalWeek, on: boolean) => (on ? open.value.add(key(w)) : open.value.delete(key(w)))

const { data, error, reload } = useLoad(async () => {
  const one = wanted.value
  const list = await api.get<Approvals>('/approvals')
  const listed = [...list.submitted, ...list.missing].some((w) => one && key(w) === key(one))
  // It may be approved by now, or not be over. If it cannot be shown, the rest still can.
  let other: ApprovalDetail | null = null
  otherError.value = ''
  if (one && !listed) {
    await api.get<ApprovalDetail>(`/approvals/week?user=${one.userId}&first=${encodeURIComponent(one.first)}`).then(
      (w) => (other = w),
      (e) => (otherError.value = message(e)),
    )
  }
  return { ...list, other: other as ApprovalDetail | null }
})
watch(wanted, (one) => {
  if (one) open.value.add(key(one))
  void reload()
})
const empty = computed(() => data.value && !data.value.submitted.length && !data.value.missing.length && !data.value.other)
const page = useTemplateRef<HTMLElement>('page')
const rows = () => [...(page.value?.querySelectorAll<HTMLElement>('[data-week]') ?? [])]
/** Goes on to the next one, so that a list can be worked through from the keyboard. */
async function decided(w: ApprovalWeek) {
  const at = rows().findIndex((r) => r.dataset.week === key(w))
  await Promise.all([reload(), loadTodo()])
  await nextTick()
  setTimeout(() => {
    if (document.activeElement && document.activeElement !== document.body) return
    const left = rows()
    const next = left[Math.min(at, left.length - 1)]?.querySelector('button') ?? document.querySelector<HTMLElement>('h1')
    next?.focus()
  }, 300) // once a dialog has closed
}
</script>

<template>
  <PageHeader title="Approvals">
    <template #badges><span v-if="data?.submitted.length" class="ml-1.5 whitespace-nowrap text-muted-foreground">{{ data.submitted.length }} waiting</span></template>
  </PageHeader>
  <ErrorNote class="mb-3" :message="error || otherError" />
  <EmptyState v-if="!features.approver" title="Nothing to approve" description="Weekly approval is off, or you do not lead a team." />
  <div v-else-if="data" ref="page" class="space-y-3">
    <EmptyState v-if="empty" title="Nothing is waiting" description="Weeks show here when people submit them." />
    <Card v-if="data.other" class="gap-1">
      <CardHeader><CardTitle>The week you opened</CardTitle></CardHeader>
      <CardContent><ul><ApprovalRow :data-week="key(data.other)" :week="data.other" :open="open.has(key(data.other))" @update:open="toggle(data.other, $event)" @decided="decided(data.other)" /></ul></CardContent>
    </Card>
    <Card v-if="data.submitted.length" class="gap-1">
      <CardHeader><CardTitle>Submitted</CardTitle></CardHeader>
      <CardContent>
        <ul><ApprovalRow v-for="w in data.submitted" :key="key(w)" :data-week="key(w)" :week="w" :open="open.has(key(w))" @update:open="toggle(w, $event)" @decided="decided(w)" /></ul>
      </CardContent>
    </Card>
    <Card v-if="data.missing.length" class="gap-1">
      <CardHeader>
        <CardTitle>Not submitted</CardTitle>
        <CardDescription>Weeks that are over, or were sent back. If somebody cannot submit theirs, you can approve it as it is.</CardDescription>
      </CardHeader>
      <CardContent>
        <ul><ApprovalRow v-for="w in data.missing" :key="key(w)" :data-week="key(w)" :week="w" :open="open.has(key(w))" @update:open="toggle(w, $event)" @decided="decided(w)" /></ul>
      </CardContent>
    </Card>
    <p v-if="data.beyond" class="text-sm text-muted-foreground">{{ data.beyond === 1 ? '1 more week from your team has' : `${data.beyond} more weeks from your team have` }} time for clients you do not look after, so a manager approves {{ data.beyond === 1 ? 'it' : 'them' }}.</p>
  </div>
</template>
