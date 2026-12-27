<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, errorMessage } from '@/api/client'
import type { ConfigMeta, InstanceView } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatDateTime } from '@/utils/format'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()
const id = computed(() => String(route.params.id || ''))
const view = ref<InstanceView | null>(null)
const status = ref<any>(null)
const activeConfig = ref<ConfigMeta | null>(null)
const revisions = ref<ConfigMeta[]>([])
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const configForm = ref({
  listen: ':443', sni_guard: 'strict', sans: '', auth_type: 'http', password: '',
  ech_enabled: false, ech_public_name: '', ech_config_id: -1, ech_max_name_length: 0,
  ech_aeads: 'aes-128-gcm', ech_key_pem: '', ech_key_configured: false, ech_rotate: false, ech_config_list: '',
  obfs_type: '', obfs_password: '', obfs_password_configured: false, obfs_min_packet_size: 512, obfs_max_packet_size: 1200,
  congestion_type: 'bbr', congestion_bbr_profile: 'standard',
  bandwidth_up_mbps: 0, bandwidth_down_mbps: 0, bandwidth_disable_loss_compensation: false,
  ignore_client_bandwidth: false,
  traffic_stats_port: 29001,
})
const validation = ref<any>(null)
const validationError = ref('')
const lastOperation = ref<string>('')
const diagnostics = ref<any>(null)
const diagnosticsError = ref('')

const instance = computed(() => view.value?.instance)
const latestRevision = computed(() => revisions.value[0] || null)

function randomSecret(bytes = 24) {
  const buf = new Uint8Array(bytes)
  crypto.getRandomValues(buf)
  return Array.from(buf).map((b) => b.toString(16).padStart(2, '0')).join('')
}

function onObfsTypeChange() {
  // Enabling obfuscation for the first time generates a strong password
  // automatically so saving never fails and subscriptions stay compatible.
  if (configForm.value.obfs_type && !configForm.value.obfs_password.trim() && !configForm.value.obfs_password_configured) {
    configForm.value.obfs_password = randomSecret(24)
  }
}

function ensureObfsPassword() {
  if (configForm.value.obfs_type && !configForm.value.obfs_password.trim() && !configForm.value.obfs_password_configured) {
    configForm.value.obfs_password = randomSecret(24)
  }
}
const configJson = computed(() => {
  const sans = configForm.value.sans.split(',').map((s) => s.trim()).filter(Boolean)
  const auth = configForm.value.auth_type === 'http' ? { type: 'http' } : { type: 'password', password: configForm.value.password }
  const tls: any = { sni_guard: configForm.value.sni_guard, sans }
  if (configForm.value.ech_enabled) {
    const aeads = configForm.value.ech_aeads.split(',').map((s) => s.trim()).filter(Boolean)
    tls.ech = {
      enabled: true,
      public_name: configForm.value.ech_public_name.trim(),
      max_name_length: Number(configForm.value.ech_max_name_length) || 0,
      aeads,
    }
    if (Number(configForm.value.ech_config_id) >= 0) tls.ech.config_id = Number(configForm.value.ech_config_id)
    if (configForm.value.ech_key_pem.trim()) tls.ech.key_pem = configForm.value.ech_key_pem.trim()
    else if (configForm.value.ech_key_configured && !configForm.value.ech_rotate) tls.ech.key_pem = '[REDACTED]'
    // When ech_rotate is checked, key_pem is omitted so the platform generates
    // a fresh ECH key and a new public ECHConfigList for clients.
  }
  const out: any = { listen: configForm.value.listen.trim(), tls, auth, traffic_stats_port: Number(configForm.value.traffic_stats_port) }
  if (configForm.value.obfs_type === 'salamander') {
    out.obfs = { type: 'salamander', password: configForm.value.obfs_password || '[REDACTED]' }
  } else if (configForm.value.obfs_type === 'gecko') {
    out.obfs = {
      type: 'gecko',
      password: configForm.value.obfs_password || '[REDACTED]',
      min_packet_size: Number(configForm.value.obfs_min_packet_size) || 512,
      max_packet_size: Number(configForm.value.obfs_max_packet_size) || 1200,
    }
  }
  out.congestion = { type: configForm.value.congestion_type }
  if (configForm.value.congestion_type === 'bbr') out.congestion.bbr_profile = configForm.value.congestion_bbr_profile
  const up = Number(configForm.value.bandwidth_up_mbps) || 0
  const down = Number(configForm.value.bandwidth_down_mbps) || 0
  if (up > 0 || down > 0 || configForm.value.bandwidth_disable_loss_compensation) {
    out.bandwidth = { up_mbps: up, down_mbps: down, disable_loss_compensation: !!configForm.value.bandwidth_disable_loss_compensation }
  }
  out.ignore_client_bandwidth = !!configForm.value.ignore_client_bandwidth
  return out
})

