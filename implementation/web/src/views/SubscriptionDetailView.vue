<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { api, errorMessage } from '@/api/client'
import type { AuditEvent, Subscription, SubscriptionConnections, SubscriptionDiagnostics, SubscriptionUsage } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatBytes, formatDateTime, formatRelative } from '@/utils/format'

const route = useRoute()
const auth = useAuthStore()
const ui = useUiStore()
const id = computed(() => String(route.params.id || ''))
const sub = ref<Subscription | null>(null)
const loading = ref(true)
const error = ref('')
const renderFormat = ref('uri')
const renderText = ref('')
const renderLoading = ref(false)
const audit = ref<AuditEvent[]>([])
const usage = ref<SubscriptionUsage | null>(null)
const diagnostics = ref<SubscriptionDiagnostics | null>(null)
const diagnosticsError = ref('')
const connections = ref<SubscriptionConnections | null>(null)
const usageUrl = computed(() => (sub.value?.url_path ? absoluteUrl(`${sub.value.url_path}/usage`) : ''))

const editOpen = ref(false)
const editForm = ref({ formats: [] as string[], expires_at: '', clear_expires_at: false, max_concurrent_connections: 0 })
const editError = ref('')

const secretOpen = ref(false)
const secretValue = ref('')
const secretUrl = ref('')
const secretPaths = ref<Record<string, string>>({})
const nativeFormats = ['xray', 'xray-fragment', 'singbox-full', 'singbox-full-fragment', 'mihomo'] as const
const nativeLabels: Record<string, string> = {
  xray: 'Xray JSON — Normal',
  'xray-fragment': 'Xray JSON — Fragment (deprecated, inert for Hysteria2 QUIC)',
  'singbox-full': 'sing-box JSON — Normal',
  'singbox-full-fragment': 'sing-box JSON — Fragment (deprecated, inert for Hysteria2 QUIC)',
  mihomo: 'Mihomo YAML (complete)',
}

function absoluteUrl(path: string) { return typeof window !== 'undefined' && window.location ? window.location.origin + path : path }
function copyText(value: string, label: string) {
  navigator.clipboard?.writeText(value).then(() => ui.success(`${label} copied`)).catch(() => ui.info('Copy unavailable'))
}
function copyNativeUrls() {
  const lines = nativeFormats.filter((f) => secretPaths.value[f]).map((f) => `${nativeLabels[f]}: ${absoluteUrl(secretPaths.value[f])}`)
  if (lines.length === 0) return
  copyText(lines.join('\n'), 'Native subscription URLs')
}

const qrUrl = computed(() => `/api/v1/subscriptions/${id.value}/render/qr?format=uri&t=${encodeURIComponent(sub.value?.updated_at || '')}`)
const tokenPrefix = computed(() => sub.value?.token_prefix || '')
const storedPaths = computed<Record<string, string>>(() => sub.value?.url_paths || {})
const storedDefaultUrl = computed(() => sub.value?.url_path ? absoluteUrl(sub.value.url_path) : '')
function copyAllStoredLinks() {
  const lines = [storedDefaultUrl.value, ...nativeFormats.filter((f) => storedPaths.value[f]).map((f) => `${nativeLabels[f]}: ${absoluteUrl(storedPaths.value[f])}`)].filter(Boolean)
  copyText(lines.join('\n'), 'Subscription links')
}

