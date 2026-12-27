<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { ConfigTemplate, DomainConfigurationView, DomainSetupResult, DomainVerificationView, SystemHealth, SystemSettings } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'

const auth = useAuthStore()
const ui = useUiStore()
const info = ref<any>(null)
const health = ref<SystemHealth | null>(null)
const settings = ref<SystemSettings | null>(null)
const templates = ref<ConfigTemplate[]>([])
const loading = ref(true)
const error = ref('')
const saving = ref(false)
const formError = ref('')
const domainConfig = ref<DomainConfigurationView | null>(null)
const domainVerification = ref<DomainVerificationView | null>(null)
const dnsProviders = ref<Array<{ id: string; name: string; type: string; status: string }>>([])
const domainBusy = ref(false)
const domainError = ref('')
const domainForm = ref({ apex_domain: '', panel_label: '', dns_provider_id: '', ipv4: '', ipv6: '', panel_proxied: false, directory_url: '', contact_email: '' })

async function load() {
  loading.value = true; error.value = ''
  try {
    const [i, h, s, t] = await Promise.all([
      api.get<any>('/system/info'),
      api.get<SystemHealth>('/system/health'),
      api.get<SystemSettings>('/system/settings'),
      api.get<{ items: ConfigTemplate[] }>('/config-templates').catch(() => ({ items: [] })),
    ])
    info.value = i; health.value = h; settings.value = s; templates.value = t.items || []
    const [dc, dv, dp] = await Promise.all([
      api.get<DomainConfigurationView>('/domains/configuration').catch(() => null),
      api.get<DomainVerificationView>('/domains/verification').catch(() => null),
      api.get<{ items: Array<{ id: string; name: string; type: string; status: string }> }>('/dns-providers').catch(() => ({ items: [] })),
    ])
    domainConfig.value = dc
    domainVerification.value = dv
    dnsProviders.value = dp.items || []
    if (dc?.mapping) {
      domainForm.value.apex_domain = domainForm.value.apex_domain || dc.mapping.apex_domain
      domainForm.value.dns_provider_id = domainForm.value.dns_provider_id || (dc.mapping.dns_provider_id || '')
    }
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
async function saveDomainConfig(regenerate = false) {
  domainError.value = ''; domainBusy.value = true
  try {
    const body: any = {
      apex_domain: domainForm.value.apex_domain,
      dns_provider_id: domainForm.value.dns_provider_id,
      ipv4: domainForm.value.ipv4 || undefined,
      ipv6: domainForm.value.ipv6 || undefined,
      panel_proxied: domainForm.value.panel_proxied,
      directory_url: domainForm.value.directory_url || undefined,
      contact_email: domainForm.value.contact_email || undefined,
      auto_renew: true,
    }
    if (regenerate) {
      body.regenerate = true
    } else if (domainForm.value.panel_label) {
      body.panel_label = domainForm.value.panel_label
    }
    const endpoint = regenerate ? '/domains/panel-label/regenerate' : '/domains/configuration'
    const result = regenerate
      ? await api.post<DomainSetupResult>(endpoint, body)
      : await api.put<DomainSetupResult>(endpoint, body)
    ui.success(regenerate ? 'Panel subdomain regenerated' : 'Domain configuration provisioned', `${result.mapping.panel_hostname} → apex ${result.mapping.apex_domain}`)
    domainForm.value.panel_label = ''
    await load()
  } catch (err) { domainError.value = errorMessage(err) } finally { domainBusy.value = false }
}
async function saveSettings() {
  if (!settings.value) return
  formError.value = ''; saving.value = true
  try {
    settings.value = await api.patch<SystemSettings>('/system/settings', settings.value)
    ui.success('System settings updated')
    await load()
  } catch (err) { formError.value = errorMessage(err) } finally { saving.value = false }
}
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header"><div><h1>System information & settings</h1><div class="page-subtitle">Version, build metadata, deployment mode, database, core versions, dependency summary, subsystem health and validated M9 settings.</div></div><button type="button" class="btn" :disabled="loading" @click="load">Refresh</button></div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <AppSkeleton v-if="loading && !info" :rows="6" />
    <template v-else>
      <div class="grid grid-4 mb-4">
        <div class="card kpi-card"><div class="kpi-label">H2MP version</div><div class="kpi-value small-title">{{ info?.version || '—' }}</div><div class="kpi-meta">{{ info?.build?.go_version }} · {{ info?.build?.os }}/{{ info?.build?.arch }}</div></div>
        <div class="card kpi-card"><div class="kpi-label">Deployment mode</div><div class="kpi-value small-title">{{ info?.deployment_mode || '—' }}</div><div class="kpi-meta">Database: {{ info?.database }} · {{ info?.database_ok ? 'OK' : 'Unavailable' }}</div></div>
        <div class="card kpi-card"><div class="kpi-label">Schema version</div><div class="kpi-value">{{ info?.schema_version ?? '—' }}</div><div class="kpi-meta">Bootstrapped: {{ info?.bootstrapped ? 'yes' : 'no' }}</div></div>
        <div class="card kpi-card"><div class="kpi-label">System health</div><div class="kpi-value"><AppBadge :status="health?.status || 'unknown'" /></div><div class="kpi-meta">Database {{ health?.database }} · local server {{ health?.local_server?.status || '—' }}</div></div>
      </div>

      <div class="grid grid-2 mb-4">
        <div class="card"><div class="card-header"><h2>Build & installation</h2></div><div class="card-body"><dl class="kv-list">
          <dt>Version</dt><dd>{{ info?.version }}</dd>
          <dt>Commit / date / dirty</dt><dd class="mono small">{{ info?.build?.commit }} · {{ info?.build?.date }} · {{ info?.build?.dirty }}</dd>
          <dt>Go / platform</dt><dd>{{ info?.build?.go_version }} · {{ info?.build?.os }}/{{ info?.build?.arch }}</dd>
          <dt>Instance name</dt><dd>{{ info?.instance_name || '—' }}</dd>
          <dt>Profile / timezone</dt><dd>{{ info?.profile || '—' }} · {{ info?.timezone || '—' }}</dd>
          <dt>Database</dt><dd>{{ info?.database }} ({{ info?.database_ok ? 'reachable' : 'unavailable' }})</dd>
          <dt>Schema version</dt><dd>{{ info?.schema_version }}</dd>
        </dl></div></div>
        <div class="card"><div class="card-header"><h2>Subsystem health</h2></div><div class="card-body"><dl class="kv-list">
          <dt v-for="(value, key) in (info?.subsystems || {})" :key="key">{{ String(key).replace(/_/g, ' ') }}</dt>
          <dd v-for="(value, key) in (info?.subsystems || {})" :key="`v-${key}`"><AppBadge :tone="['ok','online','running','configured','bootstrapped'].includes(String(value).split('=')[0]) ? 'success' : 'warning'" :label="String(value)" /></dd>
        </dl></div></div>
      </div>

      <div class="card mb-4">
        <div class="card-header"><h2>M9 system settings</h2><span class="small muted">Only allowlisted validated settings are exposed; changes are audited.</span></div>
        <div class="card-body">
          <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
          <div v-if="settings" class="form-grid">
            <div class="form-field"><label class="checkbox-row"><input v-model="settings.monitoring_enabled" type="checkbox" :disabled="!auth.can('settings:write')" /> Monitoring collection enabled</label></div>
            <div class="form-field"><label for="set-metrics">Metrics retention days (1–365)</label><input id="set-metrics" v-model.number="settings.metrics_retention_days" type="number" min="1" max="365" class="input" :disabled="!auth.can('settings:write')" /></div>
            <div class="form-field"><label for="set-alert">Alert evaluation interval seconds (15–3600)</label><input id="set-alert" v-model.number="settings.alert_eval_interval_seconds" type="number" min="15" max="3600" class="input" :disabled="!auth.can('settings:write')" /></div>
            <div class="form-field"><label for="set-backup">Backup retention days (1–365)</label><input id="set-backup" v-model.number="settings.backup_retention_days" type="number" min="1" max="365" class="input" :disabled="!auth.can('settings:write')" /></div>
            <div class="form-field"><label for="set-cron">Backup schedule cron (5-field UTC)</label><input id="set-cron" v-model="settings.backup_schedule_cron" class="input mono" :disabled="!auth.can('settings:write')" /></div>
            <div class="form-field"><label for="set-refresh">Default dashboard refresh seconds (5–600)</label><input id="set-refresh" v-model.number="settings.dashboard_refresh_seconds" type="number" min="5" max="600" class="input" :disabled="!auth.can('settings:write')" /></div>
            <div class="form-field full"><button v-if="auth.can('settings:write')" type="button" class="btn btn-primary" :disabled="saving" @click="saveSettings">{{ saving ? 'Saving…' : 'Save settings' }}</button><span v-else class="small muted">Requires settings:write permission.</span></div>
          </div>
        </div>
      </div>

      <div class="card mb-4">
        <div class="card-header">
          <h2>Separated Panel &amp; Hysteria2 apex domains</h2>
          <div class="row">
            <AppBadge :tone="domainVerification?.valid ? 'success' : 'warning'" :label="domainConfig?.configured ? (domainVerification?.valid ? 'verified' : 'needs attention') : 'not configured'" />
            <button type="button" class="btn btn-sm" :disabled="loading" @click="load">Refresh verification</button>
          </div>
        </div>
        <div class="card-body">
          <div v-if="domainError" class="alert-banner danger mb-3">{{ domainError }}</div>
          <p class="small muted">The panel is served on a random 5-character subdomain while every Hysteria2 subscription/config uses the apex domain. DNS A/AAAA records and separate ACME certificates for both hostnames are provisioned automatically; failures never replace the previous mapping.</p>
          <div v-if="domainConfig?.configured && domainConfig.mapping" class="grid grid-2 mb-3">
            <dl class="kv-list">
              <dt>Panel hostname</dt><dd class="mono">{{ domainConfig.mapping.panel_hostname }}</dd>
              <dt>Panel label</dt><dd class="mono">{{ domainConfig.mapping.panel_label }}</dd>
              <dt>Hysteria2 apex</dt><dd class="mono">{{ domainConfig.mapping.apex_domain }}</dd>
              <dt>Panel URL</dt><dd class="mono small">{{ domainConfig.panel_url }}</dd>
              <dt>Subscription URL base</dt><dd class="mono small">{{ domainVerification?.subscription_url_base || `https://${domainConfig.mapping.panel_hostname}/sub/v1/` }}</dd>
            </dl>
            <dl class="kv-list">
              <dt>DNS verification</dt><dd>Apex {{ domainVerification?.panel_only ? 'managed by Remote Node (not created here)' : (domainVerification?.apex_dns_ok ? 'OK' : 'unresolved') }} · Panel {{ domainVerification?.panel_dns_ok ? 'OK' : 'unresolved' }}</dd>
              <dt>Panel certificate</dt><dd>{{ domainVerification?.panel_certificate?.verification_status || '-' }} · expires {{ domainVerification?.panel_certificate?.not_after || '-' }}</dd>
              <dt>Apex certificate</dt><dd>{{ domainVerification?.apex_certificate?.verification_status || '-' }} · expires {{ domainVerification?.apex_certificate?.not_after || '-' }}</dd>
              <dt>Instances using apex</dt><dd>{{ (domainVerification?.instances || []).filter((i) => i.status === 'pass').length }} / {{ (domainVerification?.instances || []).length }} pass</dd>
              <dt>DNS issues</dt><dd class="small">{{ (domainVerification?.dns_errors || []).join('; ') || 'none' }}</dd>
              <dt>Certificate issues</dt><dd class="small">{{ (domainVerification?.certificate_errors || []).join('; ') || 'none' }}</dd>
            </dl>
          </div>
          <div v-if="(domainVerification?.instances || []).some((i) => i.status !== 'pass')" class="alert-banner warning mb-3">
            <div v-for="i in domainVerification?.instances || []" :key="i.instance_id"><strong>{{ i.instance_name }}:</strong> {{ i.detail }}</div>
          </div>
          <div v-if="auth.can('certificate:write')" class="form-grid">
            <div class="form-field"><label for="dom-apex">Hysteria2 apex domain</label><input id="dom-apex" v-model="domainForm.apex_domain" class="input" placeholder="example.com" /></div>
            <div class="form-field"><label for="dom-label">Panel label (optional 5-char manual override)</label><input id="dom-label" v-model="domainForm.panel_label" class="input mono" maxlength="5" placeholder="random if empty" /></div>
            <div class="form-field"><label for="dom-provider">DNS provider</label><select id="dom-provider" v-model="domainForm.dns_provider_id" class="select"><option value="">Select Cloudflare provider</option><option v-for="p in dnsProviders" :key="p.id" :value="p.id">{{ p.name }} ({{ p.status }})</option></select></div>
            <div class="form-field"><label for="dom-v4">Public IPv4</label><input id="dom-v4" v-model="domainForm.ipv4" class="input" placeholder="203.0.113.10" /></div>
            <div class="form-field"><label for="dom-v6">Public IPv6 (optional)</label><input id="dom-v6" v-model="domainForm.ipv6" class="input" placeholder="2001:db8::10" /></div>
            <div class="form-field"><label for="dom-dir">ACME directory URL (required on first use)</label><input id="dom-dir" v-model="domainForm.directory_url" class="input" placeholder="https://acme-v02.api.letsencrypt.org/directory" /></div>
            <div class="form-field"><label for="dom-email">ACME contact email</label><input id="dom-email" v-model="domainForm.contact_email" class="input" placeholder="ops@example.com" /></div>
            <div class="form-field"><label class="checkbox-row"><input v-model="domainForm.panel_proxied" type="checkbox" /> Proxy panel subdomain through Cloudflare (apex stays DNS-only for Hysteria2 UDP)</label></div>
            <div class="form-field full row">
              <button type="button" class="btn btn-primary" :disabled="domainBusy || !domainForm.apex_domain || !domainForm.dns_provider_id" @click="saveDomainConfig(false)">{{ domainBusy ? 'Provisioning..' : 'Provision / update domain mapping' }}</button>
              <button type="button" class="btn" :disabled="domainBusy || !domainConfig?.configured" @click="saveDomainConfig(true)">Regenerate random panel subdomain</button>
            </div>
          </div>
          <p v-else class="small muted">Requires certificate:write and dnsprovider:write permissions.</p>
        </div>
      </div>

      <div class="grid grid-2 mb-4">
        <div class="card"><div class="card-header"><h2>Pinned core versions</h2></div><div class="table-wrap"><table class="table"><thead><tr><th>Version</th><th>Platform</th><th>SHA-256</th><th>Status</th></tr></thead><tbody>
          <tr v-for="c in info?.core_versions || []" :key="c.id"><td>{{ c.version }}</td><td>{{ c.os }}/{{ c.arch }}</td><td class="mono small">{{ String(c.sha256 || '').slice(0, 12) }}…</td><td><AppBadge :status="c.status" /></td></tr>
          <tr v-if="!(info?.core_versions || []).length"><td colspan="4" class="table-empty">No core versions seeded</td></tr>
        </tbody></table></div></div>
        <div class="card"><div class="card-header"><h2>Approved configuration templates</h2></div><div class="card-body stack-sm">
          <div v-for="t in templates" :key="t.id" class="widget-config-item"><div><div class="strong">{{ t.name }}</div><div class="small muted">{{ t.description }}</div></div><AppBadge :tone="t.category === 'recommended' ? 'success' : 'warning'" :label="t.category" /></div>
          <div v-if="templates.length === 0" class="empty-state">No templates</div>
        </div></div>
      </div>

      <div class="card"><div class="card-header"><h2>Dependency summary (from Go build info)</h2><span class="small muted">{{ info?.dependencies?.length || 0 }} module(s) · no environment variables exposed</span></div>
        <div class="table-wrap"><table class="table"><thead><tr><th>Module</th><th>Version</th></tr></thead><tbody>
          <tr v-for="d in info?.dependencies || []" :key="d.module"><td class="mono small">{{ d.module }}</td><td class="mono small">{{ d.version }}</td></tr>
        </tbody></table></div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.small-title { font-size: 16px; line-height: 1.3; }
</style>