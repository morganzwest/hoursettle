<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { Badge } from '@/components/ui/badge'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { roughMoney, shortDate } from '../format'
import type { ClientCard, Team } from '../types'
import ClientFlags from './ClientFlags.vue'
import HoursBar from './HoursBar.vue'
import OwnerSelect from './OwnerSelect.vue'

// Given a team, the table says who on it looks after each client.
const props = defineProps<{ clients: ClientCard[]; team?: Team | null }>()
const emit = defineEmits<{ changed: [] }>()
const router = useRouter()
const money = computed(() => props.clients.some((c) => c.monthlyValuePence !== undefined))
const assigned = (c: ClientCard) => c.teams.find((t) => t.teamId === props.team?.id)
</script>

<template>
  <Table>
    <TableHeader>
      <TableRow>
        <TableHead>Client</TableHead>
        <TableHead class="max-lg:hidden">Looked after by</TableHead>
        <TableHead>Hours now</TableHead>
        <TableHead class="max-md:hidden">Attention</TableHead>
        <TableHead class="max-md:hidden">Last worked</TableHead>
        <TableHead v-if="money" class="text-right max-md:hidden">Monthly fees</TableHead>
      </TableRow>
    </TableHeader>
    <TableBody>
      <TableRow v-for="c in clients" :key="c.id" class="cursor-pointer" :class="{ 'opacity-60': !c.active }" @click="router.push(`/clients/${c.id}`)">
        <TableCell class="py-3 whitespace-normal">
          <RouterLink :to="`/clients/${c.id}`" class="font-medium hover:underline" @click.stop>{{ c.name }}</RouterLink>
          <p v-if="c.contactName || !c.active" class="text-xs text-muted-foreground">{{ c.active ? c.contactName : 'Archived' }}</p>
          <ClientFlags :flags="c.flags" class="mt-1 md:hidden" />
        </TableCell>
        <TableCell class="max-lg:hidden" @click.stop>
          <OwnerSelect v-if="team && assigned(c)" :client="c" :assigned="assigned(c)!" :team="team" @changed="emit('changed')" />
          <span v-else-if="c.teams.length" class="flex flex-wrap gap-1">
            <Badge v-for="t in c.teams" :key="t.teamId" variant="secondary">{{ t.name }}{{ t.ownerName ? `: ${t.ownerName.split(' ')[0]}` : '' }}</Badge>
          </span>
          <span v-else class="text-muted-foreground">No team yet</span>
        </TableCell>
        <TableCell class="w-48 min-w-36">
          <HoursBar v-if="c.allowedMinutes" :used="c.usedMinutes" :allowed="c.allowedMinutes" compact />
          <span v-else class="text-xs text-muted-foreground">{{ c.agreements ? 'No set hours' : '' }}</span>
        </TableCell>
        <TableCell class="max-md:hidden"><ClientFlags :flags="c.flags" /></TableCell>
        <TableCell class="text-muted-foreground max-md:hidden">{{ c.lastWorkedOn ? shortDate(c.lastWorkedOn) : 'Not yet' }}</TableCell>
        <TableCell v-if="money" class="text-right max-md:hidden" :class="{ 'text-muted-foreground': !c.monthlyValuePence }">{{ c.monthlyValuePence ? roughMoney(c.monthlyValuePence) : 'None' }}</TableCell>
      </TableRow>
    </TableBody>
  </Table>
</template>
