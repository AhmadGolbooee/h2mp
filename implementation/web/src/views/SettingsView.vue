<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { ConfigTemplate, SystemHealth, SystemSettings } from '@/api/types'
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
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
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