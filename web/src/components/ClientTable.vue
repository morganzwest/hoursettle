<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { roughMoney, shortDate } from '../format'
import type { ClientCard, Team } from '../types'
import ClientFlags from './ClientFlags.vue'
import HoursBar from './HoursBar.vue'
import OwnerSelect from './OwnerSelect.vue'

// Given a team, the table says who on it looks after each client.
const props = defineProps<{ clients: ClientCard[]; team?: Team | null; contacts?: boolean }>()
const emit = defineEmits<{ changed: [] }>()
const router = useRouter()
const money = computed(() => props.clients.some((c) => c.monthlyValuePence !== undefined))
const owners = (c: ClientCard) => c.teams.flatMap((t) => t.ownerName || []).join(', ')
const assigned = (c: ClientCard) => c.teams.find((t) => t.teamId === props.team?.id)
</script>

<template>
  <Table>
    <TableHeader>
      <TableRow>
        <TableHead>Client</TableHead>
        <TableHead v-if="contacts" class="max-wide:hidden">Contact</TableHead>
        <TableHead class="max-lg:hidden">Looked after by</TableHead>
        <TableHead>Hours now</TableHead>
        <TableHead class="max-md:hidden">Attention</TableHead>
        <TableHead :class="contacts ? 'max-xl:hidden' : 'max-2xl:hidden'">Last worked</TableHead>
        <TableHead v-if="money" class="text-right max-lg:hidden">Monthly fees</TableHead>
      </TableRow>
    </TableHeader>
    <TableBody>
      <TableRow v-for="c in clients" :key="c.id" class="cursor-pointer" :class="{ 'opacity-60': !c.active }" @click="router.push(`/clients/${c.id}`)">
        <TableCell class="max-w-72 whitespace-normal max-md:wrap-anywhere md:min-w-28 md:wrap-break-word">
          <RouterLink :to="`/clients/${c.id}`" class="font-medium hover:underline" @click.stop>{{ c.name }}</RouterLink>
          <ClientFlags :flags="c.flags" class="mt-1 md:hidden" />
        </TableCell>
        <TableCell v-if="contacts" class="max-w-56 truncate text-muted-foreground max-wide:hidden">{{ c.contactName }}</TableCell>
        <TableCell class="max-lg:hidden" @click.stop>
          <OwnerSelect v-if="team && assigned(c)" :client="c" :assigned="assigned(c)!" :team="team" @changed="emit('changed')" />
          <span v-else class="block max-w-56 whitespace-normal" :class="{ 'text-muted-foreground': !owners(c) }" :title="c.teams.map((t) => `${t.name}: ${t.ownerName || 'nobody yet'}`).join('\n')">
            {{ owners(c) || c.teams.map((t) => t.name).join(', ') || 'No team yet' }}
          </span>
        </TableCell>
        <TableCell>
          <HoursBar v-if="c.limited" :used="c.usedMinutes" :allowed="c.allowedMinutes" :extra="c.extraMinutes" compact />
          <span v-if="c.limits > 1" class="block text-xs text-muted-foreground">and {{ c.limits - 1 }} more</span>
          <span v-if="!c.limited" class="text-xs text-muted-foreground">{{ c.agreements ? 'No set hours' : '' }}</span>
        </TableCell>
        <TableCell class="max-md:hidden"><ClientFlags :flags="c.flags" /></TableCell>
        <TableCell class="text-muted-foreground" :class="contacts ? 'max-xl:hidden' : 'max-2xl:hidden'">{{ c.lastWorkedOn ? shortDate(c.lastWorkedOn) : 'Not yet' }}</TableCell>
        <TableCell v-if="money" class="text-right max-lg:hidden" :class="{ 'text-muted-foreground': !c.monthlyValuePence }">{{ c.monthlyValuePence ? roughMoney(c.monthlyValuePence) : 'None' }}</TableCell>
      </TableRow>
    </TableBody>
  </Table>
</template>
