<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { AccessProfile, CertificateView, ClientUser, InstanceList, InstanceView, Subscription } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useUiStore } from '@/stores/ui'

const ui = useUiStore()
const loading = ref(true)
const busy = ref(false)
const error = ref('')
const instances = ref<InstanceView[]>([])
const profiles = ref<AccessProfile[]>([])
const certificates = ref<CertificateView[]>([])
const users = ref<ClientUser[]>([])
const subscriptions = ref<Subscription[]>([])
const diagnostics = ref<any>(null)

const hostname = typeof window !== 'undefined' ? window.location.hostname : ''
const instance = computed(() => instances.value[0] || null)
const instanceId = computed(() => instance.value?.instance.id || '')
const linkedProfile = computed(() => profiles.value.find((p) => p.instance_ids?.includes(instanceId.value)) || null)
const linkTargetProfile = computed(() => linkedProfile.value || profiles.value.find((p) => p.is_default) || profiles.value[0] || null)
const clientUser = computed(() => users.value.find((u) => u.status !== 'deleted') || null)
const userSubscription = computed(() => subscriptions.value.find((s) => s.status === 'active' && clientUser.value && s.user_id === clientUser.value.id) || subscriptions.value.find((s) => s.status === 'active') || null)

const certForHost = computed(() => certificates.value.find((c) => {
  if (!c.valid || c.origin === 'self_signed') return false
  const sans = (c.sans || []).map((s) => s.toLowerCase())
  return sans.includes(hostname.toLowerCase()) || sans.some((s) => s.startsWith('*.') && hostname.toLowerCase().endsWith(s.slice(1)))
}))

const stepInstance = computed(() => !!instance.value && instance.value.instance.status === 'running')
const stepTLS = computed(() => diagnostics.value?.certificate_trusted || !!certForHost.value)
const stepDNS = computed(() => !!diagnostics.value && !diagnostics.value.dns_error && (diagnostics.value.dns_addresses?.length || 0) > 0)
const stepProfile = computed(() => !!linkedProfile.value)
const stepUser = computed(() => !!clientUser.value)
const stepSubscription = computed(() => !!userSubscription.value)
const stepDiagnostics = computed(() => !!diagnostics.value && (diagnostics.value.checks || []).filter((c: any) => ['listener', 'auth', 'service'].includes(c.id)).every((c: any) => c.status === 'pass'))
const completed = computed(() => [stepTLS, stepDNS, stepInstance, stepProfile, stepUser, stepSubscription].filter(Boolean).length)
const totalSteps = 6

const createUserOpen = ref(false)
const createUserForm = ref({ username: '', displayName: '' })
const createUserError = ref('')
const secretModal = ref(false)
const secretTitle = ref('')
const secretUsername = ref('')
const secretValue = ref('')
const subscriptionLink = ref('')

function copyText(value: string) {
  navigator.clipboard?.writeText(value).then(() => ui.success('Copied')).catch(() => ui.info('Copy unavailable'))
}

async function waitOperation(task: any, timeoutMs = 60000) {
  const deadline = Date.now() + timeoutMs
  while (Date.now() < deadline) {
    const op = await api.get<any>(`/operations/${task.operation_id}`)
    if (['succeeded', 'failed', 'cancelled', 'rolled_back', 'failed_rollback'].includes(op.status)) return op
    await new Promise((resolve) => setTimeout(resolve, 700))
  }
  return null
}

async function loadDiagnostics() {
  diagnostics.value = null
  if (!instanceId.value) return
  try {
    diagnostics.value = await api.get<any>(`/instances/${instanceId.value}/diagnostics`)
  } catch (err) {
    diagnostics.value = { checks: [{ id: 'diagnostics', status: 'fail', title: 'Diagnostics unavailable', detail: errorMessage(err) }] }
  }
}

