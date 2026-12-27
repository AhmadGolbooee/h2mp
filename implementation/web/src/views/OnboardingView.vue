<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { AccessProfile, CertificateView, ClientUser, DomainConfigurationView, FirewallPortReport, InstanceList, InstanceView, OperationAccepted, ServerInfo, Subscription } from '@/api/types'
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
const domainConfig = ref<DomainConfigurationView | null>(null)
const firewallReport = ref<FirewallPortReport | null>(null)
const servers = ref<ServerInfo[]>([])
const selectableServers = computed(() => servers.value.filter((s) => s.status !== 'revoked' && s.status !== 'decommissioned'))
function defaultServerId() {
  const list = selectableServers.value
  const local = list.find((s) => s.kind === 'local')
  if (local) return local.server_id
  const online = list.find((s) => s.status === 'online')
  return (online || list[0])?.server_id || ''
}

const hostname = typeof window !== 'undefined' ? window.location.hostname : ''
const apexDomain = computed(() => domainConfig.value?.apex_domain || hostname)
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
const stepDependencies = computed(() => !!diagnostics.value && (diagnostics.value.checks || []).filter((c: any) => ['ech', 'ech_certificate', 'ech_dns', 'obfs', 'hopping'].includes(c.id)).every((c: any) => c.status !== 'fail'))
const stepProfile = computed(() => !!linkedProfile.value)
const stepUser = computed(() => !!clientUser.value)
const stepSubscription = computed(() => !!userSubscription.value)
const stepDiagnostics = computed(() => !!diagnostics.value && (diagnostics.value.checks || []).filter((c: any) => ['listener', 'auth', 'service'].includes(c.id)).every((c: any) => c.status === 'pass'))
const completed = computed(() => [stepTLS, stepDNS, stepInstance, stepDependencies, stepProfile, stepUser, stepSubscription].filter(Boolean).length)
const totalSteps = 7

const form = ref({
  name: 'edge',
  server_id: '',
  listen: ':443',
  sni_guard: 'strict',
  sans: '',
  ech_enabled: false,
  ech_public_name: '',
  ech_config_id: -1,
  ech_max_name_length: 0,
  ech_aeads: 'aes-128-gcm',
  ech_key_pem: '',
  client_ca_pem: '',
  auth_type: 'http',
  auth_password: '',
  auth_userpass: '',
  obfs_type: 'none',
  obfs_password: '',
  obfs_min_packet_size: 512,
  obfs_max_packet_size: 1200,
  congestion_type: 'bbr',
  congestion_bbr_profile: 'standard',
  bandwidth_up_mbps: 0,
  bandwidth_down_mbps: 0,
  bandwidth_disable_loss_compensation: false,
  ignore_client_bandwidth: false,
  traffic_stats_port: 29031,
  hopping_enabled: false,
  hopping_port_set: '443,8443,2053-2096',
  hopping_interval_mode: 'fixed',
  hopping_interval_seconds: 30,
  hopping_min_interval_seconds: 15,
  hopping_max_interval_seconds: 45,
})
const formError = ref('')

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

function randomSecret(bytes = 24) {
  const buf = new Uint8Array(bytes)
  crypto.getRandomValues(buf)
  return Array.from(buf).map((b) => b.toString(16).padStart(2, '0')).join('')
}

function applyDomainDefaults() {
  if (!form.value.sans.trim()) form.value.sans = apexDomain.value
  if (!form.value.ech_public_name.trim()) form.value.ech_public_name = apexDomain.value
}

function onObfsTypeChange() {
  if (form.value.obfs_type !== 'none' && !form.value.obfs_password.trim()) {
    form.value.obfs_password = randomSecret(24)
  }
}

function onAuthTypeChange() {
  if (form.value.auth_type === 'password' && !form.value.auth_password.trim()) {
    form.value.auth_password = randomSecret(24)
  }
}