async function load() {
  loading.value = true; error.value = ''
  try {
    const [v, st, cfg] = await Promise.all([
      api.get<InstanceView>(`/instances/${id.value}`),
      api.get<any>(`/instances/${id.value}/status`),
      api.get<{ instance_id: string; active?: ConfigMeta; revisions: ConfigMeta[] }>(`/instances/${id.value}/config/revisions`),
    ])
    view.value = v; status.value = st; activeConfig.value = cfg.active || null; revisions.value = cfg.revisions || []
    const source = cfg.active || cfg.revisions?.[0]
    if (source && !validation.value) {
      const input: any = source.input || {}
      configForm.value = {
        listen: input.listen || ':443', sni_guard: input.tls?.sni_guard || 'strict', sans: (input.tls?.sans || []).join(', '),
        auth_type: input.auth?.type === 'http' ? 'http' : 'password', password: '',
        ech_enabled: !!input.tls?.ech?.enabled, ech_public_name: input.tls?.ech?.public_name || '',
        ech_config_id: typeof input.tls?.ech?.config_id === 'number' ? input.tls.ech.config_id : -1,
        ech_max_name_length: input.tls?.ech?.max_name_length || 0,
        ech_aeads: (input.tls?.ech?.aeads || ['aes-128-gcm']).join(','),
        ech_key_pem: '', ech_key_configured: !!input.tls?.ech?.key_configured,
        ech_rotate: false, ech_config_list: input.tls?.ech?.ech_config_list || '',
        obfs_type: input.obfs?.type || '', obfs_password: '',
        obfs_password_configured: !!input.obfs?.password_configured,
        obfs_min_packet_size: input.obfs?.min_packet_size || 512, obfs_max_packet_size: input.obfs?.max_packet_size || 1200,
        congestion_type: input.congestion?.type || 'bbr', congestion_bbr_profile: input.congestion?.bbr_profile || 'standard',
        bandwidth_up_mbps: input.bandwidth?.up_mbps || 0, bandwidth_down_mbps: input.bandwidth?.down_mbps || 0,
        bandwidth_disable_loss_compensation: !!input.bandwidth?.disable_loss_compensation,
        ignore_client_bandwidth: !!input.ignore_client_bandwidth,
        traffic_stats_port: input.traffic_stats_port || 29001,
      }
    }
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
async function loadDiagnostics() {
  diagnosticsError.value = ''
  try { diagnostics.value = await api.get<any>(`/instances/${id.value}/diagnostics`) }
  catch (err) { diagnosticsError.value = errorMessage(err); diagnostics.value = null }
}
async function runAction(actionName: string) {
  if (actionName === 'stop' || actionName === 'restart') {
    const ok = await ui.confirm({ title: `${actionName} instance`, message: `${actionName} ${instance.value?.name}?`, resource: instance.value?.name, impact: actionName === 'stop' ? 'Active tunnels are interrupted.' : 'Core restarts and active tunnels are interrupted.', danger: true, confirmLabel: actionName })
    if (!ok) return
  }
  busy.value = true
  try {
    const result = await api.post<any>(`/instances/${id.value}/actions/${actionName}`)
    lastOperation.value = result.operation_id || ''
    ui.success(`Instance ${actionName} requested`, result.operation_id ? `Operation ${result.operation_id}` : undefined)
    await load()
  } catch (err) { ui.error('Action failed', errorMessage(err)) } finally { busy.value = false }
}
async function validateConfig() {
  validationError.value = ''; validation.value = null
  ensureObfsPassword()
  try {
    validation.value = await api.post<any>(`/instances/${id.value}/config/validate`, configJson.value, { query: { against: 'active' } })
  } catch (err) { validationError.value = errorMessage(err) }
}
async function saveConfig() {
  validationError.value = ''
  ensureObfsPassword()
  busy.value = true
  try {
    const meta = await api.put<any>(`/instances/${id.value}/config`, configJson.value)
    ui.success('Config revision created', `Generation ${meta.generation} validated. Apply it to enqueue deployment.`)
    validation.value = null
    await load()
  } catch (err) { validationError.value = errorMessage(err) } finally { busy.value = false }
}
async function applyGeneration(generation: number) {
  const ok = await ui.confirm({ title: 'Apply config revision', message: `Apply generation ${generation} to ${instance.value?.name}?`, resource: instance.value?.name, impact: 'The Agent/helper will deploy the config, restart/verify the core and roll back on failure. Active tunnels may be interrupted.', confirmLabel: 'Apply config' })
  if (!ok) return
  busy.value = true
  try {
    const result = await api.post<any>(`/instances/${id.value}/config/apply`, { generation }, { headers: { 'Idempotency-Key': crypto.randomUUID() } })
    lastOperation.value = result.operation_id || ''
    ui.success('Apply enqueued', result.operation_id)
    await load()
  } catch (err) { ui.error('Apply failed', errorMessage(err)) } finally { busy.value = false }
}
async function rollbackTo(generation: number) {
  const ok = await ui.confirm({ title: 'Rollback config', message: `Rollback ${instance.value?.name} to generation ${generation}?`, resource: instance.value?.name, impact: 'A new validated revision is created from the historical generation and its apply operation is enqueued. Existing live config is replaced on successful apply.', danger: true, confirmLabel: 'Rollback' })
  if (!ok) return
  busy.value = true
  try {
    const result = await api.post<any>(`/instances/${id.value}/config/rollback`, { generation }, { headers: { 'Idempotency-Key': crypto.randomUUID() } })
    lastOperation.value = result.operation_id || ''
    ui.success('Rollback enqueued', result.operation_id)
    await load()
  } catch (err) { ui.error('Rollback failed', errorMessage(err)) } finally { busy.value = false }
}
async function removeInstance() {
  const ok = await ui.confirm({ title: 'Decommission instance', message: `Delete/decommission ${instance.value?.name}?`, resource: instance.value?.name, impact: 'Only stopped/failed instances can be decommissioned synchronously. Running instances return 409; stop first. Port allocation is released.', danger: true, confirmLabel: 'Decommission' })
  if (!ok) return
  try { await api.delete(`/instances/${id.value}`); ui.success('Instance decommissioned'); router.push('/instances') } catch (err) { ui.error('Decommission failed', errorMessage(err)) }
}
onMounted(async () => { await load(); await loadDiagnostics() })
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>{{ instance?.name || 'Instance' }}</h1><div class="page-subtitle">Configuration editor, validation/diff, revision history, apply/rollback and lifecycle.</div></div>
      <div class="row">
        <router-link to="/instances" class="btn">Back to instances</router-link>
        <button v-if="auth.can('instance:operate')" type="button" class="btn" :disabled="busy" @click="runAction('start')">Start</button>
        <button v-if="auth.can('instance:operate')" type="button" class="btn" :disabled="busy" @click="runAction('stop')">Stop</button>
        <button v-if="auth.can('instance:operate')" type="button" class="btn" :disabled="busy" @click="runAction('restart')">Restart</button>
        <button v-if="auth.can('instance:delete')" type="button" class="btn btn-danger" @click="removeInstance">Delete</button>
      </div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <AppSkeleton v-if="loading && !view" :rows="6" />
    <template v-else-if="view && instance">
      <div class="grid grid-4 mb-4">
        <div class="card kpi-card"><div class="kpi-label">Status</div><div class="kpi-value"><AppBadge :status="instance.status" /></div><div class="kpi-meta">Enabled: {{ instance.enabled ? 'yes' : 'no' }}</div></div>
        <div class="card kpi-card"><div class="kpi-label">Auth mode</div><div class="kpi-value small-title">{{ instance.auth_mode }}</div><div class="kpi-meta">Core version {{ instance.core_version_id.slice(0, 8) }}</div></div>
        <div class="card kpi-card"><div class="kpi-label">Config drift</div><div class="kpi-value"><AppBadge :tone="status?.drift ? 'warning' : 'success'" :label="status?.drift ? 'Drift detected' : 'In sync'" /></div><div class="kpi-meta">Active gen {{ activeConfig?.generation ?? '—' }} · latest {{ latestRevision?.generation ?? '—' }}</div></div>
        <div class="card kpi-card"><div class="kpi-label">Last operation</div><div class="kpi-value small-title mono">{{ lastOperation ? lastOperation.slice(0, 8) : '—' }}</div><div class="kpi-meta"><router-link to="/operations">Operation history →</router-link></div></div>
      </div>

      <div class="grid grid-2">
        <div class="card">
          <div class="card-header"><h2>Config editor</h2><span class="small muted">Secrets are never shown; leave password fields empty to keep the stored secret. Use port 443 and Salamander/Gecko obfs on ISP/DPI-filtered networks.</span></div>
          <div class="card-body">
            <div class="form-grid">
              <div class="form-field"><label for="ic-listen">Listen address</label><input id="ic-listen" v-model="configForm.listen" class="input" /></div>
              <div class="form-field"><label for="ic-stats">Traffic stats port</label><input id="ic-stats" v-model.number="configForm.traffic_stats_port" type="number" min="1024" max="65535" class="input" /></div>
              <div class="form-field"><label for="ic-sni">SNI guard</label><select id="ic-sni" v-model="configForm.sni_guard" class="select"><option value="strict">strict (require SNI match)</option><option value="dns-san">dns-san (check DNS SAN when present)</option><option value="disable">disable (no SNI guard)</option></select><span class="form-help">Server-side TLS SNI policy; strict is safest.</span></div>
              <div class="form-field"><label for="ic-sans">TLS SANs (comma separated)</label><input id="ic-sans" v-model="configForm.sans" class="input" /></div>
              <div class="form-field"><label for="ic-ech">Encrypted Client Hello (ECH)</label><label class="checkbox-row"><input id="ic-ech" v-model="configForm.ech_enabled" type="checkbox" />Enable ECH (server key + matching client ECHConfigList)</label><span class="form-help">Native Xray/sing-box/Mihomo subscription variants emit the matching ECH config only when server ECH is enabled. ECH works with Hysteria2 QUIC; it is not fragmentation.</span></div>
              <template v-if="configForm.ech_enabled">
                <div class="form-field"><label for="ic-ech-public">ECH public name (outer SNI)</label><input id="ic-ech-public" v-model="configForm.ech_public_name" class="input" placeholder="public.example.com" /><span class="form-help">Required when generating a new ECH key; the plaintext outer SNI visible on the network.</span></div>
                <div class="form-field"><label for="ic-ech-id">ECH config ID (-1 = random, 0-255)</label><input id="ic-ech-id" v-model.number="configForm.ech_config_id" type="number" min="-1" max="255" class="input" /></div>
                <div class="form-field"><label for="ic-ech-max">ECH max name length hint (0-255)</label><input id="ic-ech-max" v-model.number="configForm.ech_max_name_length" type="number" min="0" max="255" class="input" /></div>
                <div class="form-field"><label for="ic-ech-aeads">ECH AEADs (comma separated)</label><input id="ic-ech-aeads" v-model="configForm.ech_aeads" class="input" placeholder="aes-128-gcm" /><span class="form-help">aes-128-gcm, aes-256-gcm or chacha20-poly1305.</span></div>
                <div class="form-field full"><label for="ic-ech-key">ECH key PEM (write-only, optional)</label><textarea id="ic-ech-key" v-model="configForm.ech_key_pem" class="textarea mono" rows="4" placeholder="Leave empty to generate a new ECH key (create) or keep the stored key (existing config)" autocomplete="off" /><span class="form-help">Contains private ECH KEYS material; never shown again after saving. For an existing ECH-enabled instance, leave empty to keep the stored key unless rotating below.</span></div>
                <div v-if="configForm.ech_key_configured" class="form-field full"><label class="checkbox-row"><input id="ic-ech-rotate" v-model="configForm.ech_rotate" type="checkbox" />Rotate ECH key on save (new key + new public ECHConfigList for clients)</label><span class="form-help">Existing clients must refresh their subscription after rotation. The public ECHConfigList is derived automatically and embedded in compatible subscription formats.</span></div>
                <div v-if="configForm.ech_config_list" class="form-field full"><label>Current public ECHConfigList (auto-distributed)</label><div class="mono small break-all">{{ configForm.ech_config_list }}</div></div>
              </template>
              <div class="form-field"><label for="ic-auth">Auth mode</label><select id="ic-auth" v-model="configForm.auth_type" class="select"><option value="http">HTTP auth callback (platform managed)</option><option value="password">Static password</option></select></div>
              <div v-if="configForm.auth_type === 'password'" class="form-field"><label for="ic-pass">Static password</label><input id="ic-pass" v-model="configForm.password" type="password" class="input" autocomplete="new-password" placeholder="Required when saving password auth" /></div>
              <div class="form-field"><label for="ic-obfs">QUIC obfuscation (obfs)</label><select id="ic-obfs" v-model="configForm.obfs_type" class="select" @change="onObfsTypeChange"><option value="">None</option><option value="salamander">Salamander</option><option value="gecko">Gecko (experimental)</option></select><span class="form-help">Salamander hides Hysteria 2 from ISP DPI; Gecko additionally fragments/pads QUIC handshake packets. All subscription variants match the server obfuscation.</span></div>
              <div v-if="configForm.obfs_type" class="form-field"><label for="ic-obfs-pass">{{ configForm.obfs_type === 'gecko' ? 'Gecko' : 'Salamander' }} password</label><input id="ic-obfs-pass" v-model="configForm.obfs_password" type="password" class="input" autocomplete="new-password" :placeholder="configForm.obfs_password_configured ? 'Leave empty to keep the stored obfs password' : 'Auto-generated when enabling obfuscation'" /><span class="form-help">{{ configForm.obfs_password_configured ? 'Leave empty to keep the stored password, or type a new one (minimum 8 characters).' : 'A strong password is generated automatically; you can override it (minimum 8 characters). Shared automatically with subscription clients.' }}</span></div>
              <template v-if="configForm.obfs_type === 'gecko'">
                <div class="form-field"><label for="ic-gecko-min">Gecko min packet size (bytes)</label><input id="ic-gecko-min" v-model.number="configForm.obfs_min_packet_size" type="number" min="1" max="2048" class="input" /><span class="form-help">Default 512; must be ≤ max.</span></div>
                <div class="form-field"><label for="ic-gecko-max">Gecko max packet size (bytes)</label><input id="ic-gecko-max" v-model.number="configForm.obfs_max_packet_size" type="number" min="1" max="2048" class="input" /><span class="form-help">Default 1200; maximum 2048.</span></div>
              </template>
              <div class="form-field"><label for="ic-congestion">Non-Brutal congestion control</label><select id="ic-congestion" v-model="configForm.congestion_type" class="select"><option value="bbr">BBR</option><option value="reno">Reno</option></select><span class="form-help">Server-side local controller; clients can still choose their own congestion profile.</span></div>
              <div v-if="configForm.congestion_type === 'bbr'" class="form-field"><label for="ic-bbr-profile">BBR profile</label><select id="ic-bbr-profile" v-model="configForm.congestion_bbr_profile" class="select"><option value="conservative">conservative</option><option value="standard">standard</option><option value="aggressive">aggressive</option></select></div>
              <div class="form-field"><label for="ic-bw-up">Server upload limit (Mbps)</label><input id="ic-bw-up" v-model.number="configForm.bandwidth_up_mbps" type="number" min="0" max="100000" class="input" /><span class="form-help">Server upload = client download. Applies only to Brutal; 0 = no server limit.</span></div>
              <div class="form-field"><label for="ic-bw-down">Server download limit (Mbps)</label><input id="ic-bw-down" v-model.number="configForm.bandwidth_down_mbps" type="number" min="0" max="100000" class="input" /><span class="form-help">Server download = client upload. Applies only to Brutal; 0 = no server limit.</span></div>
              <div class="form-field"><label for="ic-bw-loss">Loss compensation</label><label class="checkbox-row"><input id="ic-bw-loss" v-model="configForm.bandwidth_disable_loss_compensation" type="checkbox" />Disable Brutal loss compensation</label></div>
              <div class="form-field"><label for="ic-ignore-bw">Ignore client bandwidth</label><label class="checkbox-row"><input id="ic-ignore-bw" v-model="configForm.ignore_client_bandwidth" type="checkbox" />Ignore client bandwidth hints</label><span class="form-help">When enabled, clients use non-Brutal congestion and Brutal variants are omitted from subscriptions.</span></div>
            </div>
            <div v-if="validationError" class="alert-banner danger mt-3">{{ validationError }}</div>
            <div class="row mt-3">
              <button v-if="auth.can('instance:config:write')" type="button" class="btn" :disabled="busy" @click="validateConfig">Validate & diff</button>
              <button v-if="auth.can('instance:config:write')" type="button" class="btn btn-primary" :disabled="busy" @click="saveConfig">Save as new revision</button>
            </div>
          </div>
        </div>

        <div class="card">
          <div class="card-header"><h2>Validation / diff</h2></div>
          <div class="card-body">
            <div v-if="!validation" class="empty-state">Run “Validate & diff” to dry-run the config and compare with the active revision. Saving creates a validated revision; applying enqueues deployment.</div>
            <template v-else>
              <div class="row mb-2"><AppBadge :tone="validation.valid ? 'success' : 'danger'" :label="validation.valid ? 'Valid' : 'Invalid'" /><span class="small muted">Base generation {{ validation.base_generation }}</span></div>
              <div v-if="!validation.diff || validation.diff.length === 0" class="small muted">No redacted differences from base revision.</div>
              <div v-else class="table-wrap"><table class="table"><thead><tr><th>Path</th><th>From</th><th>To</th></tr></thead><tbody>
                <tr v-for="d in validation.diff" :key="d.path"><td class="mono small">{{ d.path }}</td><td class="mono small">{{ JSON.stringify(d.from) }}</td><td class="mono small">{{ JSON.stringify(d.to) }}</td></tr>
              </tbody></table></div>
              <details class="mt-3"><summary class="small">Normalized redacted config</summary><pre class="code-block mt-2">{{ JSON.stringify(validation.normalized_config, null, 2) }}</pre></details>
            </template>
          </div>
        </div>
      </div>

      <div class="card mt-4">
        <div class="card-header"><h2>Config revisions</h2><span class="small muted">Newest first · redacted metadata</span></div>
        <div class="table-wrap"><table class="table"><thead><tr><th>Generation</th><th>Status</th><th>Config SHA-256</th><th>Created</th><th>Applied</th><th>Actions</th></tr></thead><tbody>
          <tr v-for="rev in revisions" :key="rev.id">
            <td class="strong">{{ rev.generation }} <span v-if="activeConfig?.id === rev.id" class="tag">active</span></td>
            <td><AppBadge :status="rev.status" /></td>
            <td class="mono small">{{ rev.config_sha256.slice(0, 16) }}…</td>
            <td class="small">{{ formatDateTime(rev.created_at) }}</td>
            <td class="small">{{ formatDateTime(rev.applied_at) }}</td>
            <td><div class="row gap-1">
              <button v-if="auth.can('instance:operate') && auth.can('instance:config:write')" type="button" class="btn btn-sm btn-primary" :disabled="busy" @click="applyGeneration(rev.generation)">Apply</button>
              <button v-if="auth.can('instance:operate') && auth.can('instance:config:write')" type="button" class="btn btn-sm" :disabled="busy" @click="rollbackTo(rev.generation)">Rollback to this</button>
            </div></td>
          </tr>
          <tr v-if="revisions.length === 0"><td colspan="6" class="table-empty">No config revisions</td></tr>
        </tbody></table></div>
      </div>

      <div class="card mt-4">
        <div class="card-header"><h2>Connectivity diagnostics</h2><div class="row"><button type="button" class="btn btn-sm" :disabled="busy" @click="loadDiagnostics">Re-run diagnostics</button><router-link to="/firewall" class="btn btn-sm">Firewall rules</router-link><router-link to="/certificates" class="btn btn-sm">Certificates</router-link></div></div>
        <div class="card-body">
          <div v-if="diagnosticsError" class="alert-banner danger mb-2">{{ diagnosticsError }}</div>
          <div v-if="!diagnostics && !diagnosticsError" class="small muted">Running diagnostics…</div>
          <div v-if="diagnostics" class="stack-sm">
            <div v-for="check in diagnostics.checks" :key="check.id" class="diag-row">
              <div class="row-between">
                <span class="strong small">{{ check.title }}</span>
                <AppBadge :tone="check.status === 'pass' ? 'success' : (check.status === 'fail' ? 'danger' : 'warning')" :label="check.status" />
              </div>
              <div class="small muted">{{ check.detail }}</div>
              <div v-if="check.action" class="small">→ {{ check.action }}</div>
            </div>
            <div class="small muted">Diagnostics never claim a provider/network firewall port is open based only on a local listener; verify UDP reachability from an external client or port checker.</div>
          </div>
        </div>
      </div>

      <div class="card mt-4"><div class="card-header"><h2>Instance metadata</h2></div><div class="card-body">
        <dl class="kv-list">
          <dt>Instance ID</dt><dd class="mono">{{ instance.id }}</dd>
          <dt>Server ID</dt><dd class="mono">{{ instance.server_id }}</dd>
          <dt>Unit name</dt><dd class="mono">{{ instance.unit_name }}</dd>
          <dt>Observed config SHA-256</dt><dd class="mono">{{ instance.observed_config_sha256 || '—' }}</dd>
          <dt>Created / updated</dt><dd>{{ formatDateTime(instance.created_at) }} / {{ formatDateTime(instance.updated_at) }}</dd>
          <dt>Certificate</dt><dd>{{ activeConfig?.certificate ? `${activeConfig.certificate.subject} · SANs ${(activeConfig.certificate.sans || []).join(', ')}` : '—' }}</dd>
        </dl>
      </div></div>
    </template>
  </div>
</template>

<style scoped>
.small-title { font-size: 16px; line-height: 1.3; }
.diag-row { border-bottom: 1px solid var(--color-border); padding: 8px 0; }
</style>