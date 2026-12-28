<script setup lang="ts">
import { CircleAlertIcon, DownloadIcon, UploadIcon } from '@lucide/vue'
import { computed, reactive, ref, useTemplateRef, watch } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { toast } from 'vue-sonner'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api, useAction, useLoad } from '../api'
import AppDialog from '../components/AppDialog.vue'
import AppSelect from '../components/AppSelect.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import CopyField from '../components/CopyField.vue'
import ErrorNote from '../components/ErrorNote.vue'
import FormField from '../components/FormField.vue'
import PageHeader from '../components/PageHeader.vue'
import SwitchField from '../components/SwitchField.vue'
import TextField from '../components/TextField.vue'
import { longDate } from '../format'
import type { AuthPanel, AuthSettings, Team } from '../types'

// Everything is one set of settings, saved together. Tokens and team links
// take effect at once, so they never touch what is being typed.
const form = ref<AuthSettings>()
const domains = ref('')
const saved = ref('')
const body = (): AuthSettings => ({ ...form.value!, domains: domains.value.split(/[\s,;]+/).filter(Boolean) })
const changed = computed(() => !!form.value && JSON.stringify(body()) !== saved.value)

const { data: panel, error: loadError, reload } = useLoad(async () => {
  const [p, teams] = await Promise.all([api.get<AuthPanel>('/auth'), api.get<Team[]>('/teams')])
  if (!form.value) {
    const { password, passkeys, codes, create, oidc, saml, scim } = p
    form.value = { password, passkeys, codes, domains: p.domains, create, oidc: { ...oidc, secret: '' }, saml: { ...saml }, scim }
    domains.value = p.domains.join(', ')
    saved.value = JSON.stringify(body())
  }
  return { ...p, teams }
})

const { busy, error, run } = useAction()
const save = () =>
  run(async () => {
    await api.put('/auth', body())
    form.value = undefined
    await reload()
    toast.success('Authentication settings saved')
  })
function discard() {
  form.value = undefined
  error.value = ''
  void reload()
}

const tab = ref('methods')
const leaving = ref(false)
let leave: ((go: boolean) => void) | undefined
onBeforeRouteLeave(() => {
  if (!changed.value) return true
  leaving.value = true
  return new Promise<boolean>((resolve) => (leave = resolve))
})

const codes = computed(() => [
  { value: 'off' as const, label: 'Off', hint: 'A password is enough.' },
  { value: 'optional' as const, label: 'Optional', hint: 'People can turn them on for themselves.', disabled: !panel.value?.hasKey },
  { value: 'required' as const, label: 'Required', hint: 'Anyone using a password must set up an app when they next sign in.', disabled: !panel.value?.hasKey },
])

const file = useTemplateRef<HTMLInputElement>('file')
async function readFile() {
  const chosen = file.value?.files?.[0]
  if (chosen) form.value!.saml.metadata = await chosen.text()
  file.value!.value = ''
}

const token = reactive({ asking: false, open: false, secret: '' })
const makeToken = async () => {
  token.secret = (await api.post<{ secret: string }>('/auth/scim-token')).secret
  token.open = true
}
watch(() => token.open, (open) => open || reload())
const linkAction = useAction()
const linkGroup = async (id: number, teamId: number | null) => {
  if (await linkAction.run(() => api.put(`/auth/groups/${id}`, { teamId }))) toast.success(teamId ? 'Group linked to the team' : 'Group unlinked')
  await reload()
}
const teamChoices = computed(() => [{ value: null, label: 'No team' }, ...(panel.value?.teams ?? []).map((t) => ({ value: t.id as number | null, label: t.name }))])
</script>