function buildInterfaceConfig() {
  const sans = form.value.sans.split(',').map((s) => s.trim()).filter(Boolean)
  if (!sans.length) throw new Error('At least one TLS SAN is required (normally the configuration/apex domain).')
  const listen = form.value.listen.trim()
  const match = /^(.+):(\d+)$/.exec(listen)
  if (!match) throw new Error('Listen address must be host:port (for example :443 or 0.0.0.0:24443).')
  const listenPort = Number(match[2])
  if (!Number.isInteger(listenPort) || listenPort < 1 || listenPort > 65535) throw new Error('Listen UDP port must be 1-65535.')
  const statsPort = Number(form.value.traffic_stats_port)
  if (!Number.isInteger(statsPort) || statsPort < 1024 || statsPort > 65535) throw new Error('Traffic stats port must be 1024-65535 (loopback only).')
  const tls: any = { sni_guard: form.value.sni_guard, sans }
  if (form.value.client_ca_pem.trim()) tls.client_ca_pem = form.value.client_ca_pem.trim()
  if (form.value.ech_enabled) {
    const publicName = form.value.ech_public_name.trim().toLowerCase()
    if (!publicName || !publicName.includes('.')) throw new Error('ECH public name must be a DNS name (default: configuration/apex domain).')
    const aeads = form.value.ech_aeads.split(',').map((s) => s.trim()).filter(Boolean)
    tls.ech = {
      enabled: true,
      public_name: publicName,
      max_name_length: Number(form.value.ech_max_name_length) || 0,
      aeads,
    }
    if (Number(form.value.ech_config_id) >= 0) tls.ech.config_id = Number(form.value.ech_config_id)
    if (form.value.ech_key_pem.trim()) tls.ech.key_pem = form.value.ech_key_pem.trim()
    // Empty key_pem intentionally asks the platform to generate a fresh ECH
    // key; the public ECHConfigList is derived and distributed automatically.
  }
  let auth: any
  if (form.value.auth_type === 'http') {
    auth = { type: 'http' }
  } else if (form.value.auth_type === 'password') {
    if (form.value.auth_password.length < 8) throw new Error('Static password must be at least 8 characters.')
    auth = { type: 'password', password: form.value.auth_password }
  } else {
    const map: Record<string, string> = {}
    for (const line of form.value.auth_userpass.split('\n')) {
      const trimmed = line.trim()
      if (!trimmed) continue
      const idx = trimmed.indexOf(':')
      if (idx <= 0) throw new Error('Userpass lines must be username:password (password >= 8 characters).')
      map[trimmed.slice(0, idx).trim().toLowerCase()] = trimmed.slice(idx + 1)
    }
    if (!Object.keys(map).length) throw new Error('Userpass authentication requires at least one username:password line.')
    auth = { type: 'userpass', userpass: map }
  }
  const out: any = { listen, tls, auth, traffic_stats_port: statsPort }
  if (form.value.obfs_type !== 'none') {
    const password = form.value.obfs_password.trim()
    if (password.length < 8) throw new Error('Obfuscation password must be at least 8 characters (auto-generated when empty).')
    out.obfs = { type: form.value.obfs_type, password }
    if (form.value.obfs_type === 'gecko') {
      const min = Number(form.value.obfs_min_packet_size)
      const max = Number(form.value.obfs_max_packet_size)
      if (!Number.isInteger(min) || !Number.isInteger(max) || min < 1 || max < min || max > 2048) throw new Error('Gecko packet sizes must satisfy 1 <= min <= max <= 2048.')
      out.obfs.min_packet_size = min
      out.obfs.max_packet_size = max
    }
  }
  out.congestion = { type: form.value.congestion_type }
  if (form.value.congestion_type === 'bbr') out.congestion.bbr_profile = form.value.congestion_bbr_profile
  const up = Number(form.value.bandwidth_up_mbps) || 0
  const down = Number(form.value.bandwidth_down_mbps) || 0
  if (up < 0 || down < 0 || up > 100000 || down > 100000) throw new Error('Bandwidth limits must be 0-100000 Mbps.')
  if (up > 0 || down > 0 || form.value.bandwidth_disable_loss_compensation) {
    if (up === 0 && down === 0) throw new Error('Bandwidth limits require up_mbps or down_mbps when loss compensation is configured.')
    out.bandwidth = { up_mbps: up, down_mbps: down, disable_loss_compensation: !!form.value.bandwidth_disable_loss_compensation }
  }
  out.ignore_client_bandwidth = !!form.value.ignore_client_bandwidth
  if (form.value.hopping_enabled) {
    const portSet = form.value.hopping_port_set.trim()
    if (!/^[0-9,\-\s]+$/.test(portSet) || !portSet) throw new Error('Hopping port set must contain UDP ports/ranges like 443,8443,2053-2096.')
    if (form.value.hopping_interval_mode === 'fixed') {
      const sec = Number(form.value.hopping_interval_seconds)
      if (!Number.isInteger(sec) || sec < 5 || sec > 86400) throw new Error('Hopping fixed interval must be 5-86400 seconds.')
    } else {
      const min = Number(form.value.hopping_min_interval_seconds)
      const max = Number(form.value.hopping_max_interval_seconds)
      if (!Number.isInteger(min) || !Number.isInteger(max) || min < 5 || max < min || max > 86400) throw new Error('Hopping random interval must satisfy 5 <= min <= max <= 86400.')
    }
  }
  return out
}

function reconcileTask(id: string | undefined, status: string | undefined): OperationAccepted | null {
  return id ? { operation_id: id, status: status || '' } : null
}

async function waitOperation(task: OperationAccepted, timeoutMs = 90000) {
  const deadline = Date.now() + timeoutMs
  while (Date.now() < deadline) {
    const op = await api.get<any>(`/operations/${task.operation_id}`)
    if (['succeeded', 'failed', 'cancelled', 'rolled_back', 'failed_rollback'].includes(op.status)) return op
    await new Promise((resolve) => setTimeout(resolve, 700))
  }
  return null
}