async function load() {
  loading.value = true; error.value = ''
  try {
    const [inst, prof, certs, us, subs] = await Promise.all([
      api.get<InstanceList>('/instances', { query: { limit: 200 } }),
      api.get<{ items: AccessProfile[] }>('/access-profiles').catch(() => ({ items: [] })),
      api.get<{ items: CertificateView[] }>('/certificates').catch(() => ({ items: [] })),
      api.get<{ items: ClientUser[] }>('/users', { query: { limit: 200 } }).catch(() => ({ items: [] })),
      api.get<{ items: Subscription[] }>('/subscriptions', { query: { limit: 200 } }).catch(() => ({ items: [] })),
    ])
    instances.value = inst.items || []
    profiles.value = prof.items || []
    certificates.value = certs.items || []
    users.value = us.items || []
    subscriptions.value = subs.items || []
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
  await loadDiagnostics()
}

async function createDefaultInstance() {
  busy.value = true; error.value = ''
  try {
    const config = {
      listen: ':24443',
      tls: { sni_guard: 'strict', sans: [hostname] },
      auth: { type: 'http' },
      traffic_stats_port: 29031,
    }
    const created = await api.post<any>('/instances', { name: 'edge', config })
    const id = created.instance.id
    const task = await api.post<any>(`/instances/${id}/config/apply`, { generation: 1 }, { headers: { 'Idempotency-Key': crypto.randomUUID() } })
    const op = await waitOperation(task)
    if (op && op.status !== 'succeeded') throw new Error(op.error_message || `apply operation ${op.status}`)
    ui.success('Instance created and started', 'Default HTTP-callback authentication and trusted certificate selection are applied automatically.')
    await load()
  } catch (err) { error.value = errorMessage(err) } finally { busy.value = false }
}

async function applyAndStartExisting() {
  if (!instance.value) return
  busy.value = true; error.value = ''
  const id = instance.value.instance.id
  try {
    const cfg = await api.get<any>(`/instances/${id}/config/revisions`)
    const generation = cfg.active?.generation || cfg.revisions?.[0]?.generation
    if (instance.value.instance.status !== 'running') {
      if (cfg.active) {
        await api.post(`/instances/${id}/actions/start`, {})
      } else if (generation) {
        const task = await api.post<any>(`/instances/${id}/config/apply`, { generation }, { headers: { 'Idempotency-Key': crypto.randomUUID() } })
        const op = await waitOperation(task)
        if (op && op.status !== 'succeeded') throw new Error(op.error_message || `apply operation ${op.status}`)
      }
    } else if (generation) {
      const task = await api.post<any>(`/instances/${id}/config/apply`, { generation }, { headers: { 'Idempotency-Key': crypto.randomUUID() } })
      const op = await waitOperation(task)
      if (op && op.status !== 'succeeded') throw new Error(op.error_message || `apply operation ${op.status}`)
    }
    ui.success('Instance configuration applied')
    await load()
  } catch (err) { error.value = errorMessage(err) } finally { busy.value = false }
}

async function linkProfile() {
  const p = linkTargetProfile.value
  if (!p || !instanceId.value) return
  busy.value = true; error.value = ''
  try {
    await api.patch(`/access-profiles/${p.id}`, {
      name: p.name, description: p.description, client_template: p.client_template,
      subscription_formats: p.subscription_formats?.length ? p.subscription_formats : ['uri', 'clash', 'singbox', 'json', 'xray', 'singbox-full', 'mihomo'],
      instance_ids: [instanceId.value, ...(p.instance_ids || []).filter((x) => x !== instanceId.value)],
      is_default: p.is_default,
    }, { headers: { 'If-Match': `"${p.version}"` } })
    ui.success('Access profile linked to instance')
    await load()
  } catch (err) { error.value = errorMessage(err) } finally { busy.value = false }
}

function openCreateUser() {
  createUserError.value = ''
  createUserForm.value = { username: '', displayName: '' }
  createUserOpen.value = true
}

async function createUser() {
  createUserError.value = ''
  const username = createUserForm.value.username.trim().toLowerCase()
  if (!/^[a-z0-9][a-z0-9._-]{1,62}[a-z0-9]$/.test(username)) { createUserError.value = 'Username must be 3-64 chars, lowercase letters/digits/._- and start/end alphanumeric.'; return }
  const profile = linkedProfile.value || profiles.value.find((p) => p.is_default) || profiles.value[0]
  if (!profile) { createUserError.value = 'No access profile exists. Complete the profile step first.'; return }
  busy.value = true
  try {
    const result = await api.post<any>('/users', { username, display_name: createUserForm.value.displayName, credential_kind: 'userpass', access_profile_id: profile.id })
    createUserOpen.value = false
    secretTitle.value = 'Client credential (shown once)'
    secretUsername.value = result.user?.username || username
    secretValue.value = result.secret || ''
    secretModal.value = true
    await load()
  } catch (err) { createUserError.value = errorMessage(err) } finally { busy.value = false }
}

async function createSubscription() {
  if (!clientUser.value) return
  busy.value = true; error.value = ''
  try {
    const result = await api.post<any>('/subscriptions', { user_id: clientUser.value.id })
    const token = result.token || ''
    const path = result.url_path || (token ? `/sub/v1/${token}` : '')
    subscriptionLink.value = path ? `${window.location.origin}${path}` : ''
    secretTitle.value = 'Subscription link (token shown once)'
    secretUsername.value = clientUser.value.username
    secretValue.value = subscriptionLink.value || token
    if (!subscriptionLink.value && !token && result.subscription?.id) {
      secretValue.value = `/subscriptions/${result.subscription.id}`
    }
    secretModal.value = true
    await load()
  } catch (err) { error.value = errorMessage(err) } finally { busy.value = false }
}

onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div>
        <h1>Setup wizard</h1>
        <div class="page-subtitle">Install once, then manage everything here. Each step is verified from server state — nothing is marked complete just because a button was clicked.</div>
      </div>
      <div class="row">
        <button type="button" class="btn" :disabled="loading || busy" @click="load">Refresh status</button>
        <router-link to="/instances" class="btn">Instances</router-link>
        <router-link to="/access-profiles" class="btn">Access profiles</router-link>
      </div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <div class="card mb-4">
      <div class="card-body">
        <div class="row-between">
          <div><strong>Onboarding progress:</strong> {{ completed }} / {{ totalSteps }} steps verified</div>
          <AppBadge :tone="completed === totalSteps ? 'success' : 'warning'" :label="completed === totalSteps ? 'Ready for clients' : 'In progress'" />
        </div>
        <div class="progress mt-2"><div class="progress-bar" :style="{ width: `${(completed / totalSteps) * 100}%` }" /></div>
      </div>
    </div>
    <AppSkeleton v-if="loading && !instance" :rows="6" />
    <div v-else class="grid grid-2">
      <div class="card">
        <div class="card-header"><h2>1. Panel TLS &amp; DNS</h2><AppBadge :tone="stepTLS && stepDNS ? 'success' : 'warning'" :label="stepTLS && stepDNS ? 'Verified' : 'Action needed'" /></div>
        <div class="card-body stack-sm">
          <div class="small">Panel hostname: <strong>{{ hostname }}</strong></div>
          <div class="small">Trusted certificate: <strong>{{ stepTLS ? 'available / in use' : 'not yet in use' }}</strong><span v-if="certForHost"> ({{ certForHost.name }}, expires {{ new Date(certForHost.not_after).toLocaleDateString() }})</span></div>
          <div class="small">DNS: <strong v-if="diagnostics">{{ stepDNS ? (diagnostics.dns_addresses || []).join(', ') : (diagnostics.dns_error || 'not resolved') }}</strong><strong v-else>will verify after instance creation</strong></div>
          <div class="alert-banner warning small">Provider/network firewalls cannot be verified from the server. Open TCP 80/443/8443 and your instance UDP port in your VPS provider firewall, then test from an external client.</div>
          <div class="row"><router-link to="/certificates" class="btn btn-sm">Certificates</router-link><router-link to="/firewall" class="btn btn-sm">Local firewall</router-link></div>
        </div>
      </div>

      <div class="card">
        <div class="card-header"><h2>2. Hysteria 2 instance</h2><AppBadge :tone="stepInstance ? 'success' : 'warning'" :label="stepInstance ? 'Running' : (instance ? instance.instance.status : 'Not created')" /></div>
        <div class="card-body stack-sm">
          <template v-if="!instance">
            <p class="small muted">No instance exists. Create a default HTTP-callback instance on UDP :24443 with SAN {{ hostname }}. A trusted certificate in inventory is selected automatically and the default access profile is linked for you.</p>
            <button type="button" class="btn btn-primary" :disabled="busy" @click="createDefaultInstance">{{ busy ? 'Working…' : 'Create default instance' }}</button>
          </template>
          <template v-else>
            <div class="small">Instance: <strong>{{ instance.instance.name }}</strong> · auth: <strong>{{ instance.instance.auth_mode }}</strong> · config gen {{ instance.config?.generation ?? '—' }}</div>
            <div class="row">
              <router-link :to="`/instances/${instance.instance.id}`" class="btn btn-sm">Open instance</router-link>
              <button type="button" class="btn btn-sm" :disabled="busy" @click="applyAndStartExisting">{{ instance.instance.status === 'running' ? 'Apply latest config' : 'Apply & start' }}</button>
            </div>
            <p class="small muted">Apply re-validates the config and automatically chooses a trusted certificate when available. Self-signed pins are managed automatically in subscriptions.</p>
          </template>
        </div>
      </div>

      <div class="card">
        <div class="card-header"><h2>3. Access profile</h2><AppBadge :tone="stepProfile ? 'success' : 'warning'" :label="stepProfile ? 'Linked' : 'Needs linking'" /></div>
        <div class="card-body stack-sm">
          <p class="small muted">Access profiles define the client template, subscription formats and linked instances. The default profile is created/linked automatically with a new instance.</p>
          <div v-if="linkedProfile" class="small">Linked profile: <strong>{{ linkedProfile.name }}</strong> ({{ linkedProfile.subscription_formats?.join(', ') }})</div>
          <div v-else-if="instance && linkTargetProfile" class="row"><button type="button" class="btn btn-primary btn-sm" :disabled="busy" @click="linkProfile">Link profile “{{ linkTargetProfile.name }}”</button></div>
          <div class="row"><router-link to="/access-profiles" class="btn btn-sm">Manage access profiles</router-link></div>
        </div>
      </div>

      <div class="card">
        <div class="card-header"><h2>4. Client user</h2><AppBadge :tone="stepUser ? 'success' : 'warning'" :label="stepUser ? 'Created' : 'Not created'" /></div>
        <div class="card-body stack-sm">
          <div v-if="clientUser" class="small">Client user: <strong>{{ clientUser.username }}</strong> ({{ clientUser.status }})</div>
          <p v-else class="small muted">Create the first client account with a generated userpass credential compatible with HTTP callback authentication.</p>
          <div class="row">
            <button type="button" class="btn btn-primary btn-sm" :disabled="busy || !stepProfile" @click="openCreateUser">Create client user</button>
            <router-link to="/users" class="btn btn-sm">All users</router-link>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-header"><h2>5. Subscription</h2><AppBadge :tone="stepSubscription ? 'success' : 'warning'" :label="stepSubscription ? 'Ready' : 'Not created'" /></div>
        <div class="card-body stack-sm">
          <div v-if="userSubscription" class="small">Active subscription for <strong>{{ clientUser?.username }}</strong> · formats: {{ userSubscription.formats?.join(', ') }}</div>
          <p v-else class="small muted">Generate a subscription for the client user. The full token/link is shown once and can then be viewed/downloaded from Subscription detail.</p>
          <div class="row">
            <button type="button" class="btn btn-primary btn-sm" :disabled="busy || !stepUser" @click="createSubscription">Generate subscription</button>
            <router-link v-if="userSubscription" :to="`/subscriptions/${userSubscription.id}`" class="btn btn-sm">Open subscription</router-link>
            <router-link to="/subscriptions" class="btn btn-sm">All subscriptions</router-link>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-header"><h2>6. Connectivity diagnostics</h2><AppBadge :tone="stepDiagnostics ? 'success' : 'warning'" :label="stepDiagnostics ? 'Core checks pass' : 'Review checks'" /></div>
        <div class="card-body stack-sm">
          <div v-if="!diagnostics" class="small muted">Create an instance to run diagnostics.</div>
          <template v-else>
            <div v-for="check in diagnostics.checks" :key="check.id" class="diag-row">
              <div class="row-between">
                <span class="strong small">{{ check.title }}</span>
                <AppBadge :tone="check.status === 'pass' ? 'success' : (check.status === 'fail' ? 'danger' : 'warning')" :label="check.status" />
              </div>
              <div class="small muted">{{ check.detail }}</div>
              <div v-if="check.action" class="small">→ {{ check.action }}</div>
            </div>
            <div class="row">
              <button type="button" class="btn btn-sm" :disabled="busy" @click="loadDiagnostics">Re-run diagnostics</button>
              <router-link v-if="instance" :to="`/instances/${instance.instance.id}`" class="btn btn-sm">Instance diagnostics &amp; logs</router-link>
            </div>
          </template>
        </div>
      </div>
    </div>

    <AppModal :open="createUserOpen" title="Create first client user" size="md" @close="createUserOpen = false">
      <div v-if="createUserError" class="alert-banner danger mb-3">{{ createUserError }}</div>
      <div class="form-grid">
        <div class="form-field"><label for="ob-user">Username</label><input id="ob-user" v-model="createUserForm.username" class="input" placeholder="e.g. ali" maxlength="64" /></div>
        <div class="form-field"><label for="ob-name">Display name (optional)</label><input id="ob-name" v-model="createUserForm.displayName" class="input" maxlength="200" /></div>
      </div>
      <p class="small muted mt-2">Uses the default/linked access profile and generated userpass credential. The password is shown once after creation.</p>
      <template #footer><button type="button" class="btn" @click="createUserOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="busy" @click="createUser">Create user</button></template>
    </AppModal>

    <AppModal :open="secretModal" :title="secretTitle" size="md" @close="secretModal = false">
      <div class="alert-banner warning mb-3"><strong>Shown only once.</strong> Store it securely now; it cannot be retrieved again.</div>
      <dl class="kv-list"><dt>Username</dt><dd class="mono">{{ secretUsername }}</dd><dt>Secret / Link</dt><dd class="mono break-all">{{ secretValue }}</dd></dl>
      <template #footer><button type="button" class="btn" @click="copyText(secretValue)">Copy</button><button type="button" class="btn btn-primary" @click="secretModal = false; secretValue = ''">I stored it securely</button></template>
    </AppModal>
  </div>
</template>

<style scoped>
.progress { height: 8px; background: var(--color-border); border-radius: 999px; overflow: hidden; }
.progress-bar { height: 100%; background: var(--color-primary, #2563eb); transition: width 0.2s ease; }
.diag-row { border-bottom: 1px solid var(--color-border); padding: 8px 0; }
.break-all { word-break: break-all; }
</style>
