<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { SecurityDashboard } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { formatDateTime, formatRelative } from '@/utils/format'

const data = ref<SecurityDashboard | null>(null)
const loading = ref(true)
const error = ref('')
async function load() {
  loading.value = true; error.value = ''
  try { data.value = await api.get<SecurityDashboard>('/system/security') } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header"><div><h1>Security overview</h1><div class="page-subtitle">Authentication health, failed logins, sensitive actions, API key status, security alerts and audit chain integrity.</div></div><button type="button" class="btn" :disabled="loading" @click="load">Refresh</button></div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <AppSkeleton v-if="loading && !data" :rows="5" />
    <template v-else-if="data">
      <div class="grid grid-4 mb-4">
        <div class="card kpi-card"><div class="kpi-label">Administrators</div><div class="kpi-value">{{ data.admin_active }}/{{ data.admin_total }}</div><div class="kpi-meta">Active / total</div></div>
        <div class="card kpi-card"><div class="kpi-label">Active API keys</div><div class="kpi-value">{{ data.api_keys_active }}</div><div class="kpi-meta">Scoped, hashed keys</div></div>
        <div class="card kpi-card"><div class="kpi-label">Audit chain</div><div class="kpi-value"><AppBadge :tone="data.audit_chain_valid ? 'success' : 'danger'" :label="data.audit_chain_valid ? 'Verified' : 'Integrity failure'" /></div><div class="kpi-meta">{{ data.audit_chain_error || 'Hash chain verification passed' }}</div></div>
        <div class="card kpi-card"><div class="kpi-label">Open security alerts</div><div class="kpi-value">{{ data.open_security_alerts }}</div><div class="kpi-meta">Category security rules</div></div>
      </div>
      <div class="grid grid-2">
        <div class="card"><div class="card-header"><h2>Recent failed authentications</h2><router-link to="/audit" class="small">Audit →</router-link></div><div class="table-wrap"><table class="table"><thead><tr><th>Time</th><th>Action</th><th>Actor</th><th>Resource</th></tr></thead><tbody>
          <tr v-for="ev in data.recent_failed_logins" :key="ev.id"><td class="small">{{ formatDateTime(ev.ts) }}</td><td>{{ ev.action }}</td><td class="small mono">{{ ev.actor_id ? ev.actor_id.slice(0, 10) : ev.actor_type }}</td><td class="small">{{ ev.resource_type }}</td></tr>
          <tr v-if="data.recent_failed_logins.length === 0"><td colspan="4" class="table-empty">No recent failures</td></tr>
        </tbody></table></div></div>
        <div class="card"><div class="card-header"><h2>Recent sensitive actions</h2><router-link to="/audit" class="small">Audit →</router-link></div><div class="table-wrap"><table class="table"><thead><tr><th>Time</th><th>Action</th><th>Resource</th><th>Outcome</th></tr></thead><tbody>
          <tr v-for="ev in data.recent_sensitive_actions" :key="ev.id"><td class="small">{{ formatRelative(ev.ts) }}</td><td>{{ ev.action }}</td><td class="small">{{ ev.resource_type }} <span v-if="ev.resource_id" class="mono">{{ ev.resource_id.slice(0, 8) }}</span></td><td><AppBadge :status="ev.outcome" :tone="ev.outcome === 'success' ? 'success' : 'danger'" /></td></tr>
          <tr v-if="data.recent_sensitive_actions.length === 0"><td colspan="4" class="table-empty">No sensitive actions</td></tr>
        </tbody></table></div></div>
      </div>
      <div class="card mt-4"><div class="card-header"><h2>Security-related configuration state</h2></div><div class="card-body"><dl class="kv-list">
        <dt>Monitoring enabled</dt><dd>{{ data.system_settings.monitoring_enabled ? 'Yes' : 'No' }}</dd>
        <dt>Alert evaluation interval</dt><dd>{{ data.system_settings.alert_eval_interval_seconds }} s</dd>
        <dt>Metrics retention</dt><dd>{{ data.system_settings.metrics_retention_days }} days</dd>
        <dt>Backup retention</dt><dd>{{ data.system_settings.backup_retention_days }} days</dd>
        <dt>Backup schedule</dt><dd class="mono">{{ data.system_settings.backup_schedule_cron }}</dd>
      </dl></div></div>
    </template>
  </div>
</template>