async function loadFirewallReport(serverId: string) {
  if (!serverId) return
  try { firewallReport.value = await api.get<FirewallPortReport>('/firewall/reconciliation', { query: { server_id: serverId } }) }
  catch { firewallReport.value = null }
}

async function loadDiagnostics() {
  diagnostics.value = null
  if (!instanceId.value) return
  try {
    diagnostics.value = await api.get<any>(`/instances/${instanceId.value}/diagnostics`)
    await loadFirewallReport(instance.value?.instance.server_id || '')
  } catch (err) {
    diagnostics.value = { checks: [{ id: 'diagnostics', status: 'fail', title: 'Diagnostics unavailable', detail: errorMessage(err) }] }
  }
}

async function load() {
  loading.value = true; error.value = ''
  try {
    const [inst, prof, certs, us, subs, dom, srvs] = await Promise.all([
      api.get<InstanceList>('/instances', { query: { limit: 200 } }),
      api.get<{ items: AccessProfile[] }>('/access-profiles').catch(() => ({ items: [] })),
      api.get<{ items: CertificateView[] }>('/certificates').catch(() => ({ items: [] })),
      api.get<{ items: ClientUser[] }>('/users', { query: { limit: 200 } }).catch(() => ({ items: [] })),
      api.get<{ items: Subscription[] }>('/subscriptions', { query: { limit: 200 } }).catch(() => ({ items: [] })),
      api.get<DomainConfigurationView>('/domains/configuration').catch(() => null),
      api.get<{ items: ServerInfo[] }>('/servers').catch(() => ({ items: [] })),
    ])
    instances.value = inst.items || []
    profiles.value = prof.items || []
    certificates.value = certs.items || []
    users.value = us.items || []
    subscriptions.value = subs.items || []
    domainConfig.value = dom
    servers.value = srvs.items || []
    if (!form.value.server_id) form.value.server_id = defaultServerId()
    applyDomainDefaults()
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
  await loadDiagnostics()
}

async function createInterfaceAndDependencies() {
  formError.value = ''; error.value = ''; busy.value = true
  let createdInstanceId = ''
  try {
    if (!form.value.server_id) throw new Error('Select a target server. On a Control Plane-only panel, enroll a Remote Node from Servers & agents first.')
    const config = buildInterfaceConfig()
    const created = await api.post<any>('/instances', { name: form.value.name.trim(), server_id: form.value.server_id, config })
    createdInstanceId = created.instance.id
    const task = await api.post<OperationAccepted>(`/instances/${createdInstanceId}/config/apply`, { generation: 1 }, { headers: { 'Idempotency-Key': crypto.randomUUID() } })
    const op = await waitOperation(task)
    if (!op || op.status !== 'succeeded') throw new Error(op?.error_message || `config apply operation ${op?.status || 'timed out'}`)
    // Ensure the default/linked access profile includes this Interface.
    let profileList = profiles.value
    try { profileList = (await api.get<{ items: AccessProfile[] }>('/access-profiles')).items || [] } catch { /* keep prior */ }
    const profile = profileList.find((p) => p.is_default) || profileList[0]
    if (profile && !(profile.instance_ids || []).includes(createdInstanceId)) {
      await api.patch(`/access-profiles/${profile.id}`, {
        name: profile.name, description: profile.description, client_template: profile.client_template,
        subscription_formats: profile.subscription_formats?.length ? profile.subscription_formats : ['uri', 'clash', 'singbox', 'json', 'xray', 'singbox-full', 'mihomo'],
        instance_ids: [createdInstanceId, ...(profile.instance_ids || []).filter((x) => x !== createdInstanceId)],
        is_default: profile.is_default,
      }, { headers: { 'If-Match': `"${profile.version}"` } })
    }
    if (form.value.hopping_enabled) {
      const body: any = {
        name: `${form.value.name.trim()}-hopping`, instance_id: createdInstanceId,
        port_set: form.value.hopping_port_set.trim(), interval_mode: form.value.hopping_interval_mode, enabled: true,
      }
      if (form.value.hopping_interval_mode === 'fixed') body.interval_seconds = Number(form.value.hopping_interval_seconds)
      else { body.min_interval_seconds = Number(form.value.hopping_min_interval_seconds); body.max_interval_seconds = Number(form.value.hopping_max_interval_seconds) }
      const hp = await api.post<any>('/hopping-profiles', body)
      const hoppingProfileId = hp.id
      const hopTask = await api.post<OperationAccepted>(`/hopping-profiles/${hoppingProfileId}/apply`, { confirm: true }, { headers: { 'Idempotency-Key': crypto.randomUUID() } })
      const hopOp = await waitOperation(hopTask, 120000)
      if (!hopOp || hopOp.status !== 'succeeded') throw new Error(hopOp?.error_message || `hopping apply operation ${hopOp?.status || 'timed out'}`)
    }
    // Reconcile managed firewall rules from actual generated config on the
    // responsible server and capture the per-port report.
    const reconcile = await api.post<any>('/firewall/reconcile', {
      server_id: created.instance.server_id, include_panel: false, confirm: true,
    }, { headers: { 'Idempotency-Key': crypto.randomUUID() } })
    if (reconcile?.conflicts?.length) throw new Error(`firewall conflict: ${reconcile.conflicts.join('; ')}`)
    const fwTask = reconcileTask(reconcile?.task?.id || reconcile?.task?.operation_id, reconcile?.task?.status)
    if (fwTask) {
      const fwOp = await waitOperation(fwTask, 90000)
      if (!fwOp || fwOp.status !== 'succeeded') throw new Error(fwOp?.error_message || `firewall reconcile operation ${fwOp?.status || 'timed out'}`)
    }
    if (reconcile?.report) firewallReport.value = reconcile.report
    ui.success('Interface created, applied and reconciled', 'ECH/obfs/congestion/bandwidth/hopping dependencies and firewall rules were derived from the saved configuration.')
    await load()
  } catch (err) {
    formError.value = errorMessage(err)
    if (createdInstanceId) await load()
  } finally { busy.value = false }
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

async function reconcileFirewallForInstance() {
  if (!instance.value) return
  busy.value = true; error.value = ''
  try {
    const result = await api.post<any>('/firewall/reconcile', {
      server_id: instance.value.instance.server_id, include_panel: false, confirm: true,
    }, { headers: { 'Idempotency-Key': crypto.randomUUID() } })
    if (result?.conflicts?.length) throw new Error(`firewall conflict: ${result.conflicts.join('; ')}`)
    const fwTask = reconcileTask(result?.task?.id || result?.task?.operation_id, result?.task?.status)
    if (fwTask) {
      const op = await waitOperation(fwTask, 90000)
      if (!op || op.status !== 'succeeded') throw new Error(op?.error_message || `firewall reconcile ${op?.status || 'timed out'}`)
    }
    await loadFirewallReport(instance.value.instance.server_id)
    ui.success('Firewall reconciled', 'Per-port local rule status updated; provider/network firewall remains BLOCKED/NOT VERIFIED.')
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
        <div class="page-subtitle">Configure the Interface once from its authoritative settings; DNS, TLS, ECH, obfuscation, congestion, hopping, subscriptions and firewall dependencies are derived automatically and verified from server state.</div>
      </div>
      <div class="row">
        <button type="button" class="btn" :disabled="loading || busy" @click="load">Refresh status</button>
        <router-link to="/instances" class="btn">Interfaces</router-link>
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
          <div class="small">Configuration/apex domain: <strong>{{ apexDomain || 'not configured' }}</strong></div>
          <div class="small">Panel hostname: <strong>{{ domainConfig?.panel_hostname || hostname }}</strong></div>
          <div class="small">Trusted panel certificate: <strong>{{ stepTLS ? 'available / in use' : 'not yet in use' }}</strong><span v-if="certForHost"> ({{ certForHost.name }}, expires {{ new Date(certForHost.not_after).toLocaleDateString() }})</span></div>
          <div class="small">DNS: <strong v-if="diagnostics">{{ stepDNS ? (diagnostics.dns_addresses || []).join(', ') : (diagnostics.dns_error || 'not resolved') }}</strong><strong v-else>will verify after Interface creation</strong></div>
          <div class="alert-banner warning small">Provider/network firewalls cannot be verified from the server. H2MP verifies its local inet h2mp rules per port, but reports provider/network firewall rules and external reachability BLOCKED/NOT VERIFIED. Open the listed ports in your VPS provider firewall and test from an external client.</div>
          <div class="row"><router-link to="/certificates" class="btn btn-sm">Certificates</router-link><router-link to="/firewall" class="btn btn-sm">Local firewall</router-link></div>
        </div>
      </div>

      <div class="card">
        <div class="card-header"><h2>2. Hysteria 2 Interface</h2><AppBadge :tone="stepInstance ? 'success' : 'warning'" :label="stepInstance ? 'Running' : (instance ? instance.instance.status : 'Not created')" /></div>
        <div class="card-body stack-sm">
          <template v-if="!instance">
            <p class="small muted">No Interface exists yet. Complete every setting below; the platform generates ECH keys, derives the public ECHConfigList, matches obfuscation/congestion/bandwidth settings in subscriptions, creates and applies the Port Hopping profile when enabled, and reconciles all required firewall ports from the generated config.</p>
            <div v-if="formError" class="alert-banner danger">{{ formError }}</div>
            <div class="form-grid">
              <div class="form-field"><label for="ob-server">Server</label><select id="ob-server" v-model="form.server_id" class="select"><option v-if="selectableServers.length === 0" value="">No servers available</option><option v-for="s in selectableServers" :key="s.server_id" :value="s.server_id">{{ s.name }} ({{ s.kind }}, {{ s.status }})</option></select><span class="form-help">Responsible server/Agent for this Interface. Control Plane-only panels have no local Agent; select an enrolled Remote Node.</span></div>
              <div v-if="selectableServers.length === 0" class="form-field full"><div class="alert-banner warning">No server is enrolled yet. Open Servers &amp; agents, enroll a Remote Node, then return here to create the Interface on it.</div></div>
              <div class="form-field"><label for="ob-name">Interface name</label><input id="ob-name" v-model="form.name" class="input" maxlength="32" /><span class="form-help">Lowercase letters, digits and hyphens; used for the service unit name.</span></div>
              <div class="form-field"><label for="ob-listen">Listen address and UDP port</label><input id="ob-listen" v-model="form.listen" class="input mono" placeholder=":443" /><span class="form-help">host:port; empty host binds all interfaces. 1-65535. Use :443 unless you intentionally need another port.</span></div>
              <div class="form-field"><label for="ob-sni">SNI guard</label><select id="ob-sni" v-model="form.sni_guard" class="select"><option value="strict">strict - require SNI to match certificate SAN</option><option value="dns-san">dns-san - check DNS SAN when present</option><option value="disable">disable - no SNI guard check</option></select><span class="form-help">Server-side TLS SNI policy. strict is safest; disable weakens hostname checks.</span></div>
              <div class="form-field"><label for="ob-sans">TLS SANs (comma separated)</label><input id="ob-sans" v-model="form.sans" class="input" /><span class="form-help">Certificate hostnames; when a domain mapping exists the configuration/apex domain is enforced automatically.</span></div>
              <div class="form-field"><label for="ob-stats">Traffic stats port (loopback only)</label><input id="ob-stats" v-model.number="form.traffic_stats_port" type="number" min="1024" max="65535" class="input" /><span class="form-help">Bound to 127.0.0.1 only; never exposed publicly. 1024-65535.</span></div>
              <div class="form-field"><label class="checkbox-row"><input v-model="form.ech_enabled" type="checkbox" /> Enable Encrypted Client Hello (ECH)</label><span class="form-help">A fresh X25519 ECH key is generated when key PEM is empty; the public ECHConfigList is derived automatically and embedded in compatible subscription formats. The certificate must cover the ECH public name.</span></div>
              <template v-if="form.ech_enabled">
                <div class="form-field"><label for="ob-ech-public">ECH public name (outer SNI)</label><input id="ob-ech-public" v-model="form.ech_public_name" class="input" placeholder="example.com" /><span class="form-help">DNS name visible in plaintext on the wire. Defaults to the configuration/apex domain so certificate and DNS dependencies are already satisfied.</span></div>
                <div class="form-field"><label for="ob-ech-id">ECH config ID (-1 = random, 0-255)</label><input id="ob-ech-id" v-model.number="form.ech_config_id" type="number" min="-1" max="255" class="input" /></div>
                <div class="form-field"><label for="ob-ech-max">ECH max name length hint (0-255)</label><input id="ob-ech-max" v-model.number="form.ech_max_name_length" type="number" min="0" max="255" class="input" /><span class="form-help">0 means unknown; larger values pad inner ClientHello names.</span></div>
                <div class="form-field"><label for="ob-ech-aeads">ECH AEADs (comma separated)</label><input id="ob-ech-aeads" v-model="form.ech_aeads" class="input" placeholder="aes-128-gcm" /><span class="form-help">aes-128-gcm, aes-256-gcm or chacha20-poly1305.</span></div>
                <div class="form-field full"><label for="ob-ech-key">ECH key PEM (write-only, optional)</label><textarea id="ob-ech-key" v-model="form.ech_key_pem" class="textarea mono" rows="3" placeholder="Leave empty to generate a fresh ECH key automatically" autocomplete="off" /><span class="form-help">Never displayed again after save. Rotation: save a new revision with a new key or clear this field on an existing Interface (Detail editor supports explicit rotation).</span></div>
              </template>
              <div class="form-field"><label for="ob-auth">Authentication</label><select id="ob-auth" v-model="form.auth_type" class="select" @change="onAuthTypeChange"><option value="http">HTTP callback (platform-managed users/subscriptions)</option><option value="password">Static password</option><option value="userpass">Static userpass</option></select><span class="form-help">HTTP callback is required for panel-managed users and subscriptions; static modes are Core-local credentials.</span></div>
              <div v-if="form.auth_type === 'password'" class="form-field"><label for="ob-auth-pass">Static password (8-256 chars)</label><input id="ob-auth-pass" v-model="form.auth_password" type="password" class="input" autocomplete="new-password" /></div>
              <div v-if="form.auth_type === 'userpass'" class="form-field full"><label for="ob-auth-up">Static userpass entries (one username:password per line)</label><textarea id="ob-auth-up" v-model="form.auth_userpass" class="textarea mono" rows="3" placeholder="alice:strong-password" autocomplete="off" /></div>
              <div class="form-field full"><label for="ob-client-ca">Client CA PEM (optional mTLS)</label><textarea id="ob-client-ca" v-model="form.client_ca_pem" class="textarea mono" rows="2" placeholder="Leave empty unless requiring client certificates" autocomplete="off" /><span class="form-help">mTLS is supported by Core but subscriptions cannot deliver client certificates/keys; rendering fails closed while enabled.</span></div>
              <div class="form-field"><label for="ob-obfs">QUIC obfuscation</label><select id="ob-obfs" v-model="form.obfs_type" class="select" @change="onObfsTypeChange"><option value="none">None</option><option value="salamander">Salamander</option><option value="gecko">Gecko (experimental)</option></select><span class="form-help">Salamander scrambles QUIC packets; Gecko additionally fragments/pads QUIC long-header handshake packets. Server and all subscription clients use the same password/bounds automatically.</span></div>
              <div v-if="form.obfs_type !== 'none'" class="form-field"><label for="ob-obfs-pass">{{ form.obfs_type === 'gecko' ? 'Gecko' : 'Salamander' }} password (8-256 chars)</label><input id="ob-obfs-pass" v-model="form.obfs_password" type="password" class="input" autocomplete="new-password" /><span class="form-help">Auto-generated when selecting an obfuscation type; clients receive it through subscriptions, so no manual copy is required.</span></div>
              <template v-if="form.obfs_type === 'gecko'">
                <div class="form-field"><label for="ob-gecko-min">Gecko min packet size (bytes)</label><input id="ob-gecko-min" v-model.number="form.obfs_min_packet_size" type="number" min="1" max="2048" class="input" /><span class="form-help">Default 512; must be &lt;= max.</span></div>
                <div class="form-field"><label for="ob-gecko-max">Gecko max packet size (bytes)</label><input id="ob-gecko-max" v-model.number="form.obfs_max_packet_size" type="number" min="1" max="2048" class="input" /><span class="form-help">Default 1200; maximum 2048.</span></div>
              </template>
              <div class="form-field"><label for="ob-congestion">Non-Brutal congestion control</label><select id="ob-congestion" v-model="form.congestion_type" class="select"><option value="bbr">BBR</option><option value="reno">Reno</option></select><span class="form-help">Server-side local controller used when clients are not in Brutal mode.</span></div>
              <div v-if="form.congestion_type === 'bbr'" class="form-field"><label for="ob-bbr">BBR profile</label><select id="ob-bbr" v-model="form.congestion_bbr_profile" class="select"><option value="conservative">conservative</option><option value="standard">standard</option><option value="aggressive">aggressive</option></select></div>
              <div class="form-field"><label for="ob-bw-up">Server upload limit (Mbps)</label><input id="ob-bw-up" v-model.number="form.bandwidth_up_mbps" type="number" min="0" max="100000" class="input" /><span class="form-help">Directional semantics: server upload = client download. Used by Brutal; 0 = unset.</span></div>
              <div class="form-field"><label for="ob-bw-down">Server download limit (Mbps)</label><input id="ob-bw-down" v-model.number="form.bandwidth_down_mbps" type="number" min="0" max="100000" class="input" /><span class="form-help">Directional semantics: server download = client upload. Used by Brutal; 0 = unset.</span></div>
              <div class="form-field"><label class="checkbox-row"><input v-model="form.bandwidth_disable_loss_compensation" type="checkbox" /> Disable Brutal loss compensation</label><span class="form-help">Only valid with Brutal bandwidth limits.</span></div>
              <div class="form-field"><label class="checkbox-row"><input v-model="form.ignore_client_bandwidth" type="checkbox" /> Ignore client bandwidth hints</label><span class="form-help">When enabled, server ignores client bandwidth; Brutal variants are omitted from subscriptions with an explicit exclusion.</span></div>
              <div class="form-field"><label class="checkbox-row"><input v-model="form.hopping_enabled" type="checkbox" /> Enable Port Hopping</label><span class="form-help">Creates the server hopping profile, applies redirect rules on the responsible node, includes the exact port set/interval in compatible subscriptions, and reconciles every hopping port.</span></div>
              <template v-if="form.hopping_enabled">
                <div class="form-field"><label for="ob-hop-ports">UDP hopping port set</label><input id="ob-hop-ports" v-model.trim="form.hopping_port_set" class="input mono" placeholder="443,8443,2053-2096" /><span class="form-help">Comma-separated individual ports and inclusive ranges (1-65535, max 4096 unique). The base listen port is served directly by Core; other ports are redirected.</span></div>
                <div class="form-field"><label for="ob-hop-mode">Hop interval mode</label><select id="ob-hop-mode" v-model="form.hopping_interval_mode" class="select"><option value="fixed">Fixed hopInterval</option><option value="random">Random min/max</option></select></div>
                <div v-if="form.hopping_interval_mode === 'fixed'" class="form-field"><label for="ob-hop-sec">Interval seconds (5-86400)</label><input id="ob-hop-sec" v-model.number="form.hopping_interval_seconds" type="number" min="5" max="86400" class="input" /></div>
                <template v-else>
                  <div class="form-field"><label for="ob-hop-min">Min interval seconds (>=5)</label><input id="ob-hop-min" v-model.number="form.hopping_min_interval_seconds" type="number" min="5" max="86400" class="input" /></div>
                  <div class="form-field"><label for="ob-hop-max">Max interval seconds (>=min)</label><input id="ob-hop-max" v-model.number="form.hopping_max_interval_seconds" type="number" min="5" max="86400" class="input" /></div>
                </template>
              </template>
            </div>
            <div class="row mt-3">
              <button type="button" class="btn btn-primary" :disabled="busy" @click="createInterfaceAndDependencies">{{ busy ? 'Creating and verifying...' : 'Create Interface + automatic dependencies' }}</button>
            </div>
          </template>
          <template v-else>
            <div class="small">Interface: <strong>{{ instance.instance.name }}</strong> | auth: <strong>{{ instance.instance.auth_mode }}</strong> | config gen {{ instance.config?.generation ?? '-' }}</div>
            <div class="row">
              <router-link :to="`/instances/${instance.instance.id}`" class="btn btn-sm">Open Interface settings</router-link>
              <button type="button" class="btn btn-sm" :disabled="busy" @click="applyAndStartExisting">{{ instance.instance.status === 'running' ? 'Apply latest config' : 'Apply & start' }}</button>
              <button type="button" class="btn btn-sm" :disabled="busy" @click="reconcileFirewallForInstance">Reconcile firewall ports</button>
            </div>
            <p class="small muted">The Interface config is authoritative. Subscriptions derive ECHConfigList, obfuscation, congestion/bandwidth, hopping and TLS/pin settings from the active revision; exclusions are reported explicitly in Subscription diagnostics.</p>
          </template>
        </div>
      </div>

      <div class="card">
        <div class="card-header"><h2>3. Automatic dependencies</h2><AppBadge :tone="stepDependencies ? 'success' : 'warning'" :label="stepDependencies ? 'Verified / explained' : 'Review'" /></div>
        <div class="card-body stack-sm">
          <div v-if="diagnostics" class="stack-sm">
            <div class="small">ECH public name: <strong>{{ diagnostics.ech_public_name || 'not enabled' }}</strong> | cert covered: <strong>{{ diagnostics.ech_certificate_covered ? 'yes' : (diagnostics.ech_public_name ? 'no' : 'n/a') }}</strong> | DNS resolved: <strong>{{ diagnostics.ech_dns_resolved ? 'yes' : (diagnostics.ech_public_name ? 'no' : 'n/a') }}</strong></div>
            <div v-if="diagnostics.ech_config_list" class="small">ECHConfigList (public, auto-distributed): <span class="mono break-all">{{ diagnostics.ech_config_list }}</span></div>
            <div class="small">Port Hopping: <strong>{{ diagnostics.hopping_profile_id ? `${diagnostics.hopping_status} (${diagnostics.hopping_port_set})` : 'not enabled' }}</strong></div>
            <div v-for="check in (diagnostics.checks || []).filter((c: any) => ['ech', 'ech_certificate', 'ech_dns', 'obfs', 'congestion', 'hopping', 'auth'].includes(c.id))" :key="check.id" class="diag-row">
              <div class="row-between"><span class="strong small">{{ check.title }}</span><AppBadge :tone="check.status === 'pass' ? 'success' : (check.status === 'fail' ? 'danger' : 'warning')" :label="check.status" /></div>
              <div class="small muted">{{ check.detail }}</div>
              <div v-if="check.action" class="small">-> {{ check.action }}</div>
            </div>
          </div>
          <div v-else class="small muted">Create the Interface to verify ECH certificate/DNS, obfuscation, congestion/bandwidth and Port Hopping dependencies.</div>
          <div v-if="firewallReport" class="stack-sm mt-2">
            <div class="row-between"><strong class="small">Per-port firewall reconciliation</strong><AppBadge :tone="firewallReport.conflicts.length ? 'danger' : 'warning'" :label="firewallReport.conflicts.length ? 'Conflicts' : 'Provider blocked' " /></div>
            <div class="alert-banner warning small">{{ firewallReport.provider_firewall_detail }}</div>
            <div v-if="firewallReport.conflicts.length" class="alert-banner danger small">{{ firewallReport.conflicts.join('; ') }}</div>
            <div class="table-wrap"><table class="table"><thead><tr><th>Port</th><th>Role / purpose</th><th>Local rule</th><th>Listener</th><th>Provider</th><th>Overall</th></tr></thead><tbody>
              <tr v-for="p in firewallReport.ports" :key="`${p.protocol}:${p.port}:${p.role}:${p.instance_id || ''}`">
                <td class="mono small">{{ p.protocol.toUpperCase() }} {{ p.port }}<span v-if="p.port_end && p.port_end !== p.port">-{{ p.port_end }}</span></td>
                <td class="small">{{ p.role }}<span v-if="p.instance_name"> [{{ p.instance_name }}]</span><div class="muted">{{ p.purpose }}</div></td>
                <td><AppBadge :tone="p.local_rule_status === 'pass' ? 'success' : (p.local_rule_status === 'fail' ? 'danger' : 'warning')" :label="p.local_rule_status" /></td>
                <td><AppBadge :tone="p.local_listener_status === 'pass' ? 'success' : (p.local_listener_status === 'fail' ? 'danger' : 'warning')" :label="p.local_listener_status" /></td>
                <td><AppBadge tone="warning" :label="p.provider_firewall_status" /></td>
                <td><AppBadge :tone="p.overall_status === 'pass' ? 'success' : (p.overall_status === 'fail' ? 'danger' : 'warning')" :label="p.overall_status" /></td>
              </tr>
              <tr v-if="firewallReport.ports.length === 0"><td colspan="6" class="table-empty">No required ports reported yet.</td></tr>
            </tbody></table></div>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-header"><h2>4. Access profile</h2><AppBadge :tone="stepProfile ? 'success' : 'warning'" :label="stepProfile ? 'Linked' : 'Needs linking'" /></div>
        <div class="card-body stack-sm">
          <p class="small muted">Access profiles define the client template, subscription formats and linked Interfaces. The default profile is created/linked automatically with a new Interface.</p>
          <div v-if="linkedProfile" class="small">Linked profile: <strong>{{ linkedProfile.name }}</strong> ({{ linkedProfile.subscription_formats?.join(', ') }})</div>
          <div v-else-if="instance && linkTargetProfile" class="row"><button type="button" class="btn btn-primary btn-sm" :disabled="busy" @click="linkProfile">Link profile "{{ linkTargetProfile.name }}"</button></div>
          <div class="row"><router-link to="/access-profiles" class="btn btn-sm">Manage access profiles</router-link></div>
        </div>
      </div>

      <div class="card">
        <div class="card-header"><h2>5. Client user</h2><AppBadge :tone="stepUser ? 'success' : 'warning'" :label="stepUser ? 'Created' : 'Not created'" /></div>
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
        <div class="card-header"><h2>6. Subscription</h2><AppBadge :tone="stepSubscription ? 'success' : 'warning'" :label="stepSubscription ? 'Ready' : 'Not created'" /></div>
        <div class="card-body stack-sm">
          <div v-if="userSubscription" class="small">Active subscription for <strong>{{ clientUser?.username }}</strong> | formats: {{ userSubscription.formats?.join(', ') }}</div>
          <p v-else class="small muted">Generate a subscription for the client user. All compatible settings (ECH, obfs, congestion/bandwidth, hopping, TLS/pin) are derived from the Interface config; counts and exclusions are visible in Subscription detail diagnostics.</p>
          <div class="row">
            <button type="button" class="btn btn-primary btn-sm" :disabled="busy || !stepUser" @click="createSubscription">Generate subscription</button>
            <router-link v-if="userSubscription" :to="`/subscriptions/${userSubscription.id}`" class="btn btn-sm">Open subscription</router-link>
            <router-link to="/subscriptions" class="btn btn-sm">All subscriptions</router-link>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-header"><h2>7. Connectivity diagnostics</h2><AppBadge :tone="stepDiagnostics ? 'success' : 'warning'" :label="stepDiagnostics ? 'Core checks pass' : 'Review checks'" /></div>
        <div class="card-body stack-sm">
          <div v-if="!diagnostics" class="small muted">Create an Interface to run diagnostics.</div>
          <template v-else>
            <div v-for="check in diagnostics.checks" :key="check.id" class="diag-row">
              <div class="row-between">
                <span class="strong small">{{ check.title }}</span>
                <AppBadge :tone="check.status === 'pass' ? 'success' : (check.status === 'fail' ? 'danger' : 'warning')" :label="check.status" />
              </div>
              <div class="small muted">{{ check.detail }}</div>
              <div v-if="check.action" class="small">-> {{ check.action }}</div>
            </div>
            <div class="row">
              <button type="button" class="btn btn-sm" :disabled="busy" @click="loadDiagnostics">Re-run diagnostics</button>
              <router-link v-if="instance" :to="`/instances/${instance.instance.id}`" class="btn btn-sm">Interface diagnostics &amp; logs</router-link>
            </div>
          </template>
        </div>
      </div>
    </div>

    <AppModal :open="createUserOpen" title="Create first client user" size="md" @close="createUserOpen = false">
      <div v-if="createUserError" class="alert-banner danger mb-3">{{ createUserError }}</div>
      <div class="form-grid">
        <div class="form-field"><label for="ob-user">Username</label><input id="ob-user" v-model="createUserForm.username" class="input" placeholder="e.g. ali" maxlength="64" /></div>
        <div class="form-field"><label for="ob-display-name">Display name (optional)</label><input id="ob-display-name" v-model="createUserForm.displayName" class="input" maxlength="200" /></div>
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