<template>
  <PageHeader title="Authentication" />
  <ErrorNote :message="loadError" />
  <form v-if="panel && form" class="max-w-3xl" @submit.prevent="save">
    <Alert v-if="!panel.hasKey" class="mb-4">
      <CircleAlertIcon />
      <AlertTitle>Codes and OpenID Connect need a secret key</AlertTitle>
      <AlertDescription>Set <code>HOURSETTLE_SECRET_KEY</code> on the server and restart it. It encrypts the secrets these store. Everything else works without it.</AlertDescription>
    </Alert>
    <Tabs v-model="tab">
      <TabsList class="mb-2 max-w-full justify-start overflow-x-auto">
        <TabsTrigger value="methods">Passwords and passkeys</TabsTrigger>
        <TabsTrigger value="oidc">SSO<Badge v-if="form.oidc.on" variant="secondary">On</Badge></TabsTrigger>
        <TabsTrigger value="saml">SAML<Badge v-if="form.saml.on" variant="secondary">On</Badge></TabsTrigger>
        <TabsTrigger value="scim">SCIM<Badge v-if="form.scim" variant="secondary">On</Badge></TabsTrigger>
      </TabsList>

      <TabsContent value="methods">
        <Card>
          <CardContent class="space-y-5">
            <SwitchField v-model="form.password" label="Passwords" hint="To turn these off, first sign in with SSO or SAML yourself. That proves it works." />
            <FormField v-slot="{ id }" label="Authenticator codes" hint="Six digits from an app, asked for after a password. People set it up by scanning a QR code.">
              <AppSelect :id="id" v-model="form.codes" :options="codes" class="sm:max-w-60" />
            </FormField>
            <SwitchField v-model="form.passkeys" label="Passkeys" :hint="panel.hasName ? 'People sign in with a fingerprint, face or device PIN. No code is needed.' : 'These need HOURSETTLE_URL to be a name such as hours.example.com, not a number.'" :disabled="!panel.hasName" />
          </CardContent>
        </Card>
      </TabsContent>

      <TabsContent value="oidc">
        <Card>
          <CardHeader>
            <CardTitle>OpenID Connect</CardTitle>
            <CardDescription>Works with Google Workspace, Microsoft Entra ID, Okta, Auth0, Keycloak and others.</CardDescription>
          </CardHeader>
          <CardContent class="space-y-5">
            <SwitchField v-model="form.oidc.on" label="Sign in with OpenID Connect" :disabled="!panel.hasKey && !form.oidc.on" />
            <CopyField label="Redirect address" :value="panel.urls.oidcRedirect" hint="Give this to your identity provider when you register Hoursettle." />
            <TextField v-model="form.oidc.issuer" label="Issuer" placeholder="https://login.example.com" hint="From your provider. For Microsoft, use the address with your own tenant ID in it." :required="form.oidc.on" />
            <div class="grid gap-5 sm:grid-cols-2">
              <TextField v-model="form.oidc.clientId" label="Client ID" autocomplete="off" :required="form.oidc.on" />
              <TextField v-model="form.oidc.secret" label="Client secret" type="password" autocomplete="off" :placeholder="panel.hasOidcSecret ? 'Saved. Type to replace it' : ''" :disabled="!panel.hasKey" />
            </div>
            <TextField v-model="form.oidc.name" label="Name on the button" hint="Such as Google or Microsoft." maxlength="40" class="sm:max-w-60" />
          </CardContent>
        </Card>
      </TabsContent>

      <TabsContent value="saml">
        <Card>
          <CardHeader>
            <CardTitle>SAML 2.0</CardTitle>
            <CardDescription>For identity providers that use SAML. People start from the Hoursettle sign-in page.</CardDescription>
          </CardHeader>
          <CardContent class="space-y-5">
            <SwitchField v-model="form.saml.on" label="Sign in with SAML" />
            <CopyField label="Entity ID" :value="panel.urls.samlEntity" />
            <CopyField label="Answer address (ACS URL)" :value="panel.urls.samlAnswer" />
            <Button type="button" variant="outline" size="sm" as-child><a href="/api/sso/saml/metadata" download="hoursettle-metadata.xml"><DownloadIcon />Download as metadata</a></Button>
            <div class="space-y-2">
              <TextField v-model="form.saml.metadata" label="Your provider's metadata" multiline spellcheck="false" class="max-h-48 min-h-28 font-mono text-xs" placeholder="<EntityDescriptor …>" hint="Paste the XML, or choose the file." :required="form.saml.on" />
              <input ref="file" type="file" accept=".xml,text/xml,application/xml" class="hidden" @change="readFile" />
              <Button type="button" variant="outline" size="sm" @click="file?.click()"><UploadIcon />Choose file</Button>
            </div>
            <TextField v-model="form.saml.name" label="Name on the button" maxlength="40" class="sm:max-w-60" />
          </CardContent>
        </Card>
      </TabsContent>

      <TabsContent value="scim" class="space-y-4">
        <Card>
          <CardHeader>
            <CardTitle>SCIM 2.0</CardTitle>
            <CardDescription>Your identity provider adds people, updates them, and turns their accounts off when they leave.</CardDescription>
          </CardHeader>
          <CardContent class="space-y-5">
            <SwitchField v-model="form.scim" label="Accept changes over SCIM" :hint="panel.scimTokenAt ? undefined : 'Create a token first.'" :disabled="!panel.scimTokenAt && !form.scim" />
            <CopyField label="Address" :value="panel.urls.scim" />
            <div class="flex flex-wrap items-center justify-between gap-3">
              <div>
                <p class="font-medium">Token</p>
                <p class="text-muted-foreground">{{ panel.scimTokenAt ? `Created ${longDate(panel.scimTokenAt.slice(0, 10))}` : 'None yet' }}</p>
              </div>
              <Button type="button" variant="outline" size="sm" @click="token.asking = true">{{ panel.scimTokenAt ? 'Replace token' : 'Create token' }}</Button>
            </div>
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>Groups</CardTitle>
            <CardDescription>Link a group to a team, and the group decides who is on it.</CardDescription>
          </CardHeader>
          <CardContent>
            <ErrorNote class="mb-3" :message="linkAction.error.value" />
            <Table v-if="panel.groups.length">
              <TableHeader><TableRow><TableHead class="pl-0">Group</TableHead><TableHead>People</TableHead><TableHead>Team</TableHead></TableRow></TableHeader>
              <TableBody>
                <TableRow v-for="g in panel.groups" :key="g.id">
                  <TableCell class="pl-0 font-medium">{{ g.name }}</TableCell>
                  <TableCell>{{ g.members.length }}</TableCell>
                  <TableCell><AppSelect :model-value="g.teamId" :options="teamChoices" size="sm" class="w-44" :aria-label="`Team for ${g.name}`" @update:model-value="linkGroup(g.id, $event ?? null)" /></TableCell>
                </TableRow>
              </TableBody>
            </Table>
            <p v-else class="text-muted-foreground">Groups appear here once your identity provider sends them.</p>
          </CardContent>
        </Card>
      </TabsContent>

      <!-- SSO, SAML and SCIM share these, so they show with each. -->
      <Card v-if="tab !== 'methods'" class="mt-2">
        <CardHeader>
          <CardTitle>Who can join this way</CardTitle>
          <CardDescription>Shared by SSO, SAML and SCIM. Invites work for any address.</CardDescription>
        </CardHeader>
        <CardContent class="space-y-5">
          <TextField v-model="domains" label="Email domains" placeholder="example.com" hint="Separate more than one with commas." />
          <SwitchField v-model="form.create" label="Create accounts on first sign-in" hint="New people become members with no team. When off, invite them or add them over SCIM first." />
        </CardContent>
      </Card>
    </Tabs>

    <div class="sticky bottom-0 mt-2 space-y-3 bg-background py-3">
      <ErrorNote :message="error" />
      <div class="flex items-center gap-2">
        <Button :disabled="busy || !changed">Save changes</Button>
        <Button v-if="changed" type="button" variant="ghost" :disabled="busy" @click="discard">Discard</Button>
      </div>
    </div>
  </form>

  <ConfirmDialog
    v-model:open="token.asking"
    :title="panel?.scimTokenAt ? 'Replace the SCIM token?' : 'Create a SCIM token?'"
    :description="panel?.scimTokenAt ? 'The old one stops working at once. Your identity provider needs the new one to keep people up to date.' : 'Anyone with it can add and remove people, so give it only to your identity provider.'"
    :confirm="panel?.scimTokenAt ? 'Replace token' : 'Create token'"
    :action="makeToken"
  />
  <AppDialog v-model:open="token.open" title="SCIM token" description="Paste this into your identity provider now. It is not shown again.">
    <CopyField label="Token" :value="token.secret" />
    <Button @click="token.open = false">Done</Button>
  </AppDialog>
  <ConfirmDialog v-model:open="leaving" title="Leave without saving?" description="Your changes to authentication will be lost." confirm="Leave" destructive :action="async () => leave?.(true)" @update:open="$event || leave?.(false)" />
</template>