async function load() {
  loading.value = true; error.value = ''
  try {
    sub.value = await api.get<Subscription>(`/subscriptions/${id.value}`)
    if (sub.value.formats.includes(renderFormat.value) === false && sub.value.formats.length) renderFormat.value = sub.value.formats[0]
    await loadRender()
    try { usage.value = await api.get<SubscriptionUsage>(`/subscriptions/${id.value}/usage`) } catch { usage.value = null }
    try { diagnostics.value = await api.get<SubscriptionDiagnostics>(`/subscriptions/${id.value}/diagnostics`); diagnosticsError.value = '' } catch (err) { diagnostics.value = null; diagnosticsError.value = errorMessage(err) }
    try { connections.value = await api.get<SubscriptionConnections>(`/subscriptions/${id.value}/connections`) } catch { connections.value = null }
    if (auth.can('audit:read')) {
      try { audit.value = (await api.get<{ items: AuditEvent[] }>('/audit-events', { query: { resource_type: 'subscription', resource_id: id.value, limit: 50 } })).items || [] } catch { audit.value = [] }
    }
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
async function loadRender() {
  if (!sub.value || !sub.value.formats.includes(renderFormat.value)) { renderText.value = ''; return }
  renderLoading.value = true
  try { renderText.value = await api.text(`/subscriptions/${id.value}/render`, { query: { format: renderFormat.value } }) } catch (err) { renderText.value = ''; ui.error('Render failed', errorMessage(err)) } finally { renderLoading.value = false }
}
function downloadRender() {
  if (!renderText.value) return
  const ext = ['clash', 'mihomo'].includes(renderFormat.value) ? 'yaml' : renderFormat.value === 'uri' ? 'txt' : 'json'
  const blob = new Blob([renderText.value], { type: 'text/plain' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a'); link.href = url; link.download = `subscription.${ext}`; document.body.appendChild(link); link.click(); link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
function copyRender() { navigator.clipboard?.writeText(renderText.value).then(() => ui.success('Configuration copied')).catch(() => ui.info('Copy unavailable')) }
function openEdit() {
  if (!sub.value) return
  editError.value = ''
  editForm.value = { formats: [...sub.value.formats], expires_at: sub.value.expires_at ? new Date(sub.value.expires_at).toISOString().slice(0, 16) : '', clear_expires_at: false, max_concurrent_connections: sub.value.max_concurrent_connections ?? 0 }
  editOpen.value = true
}
async function saveEdit() {
  if (!sub.value) return
  editError.value = ''
  const body: any = { formats: editForm.value.formats, max_concurrent_connections: Number(editForm.value.max_concurrent_connections) }
  if (!Number.isInteger(body.max_concurrent_connections) || body.max_concurrent_connections < 0) { editError.value = 'Max concurrent connections must be 0 (unlimited) or a positive integer'; return }
  if (editForm.value.clear_expires_at) body.clear_expires_at = true
  else if (editForm.value.expires_at) body.expires_at = new Date(editForm.value.expires_at).toISOString()
  try {
    await api.patch(`/subscriptions/${sub.value.id}`, body, { headers: { 'If-Match': `"${sub.value.version}"` } })
    editOpen.value = false; ui.success('Subscription updated'); await load()
  } catch (err) { editError.value = errorMessage(err) }
}
async function rotate() {
  if (!sub.value) return
  const ok = await ui.confirm({ title: 'Rotate subscription', message: `Rotate token for this subscription?`, resource: sub.value.token_prefix, impact: 'Old public link stops working immediately; expiry is preserved.', danger: true, confirmLabel: 'Rotate token' })
  if (!ok) return
  try {
    const result = await api.post<any>(`/subscriptions/${sub.value.id}/rotate`, {}, { headers: { 'If-Match': `"${sub.value.version}"` } })
    secretValue.value = result.token || ''; secretUrl.value = result.url_path || ''; secretPaths.value = result.url_paths || {}; secretOpen.value = true
    await load()
    if (sub.value) { sub.value.url_path = result.url_path || sub.value.url_path; sub.value.url_paths = result.url_paths || sub.value.url_paths }
  } catch (err) { ui.error('Rotate failed', errorMessage(err)) }
}
async function revoke() {
  if (!sub.value) return
  const ok = await ui.confirm({ title: 'Revoke subscription', message: 'Revoke this subscription?', resource: sub.value.token_prefix, impact: 'Public delivery fails closed immediately; the record remains for audit.', danger: true, confirmLabel: 'Revoke' })
  if (!ok) return
  try { await api.delete(`/subscriptions/${sub.value.id}`); ui.success('Subscription revoked'); await load() } catch (err) { ui.error('Revoke failed', errorMessage(err)) }
}
function copySecret() { navigator.clipboard?.writeText(secretValue.value).then(() => ui.success('Token copied')).catch(() => ui.info('Copy unavailable')) }
function effectiveSummary(e: any): string {
  const parts: string[] = []
  if (e.congestion === 'bbr') parts.push(`BBR ${e.bbr_profile || 'standard'}`)
  else if (e.congestion === 'reno') parts.push('Reno')
  else if (e.congestion === 'brutal') parts.push(`Brutal ${e.brutal?.up_mbps || 0}/${e.brutal?.down_mbps || 0} Mbps`)
  if (e.hopping?.enabled) {
    const iv = e.hopping.mode === 'random' ? `${e.hopping.min_interval_seconds}-${e.hopping.max_interval_seconds}s` : `${e.hopping.interval_seconds || 0}s`
    parts.push(`hop ${e.hopping.port_set || e.hopping.port_range} @ ${iv}`)
  }
  if (e.obfs?.type && e.obfs.type !== 'none') {
    parts.push(e.obfs.type === 'gecko' ? `gecko ${e.obfs.min_packet_size}-${e.obfs.max_packet_size}` : e.obfs.type)
  }
  parts.push(`TLS ${e.tls?.verification}${e.tls?.pin_kind && e.tls.pin_kind !== 'none' ? ` (${e.tls.pin_kind})` : ''}`)
  if (e.ech?.enabled) parts.push('ECH server-matched')
  return parts.join(' · ')
}

onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Subscription</h1><div class="page-subtitle">Metadata, token prefix, formats, rendering, QR and lifecycle history.</div></div>
      <div class="row">
        <router-link to="/subscriptions" class="btn">Back to subscriptions</router-link>
        <button v-if="auth.can('subscription:write') && sub?.status === 'active'" type="button" class="btn" @click="openEdit">Edit formats/expiry/limit</button>
        <button v-if="auth.can('subscription:write') && sub?.status === 'active'" type="button" class="btn" @click="rotate">Rotate &amp; show new links</button>
        <button v-if="auth.can('subscription:write') && sub?.status === 'active'" type="button" class="btn btn-danger" @click="revoke">Revoke</button>
      </div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <AppSkeleton v-if="loading && !sub" :rows="5" />
    <template v-else-if="sub">
      <div class="grid grid-2">
        <div class="card"><div class="card-header"><h2>Metadata</h2><AppBadge :status="sub.status" /></div><div class="card-body">
          <dl class="kv-list">
            <dt>Subscription ID</dt><dd class="mono">{{ sub.id }}</dd>
            <dt>User</dt><dd><router-link :to="`/users/${sub.user_id}`">{{ sub.user_id }}</router-link></dd>
            <dt>Access profile</dt><dd class="mono">{{ sub.access_profile_id }}</dd>
            <dt>Token prefix</dt><dd class="mono">{{ tokenPrefix }}</dd>
            <dt>Formats</dt><dd><span v-for="f in sub.formats" :key="f" class="tag">{{ f }}</span></dd>
            <dt>Concurrent connections</dt><dd>{{ sub.max_concurrent_connections === 0 ? 'Unlimited (0)' : sub.max_concurrent_connections }}<span v-if="connections" class="small muted"> ({{ connections.active_connections }} active)</span></dd>
            <dt>Independent expiry</dt><dd>{{ formatDateTime(sub.expires_at) }}</dd>
            <dt>Fetch count</dt><dd>{{ sub.fetch_count }}</dd>
            <dt>Last fetched</dt><dd>{{ formatDateTime(sub.last_fetched_at) }}</dd>
            <dt>Rotated</dt><dd>{{ formatDateTime(sub.rotated_at) }}</dd>
            <dt>Created / updated</dt><dd>{{ formatDateTime(sub.created_at) }} / {{ formatDateTime(sub.updated_at) }}</dd>
            <dt>Version</dt><dd>{{ sub.version }}</dd>
          </dl>
          <div v-if="storedDefaultUrl" class="alert-banner success mt-3">Subscription URLs are stored encrypted and shown below for administrators at any time.</div>
          <div v-else class="alert-banner warning mt-3">This legacy subscription has no stored link. Click <strong>Rotate &amp; show new links</strong> once to generate persistent Xray/sing-box/Mihomo links (the old public link stops working immediately).</div>
        </div></div>
        <div class="card"><div class="card-header"><h2>QR code</h2><span class="small muted">Generated locally by the server</span></div><div class="card-body center">
          <img :src="qrUrl" alt="Subscription URI QR code" width="256" height="256" class="qr-image" />
          <p class="small muted mt-2">QR payload is the rendered URI text. Scan only if the public subscription link is active.</p>
        </div></div>
      </div>

      <div class="card mt-4">
        <div class="card-header"><h2>Subscription URLs</h2><div v-if="storedDefaultUrl" class="row"><button type="button" class="btn btn-sm" @click="copyAllStoredLinks">Copy all links</button></div></div>
        <div class="card-body">
          <template v-if="storedDefaultUrl">
            <div class="form-field"><label>Default URL</label><div class="row"><input class="input mono" readonly :value="storedDefaultUrl" /><button type="button" class="btn btn-sm" @click="copyText(storedDefaultUrl, 'Default URL')">Copy</button></div></div>
            <div v-for="f in nativeFormats" :key="f" v-show="storedPaths[f]" class="form-field">
              <label>{{ nativeLabels[f] }} <span class="tag">{{ f }}</span></label>
              <div class="row">
                <input class="input mono" readonly :value="absoluteUrl(storedPaths[f] || '')" />
                <button type="button" class="btn btn-sm" @click="copyText(absoluteUrl(storedPaths[f] || ''), nativeLabels[f])">Copy</button>
              </div>
            </div>
          </template>
          <div v-else class="small muted">No stored URL for this legacy subscription. Use Rotate &amp; show new links to create and persist links.</div>
        </div>
      </div>

      <div v-if="connections" class="card mt-4">
        <div class="card-header"><h2>Concurrent connection slots</h2><span class="small muted">Shared across all linked Interfaces; failed auth never consumes a slot.</span></div>
        <div class="card-body">
          <div class="grid grid-3 mb-3">
            <div class="kpi-card"><div class="kpi-label">Configured limit</div><div class="kpi-value small-title">{{ connections.max_concurrent_connections === 0 ? 'Unlimited' : connections.max_concurrent_connections }}</div></div>
            <div class="kpi-card"><div class="kpi-label">Active reservations</div><div class="kpi-value small-title">{{ connections.active_connections }}</div></div>
            <div class="kpi-card"><div class="kpi-label">Stored slot history</div><div class="kpi-value small-title">{{ connections.reservations.length }}</div></div>
          </div>
          <div class="table-wrap"><table class="table">
            <thead><tr><th>Instance</th><th>Source</th><th>Status</th><th>Expires</th><th>Release reason</th></tr></thead>
            <tbody>
              <tr v-for="r in connections.reservations" :key="r.id"><td class="mono small">{{ r.instance_id }}</td><td>{{ r.source }}</td><td><AppBadge :tone="r.status === 'active' ? 'success' : 'warning'" :label="r.status" /></td><td class="small">{{ formatDateTime(r.expires_at) }}</td><td class="small">{{ r.release_reason || '-' }}</td></tr>
              <tr v-if="connections.reservations.length === 0"><td colspan="5" class="table-empty">No connection reservations recorded</td></tr>
            </tbody>
          </table></div>
        </div>
      </div>

      <div v-if="usage" class="card mt-4">
        <div class="card-header"><h2>Reported userinfo usage</h2><span class="small muted">Standard Subscription-Userinfo header</span></div>
        <div class="card-body">
          <div class="grid grid-4 mb-3">
            <div class="kpi-card"><div class="kpi-label">Used</div><div class="kpi-value small-title">{{ formatBytes(usage.used_bytes) }}</div></div>
            <div class="kpi-card"><div class="kpi-label">Upload</div><div class="kpi-value small-title">{{ formatBytes(usage.upload_bytes) }}</div></div>
            <div class="kpi-card"><div class="kpi-label">Download</div><div class="kpi-value small-title">{{ formatBytes(usage.download_bytes) }}</div></div>
            <div class="kpi-card"><div class="kpi-label">{{ usage.has_quota ? 'Remaining' : 'Traffic limit' }}</div><div class="kpi-value small-title">{{ usage.has_quota ? formatBytes(usage.remaining_bytes ?? 0) : 'No quota' }}</div><div class="kpi-meta" v-if="usage.has_quota">Total {{ formatBytes(usage.total_bytes) }} ({{ usage.quota_period }})</div></div>
          </div>
          <div class="table-wrap" v-if="usage.quotas?.length"><table class="table">
            <thead><tr><th>Period</th><th>Used</th><th>Reserved</th><th>Remaining</th><th>Limit</th><th>Action</th><th>Exhausted</th></tr></thead>
            <tbody>
              <tr v-for="q in usage.quotas" :key="q.period"><td>{{ q.period }}</td><td>{{ formatBytes(q.used_bytes) }}</td><td>{{ formatBytes(q.reserved_bytes) }}</td><td>{{ formatBytes(q.remaining_bytes) }}</td><td>{{ formatBytes(q.limit_bytes) }}</td><td>{{ q.action }}</td><td>{{ q.exhausted ? 'Yes' : 'No' }}</td></tr>
            </tbody>
          </table></div>
          <div class="form-field mt-3" v-if="usageUrl">
            <label>Usage endpoint (reports the same data as JSON)</label>
            <div class="row"><input class="input mono" readonly :value="usageUrl" /><button type="button" class="btn btn-sm" @click="copyText(usageUrl, 'Usage URL')">Copy</button></div>
          </div>
          <p class="small muted mt-2">Subscription responses include <span class="mono">Subscription-Userinfo: upload=…; download=…; total=…; expire=…</span> so Hysteria, Clash/Mihomo, sing-box and Xray clients display consumed traffic directly.</p>
        </div>
      </div>

      <div class="card mt-4">
        <div class="card-header"><h2>Variant diagnostics</h2><span class="small muted">Non-secret Cartesian variants, compatibility and exclusions</span></div>
        <div class="card-body">
          <div v-if="diagnosticsError" class="alert-banner danger mb-3">{{ diagnosticsError }}</div>
          <template v-if="diagnostics">
            <div class="alert-banner warning mb-3">
              Hysteria2 is QUIC/UDP. Xray <span class="mono">finalmask.tcp.fragment</span> and sing-box <span class="mono">tls.fragment/record_fragment</span> are TCP/TLS-only and inert for Hysteria2; <span class="mono">xray-fragment</span> / <span class="mono">singbox-full-fragment</span> are deprecated compatibility aliases and are never recommended. Gecko is the only protocol-native QUIC handshake fragmentation/padding option (experimental, server-matched). Starifly/Exclave are external Android GUI TLS-over-TCP-only fragmentation features and are not embeddable in subscriptions.
            </div>
            <div class="table-wrap mb-4">
              <table class="table">
                <thead><tr><th>Format</th><th>Exact representation</th><th>Status</th><th>Warnings</th></tr></thead>
                <tbody>
                  <tr v-for="fd in diagnostics.diagnostics.formats" :key="fd.format">
                    <td><span class="tag">{{ fd.format }}</span><div class="small muted">{{ fd.label }}</div></td>
                    <td><AppBadge :tone="fd.exact_representation ? 'success' : 'warning'" :label="fd.exact_representation ? 'exact' : 'limited'" /></td>
                    <td><AppBadge v-if="fd.deprecated" tone="danger" label="deprecated" /><AppBadge v-if="fd.inert_for_hysteria2" tone="warning" label="inert for Hysteria2" /><span v-if="!fd.deprecated && !fd.inert_for_hysteria2" class="small muted">—</span></td>
                    <td><div v-for="w in fd.warnings" :key="w.code" class="small"><span class="mono">{{ w.code }}</span>: {{ w.message }}</div></td>
                  </tr>
                </tbody>
              </table>
            </div>
            <div v-for="core in diagnostics.diagnostics.cores" :key="core.core" class="card mb-3">
              <div class="card-header"><h2>{{ core.core }} <span class="tag">{{ core.format }}</span></h2><span class="small muted">{{ core.variants.length }} variant(s) · {{ core.excluded.length }} excluded</span></div>
              <div class="card-body">
                <div v-if="core.warnings.length" class="stack-sm mb-2">
                  <div v-for="w in core.warnings" :key="w.code" class="small warning-text"><strong>{{ w.code }}:</strong> {{ w.message }}</div>
                </div>
                <div class="table-wrap mb-3">
                  <table class="table">
                    <thead><tr><th>Variant</th><th>Effective settings</th><th>Compatibility</th><th>Warnings</th></tr></thead>
                    <tbody>
                      <tr v-for="v in core.variants" :key="v.id">
                        <td><div class="strong">{{ v.tag }}</div><div class="small muted mono">{{ v.id }}</div></td>
                        <td class="small">{{ effectiveSummary(v.effective) }}</td>
                        <td><AppBadge :tone="v.compatibility.experimental ? 'warning' : 'success'" :label="v.compatibility.status" /><div v-for="l in v.compatibility.limitations" :key="l" class="small muted">{{ l }}</div></td>
                        <td><div v-for="w in v.warnings" :key="w.code" class="small"><span class="mono">{{ w.code }}</span>: {{ w.message }}</div><span v-if="v.warnings.length === 0" class="small muted">—</span></td>
                      </tr>
                      <tr v-if="core.variants.length === 0"><td colspan="4" class="table-empty">No variants available for this core.</td></tr>
                    </tbody>
                  </table>
                </div>
                <details v-if="core.excluded.length" open>
                  <summary class="small strong">Conditional-unavailable / excluded combinations ({{ core.excluded.length }})</summary>
                  <div class="table-wrap mt-2"><table class="table">
                    <thead><tr><th>Key</th><th>Kind</th><th>Reason code</th><th>Explanation</th></tr></thead>
                    <tbody>
                      <tr v-for="(ex, idx) in core.excluded" :key="`${idx}-${ex.key}-${ex.reason.code}`">
                        <td class="mono small">{{ ex.key }}</td><td class="small">{{ ex.kind }}</td>
                        <td class="mono small">{{ ex.reason.code }}</td><td class="small">{{ ex.reason.message }}</td>
                      </tr>
                    </tbody>
                  </table></div>
                </details>
                <div v-if="core.limitations.length" class="small muted mt-2"><strong>Core limitations:</strong> {{ core.limitations.join(' ') }}</div>
              </div>
            </div>
            <ul class="small muted">
              <li v-for="note in diagnostics.diagnostics.notes" :key="note">{{ note }}</li>
            </ul>
          </template>
          <div v-else-if="!diagnosticsError" class="small muted">Loading variant diagnostics…</div>
        </div>
      </div>

      <div class="card mt-4">
        <div class="card-header"><h2>Render preview</h2><div class="row"><select v-model="renderFormat" class="select select-sm" @change="loadRender"><option v-for="f in sub.formats" :key="f" :value="f">{{ f }}</option></select><button type="button" class="btn btn-sm" :disabled="renderLoading || !renderText" @click="copyRender">Copy</button><button type="button" class="btn btn-sm" :disabled="!renderText" @click="downloadRender">Download</button></div></div>
        <div class="card-body"><pre class="code-block">{{ renderLoading ? 'Rendering…' : (renderText || 'Format not enabled or configuration not renderable.') }}</pre></div>
        <div class="card-body small muted">Rendering uses the same server renderer as public delivery and enforces status, user expiry, quota, gaps, instance links and credential recoverability. It never emits insecure TLS flags. Full subscription URLs are stored encrypted and shown in the Subscription URLs card above for authenticated administrators.</div>
      </div>

      <div class="card mt-4">
        <div class="card-header"><h2>Lifecycle history</h2></div>
        <div class="table-wrap"><table class="table"><thead><tr><th>Time</th><th>Action</th><th>Outcome</th><th>Actor</th></tr></thead><tbody>
          <tr v-for="ev in audit" :key="ev.id"><td class="small">{{ formatDateTime(ev.ts) }}</td><td>{{ ev.action }}</td><td><AppBadge :status="ev.outcome" :tone="ev.outcome === 'success' ? 'success' : 'danger'" /></td><td class="small mono">{{ ev.actor_id || ev.actor_type }}</td></tr>
          <tr v-if="audit.length === 0"><td colspan="4" class="table-empty">No subscription audit events available or audit permission is missing</td></tr>
        </tbody></table></div>
        <div class="card-body small muted">Last updated {{ formatRelative(sub.updated_at) }}.</div>
      </div>
    </template>

    <AppModal :open="editOpen" title="Edit subscription" size="md" @close="editOpen = false">
      <div v-if="editError" class="alert-banner danger mb-3">{{ editError }}</div>
      <div class="stack-sm">
        <div class="form-field"><label>Enabled formats</label><div class="row"><label v-for="f in ['uri','clash','singbox','json','xray','singbox-full','mihomo']" :key="f" class="checkbox-row"><input v-model="editForm.formats" type="checkbox" :value="f" />{{ f }}</label></div><span class="form-help">Native formats: xray (complete Xray JSON with Cartesian BBR/Reno/Brutal/hopping variants), singbox-full (complete sing-box JSON), mihomo (complete Mihomo YAML). Legacy formats remain for compatibility with limited exact representation. Fragment aliases (xray-fragment / singbox-full-fragment) are deprecated and inert for Hysteria2 QUIC; they are not recommended or auto-selected.</span></div>
        <div class="form-field"><label for="edit-exp">Expiry</label><input id="edit-exp" v-model="editForm.expires_at" type="datetime-local" class="input" :disabled="editForm.clear_expires_at" /></div>
        <div class="form-field"><label for="edit-conn">Max concurrent connections (0 = unlimited)</label><input id="edit-conn" v-model.number="editForm.max_concurrent_connections" type="number" min="0" step="1" class="input" /><span class="form-help">Shared atomically across every Interface linked to this subscription's access profile; positive values (for example 1, 2, 3, 5) cap active connections. 0 explicitly means unlimited.</span></div>
        <label class="checkbox-row"><input v-model="editForm.clear_expires_at" type="checkbox" /> Clear independent expiry</label>
      </div>
      <template #footer><button type="button" class="btn" @click="editOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="editForm.formats.length === 0" @click="saveEdit">Save changes</button></template>
    </AppModal>

    <AppModal :open="secretOpen" title="New subscription links generated" size="lg" @close="secretOpen = false">
      <div class="alert-banner success mb-3">These links are stored encrypted and remain available on this page for administrators. The previous public link is now invalid.</div>
      <dl class="kv-list"><dt>Token</dt><dd class="mono">{{ secretValue }}</dd><dt>Default path</dt><dd class="mono">{{ secretUrl }}</dd></dl>
      <div v-if="nativeFormats.some((f) => secretPaths[f])" class="stack-sm mt-3">
        <div class="row-between"><strong>Native subscription URLs</strong><button type="button" class="btn btn-sm" @click="copyNativeUrls">Copy all native URLs</button></div>
        <div v-for="f in nativeFormats" :key="f" v-show="secretPaths[f]" class="form-field">
          <label>{{ nativeLabels[f] }} <span class="tag">{{ f }}</span></label>
          <div class="row">
            <input class="input mono" readonly :value="absoluteUrl(secretPaths[f] || '')" />
            <button type="button" class="btn btn-sm" @click="copyText(absoluteUrl(secretPaths[f] || ''), nativeLabels[f])">Copy</button>
          </div>
        </div>
      </div>
      <template #footer><button type="button" class="btn" @click="copySecret">Copy token</button><button type="button" class="btn btn-primary" @click="secretOpen = false; secretValue = ''; secretUrl = ''; secretPaths = {}">Done</button></template>
    </AppModal>
  </div>
</template>

<style scoped>
.qr-image { max-width: 100%; height: auto; border: 1px solid var(--color-border); border-radius: 10px; background: #fff; padding: 10px; }
.warning-text { color: var(--color-warning, #92400e); }
</style>