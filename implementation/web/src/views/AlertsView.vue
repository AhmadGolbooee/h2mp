<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { Alert } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSavedViews from '@/components/ui/AppSavedViews.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { useNotificationsStore } from '@/stores/notifications'
import { formatDateTime, formatRelative } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const notifications = useNotificationsStore()
const alerts = ref<Alert[]>([])
const loading = ref(true)
const error = ref('')
const nextCursor = ref('')
const cursorStack = ref<string[]>([])
const unread = ref(0)
const filters = ref({ status: '', severity: '', category: '', include_dismissed: 'false' })
const evaluating = ref(false)
const expanded = ref<string | null>(null)
const silenceOpen = ref(false)
const silenceTarget = ref<Alert | null>(null)
const silenceUntil = ref('')
const columns = ['summary', 'severity', 'status', 'category', 'starts_at', 'actions']

async function load(cursor = '') {
  loading.value = true; error.value = ''
  try {
    const resp = await api.get<{ items: Alert[]; next_cursor?: string; unread: number }>('/alerts', { query: { limit: 50, cursor, status: filters.value.status, severity: filters.value.severity, category: filters.value.category, include_dismissed: filters.value.include_dismissed } })
    alerts.value = resp.items || []; nextCursor.value = resp.next_cursor || ''; unread.value = resp.unread || 0
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
function applyFilters() { cursorStack.value = []; load() }
function resetFilters() { filters.value = { status: '', severity: '', category: '', include_dismissed: 'false' }; applyFilters() }
function nextPage() { if (!nextCursor.value) return; cursorStack.value.push(nextCursor.value); load(nextCursor.value) }
function prevPage() { cursorStack.value.pop(); load(cursorStack.value[cursorStack.value.length - 1] || '') }
function applySavedView(view: { filters: Record<string, any> }) { filters.value = { status: view.filters.status || '', severity: view.filters.severity || '', category: view.filters.category || '', include_dismissed: view.filters.include_dismissed || 'false' }; applyFilters() }
async function evaluate() {
  evaluating.value = true
  try { const r = await api.post<any>('/alerts/evaluate'); ui.success('Alert evaluation complete', `${r.alerts_created_or_updated} alert(s) created or updated`); await load(); notifications.refresh(true) } catch (err) { ui.error('Evaluation failed', errorMessage(err)) } finally { evaluating.value = false }
}
async function markRead(alert: Alert) { try { await api.post(`/alerts/${alert.id}/read`); alert.read = true; await notifications.refresh(true) } catch (err) { ui.error('Failed', errorMessage(err)) } }
async function dismiss(alert: Alert) { try { await api.post(`/alerts/${alert.id}/dismiss`); await load(); await notifications.refresh(true) } catch (err) { ui.error('Failed', errorMessage(err)) } }
async function acknowledge(alert: Alert) {
  const ok = await ui.confirm({ title: 'Acknowledge alert', message: `Acknowledge “${alert.summary}”?`, resource: alert.id, impact: 'Marks the tenant-wide alert as acknowledged; evaluation continues and may update last_evaluated_at.', confirmLabel: 'Acknowledge' })
  if (!ok) return
  try { await api.post(`/alerts/${alert.id}/ack`); ui.success('Alert acknowledged'); await load(); await notifications.refresh(true) } catch (err) { ui.error('Failed', errorMessage(err)) }
}
async function resolve(alert: Alert) {
  const ok = await ui.confirm({ title: 'Resolve alert', message: `Resolve “${alert.summary}”?`, resource: alert.id, impact: 'Marks the alert resolved and records an audit event. If the condition still fires after cooldown, a new alert may be created.', danger: true, confirmLabel: 'Resolve' })
  if (!ok) return
  try { await api.post(`/alerts/${alert.id}/resolve`); ui.success('Alert resolved'); await load(); await notifications.refresh(true) } catch (err) { ui.error('Failed', errorMessage(err)) }
}
function openSilence(alert: Alert) { silenceTarget.value = alert; silenceUntil.value = new Date(Date.now() + 3600000).toISOString().slice(0, 16); silenceOpen.value = true }
async function saveSilence() {
  if (!silenceTarget.value || !silenceUntil.value) return
  try {
    await api.post(`/alerts/${silenceTarget.value.id}/silence`, { until: new Date(silenceUntil.value).toISOString() })
    silenceOpen.value = false; ui.success('Alert silenced'); await load(); await notifications.refresh(true)
  } catch (err) { ui.error('Failed', errorMessage(err)) }
}
function categoryOf(alert: Alert): string {
  const m = alert.fingerprint.match(/^rule:[^:]+:([^:]+)/)
  return m ? m[1] : '—'
}
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Alerts & notifications</h1><div class="page-subtitle">In-app notification center, durable alert lifecycle, and external webhook delivery channels.</div></div>
      <div class="row">
        <router-link to="/alert-rules" class="btn">Alert rules</router-link>
        <router-link to="/notification-channels" class="btn">Notification channels</router-link>
        <button v-if="auth.can('alert:write')" type="button" class="btn btn-primary" :disabled="evaluating" @click="evaluate">{{ evaluating ? 'Evaluating…' : 'Evaluate now' }}</button>
      </div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <div class="card">
      <div class="table-toolbar">
        <select v-model="filters.status" class="select select-sm" aria-label="Status filter" @change="applyFilters"><option value="">All statuses</option><option value="firing">Firing</option><option value="acknowledged">Acknowledged</option><option value="silenced">Silenced</option><option value="resolved">Resolved</option></select>
        <select v-model="filters.severity" class="select select-sm" aria-label="Severity filter" @change="applyFilters"><option value="">All severities</option><option value="critical">Critical</option><option value="warning">Warning</option><option value="info">Info</option></select>
        <select v-model="filters.category" class="select select-sm" aria-label="Category filter" @change="applyFilters"><option value="">All categories</option><option value="resource">Resource</option><option value="traffic">Traffic</option><option value="quota">Quota</option><option value="expiry">Expiry</option><option value="health">Health</option><option value="accounting">Accounting</option><option value="operations">Operations</option><option value="security">Security</option><option value="certificate_expiry">Certificate expiry</option></select>
        <label class="checkbox-row small"><input v-model="filters.include_dismissed" type="checkbox" true-value="true" false-value="false" @change="applyFilters" /> Include dismissed</label>
        <button type="button" class="btn btn-sm" @click="resetFilters">Reset</button>
        <span class="spacer" />
        <AppSavedViews resource="alerts" :filters="filters" :columns="columns" :page-size="50" @apply="applySavedView" />
        <button type="button" class="btn btn-sm" :disabled="loading" @click="load(cursorStack[cursorStack.length - 1] || '')">Refresh</button>
      </div>
      <div class="table-toolbar"><span class="small muted">{{ unread }} unread · {{ alerts.length }} on this page</span></div>
      <AppSkeleton v-if="loading && alerts.length === 0" :rows="4" />
      <div v-else-if="alerts.length === 0" class="empty-state"><div class="empty-title">No alerts</div><div>Alerts appear when enabled alert rules evaluate true or are created by manual evaluation.</div></div>
      <div v-else>
        <div v-for="alert in alerts" :key="alert.id" class="notification-item" :class="[{ unread: !alert.read }, `alert-severity-${alert.severity}`]">
          <div class="spacer">
            <div class="row gap-1 mb-1">
              <AppBadge :status="alert.severity" :tone="alert.severity === 'critical' ? 'danger' : alert.severity === 'warning' ? 'warning' : 'info'" />
              <AppBadge :status="alert.status" />
              <span class="tag">{{ categoryOf(alert) }}</span>
              <span class="small muted">{{ formatDateTime(alert.starts_at) }} · evaluated {{ formatRelative(alert.last_evaluated_at) }}</span>
              <span v-if="!alert.read" class="badge badge-info">Unread</span>
            </div>
            <div class="strong">{{ alert.summary }}</div>
            <div class="small muted mt-1">
              <span v-if="alert.acknowledged_by">Acknowledged by {{ alert.acknowledged_by }} at {{ formatDateTime(alert.acknowledged_at) }}</span>
              <span v-if="alert.silenced_until"> · Silenced until {{ formatDateTime(alert.silenced_until) }}</span>
              <span v-if="alert.resolved_at"> · Resolved {{ formatDateTime(alert.resolved_at) }}</span>
            </div>
            <div class="row mt-2">
              <button v-if="!alert.read" type="button" class="btn btn-sm" @click="markRead(alert)">Mark read</button>
              <button v-if="alert.status === 'firing' && auth.can('alert:write')" type="button" class="btn btn-sm" @click="acknowledge(alert)">Acknowledge</button>
              <button type="button" class="btn btn-sm" @click="dismiss(alert)">Dismiss</button>
              <button v-if="alert.status !== 'resolved' && auth.can('alert:write')" type="button" class="btn btn-sm" @click="openSilence(alert)">Silence</button>
              <button v-if="alert.status !== 'resolved' && auth.can('alert:write')" type="button" class="btn btn-sm btn-danger" @click="resolve(alert)">Resolve</button>
              <button v-if="auth.can('monitoring:read')" type="button" class="btn btn-sm btn-ghost" @click="expanded = expanded === alert.id ? null : alert.id">{{ expanded === alert.id ? 'Hide details' : 'Evidence' }}</button>
              <button v-if="alert.instance_id" type="button" class="btn btn-sm btn-ghost" @click="$router.push(`/instances/${alert.instance_id}`)">Instance</button>
            </div>
            <div v-if="expanded === alert.id" class="mt-2"><pre class="code-block">{{ JSON.stringify({ id: alert.id, rule_id: alert.rule_id, fingerprint: alert.fingerprint, details: alert.details }, null, 2) }}</pre></div>
          </div>
        </div>
      </div>
      <div class="table-footer"><span class="pagination-info">{{ alerts.length }} alert(s)</span><div class="pagination"><button type="button" class="btn btn-sm" :disabled="cursorStack.length === 0 || loading" @click="prevPage">Previous</button><button type="button" class="btn btn-sm" :disabled="!nextCursor || loading" @click="nextPage">Next</button></div></div>
    </div>

    <AppModal :open="silenceOpen" title="Silence alert" size="sm" @close="silenceOpen = false">
      <div class="stack-sm">
        <p>Silence “{{ silenceTarget?.summary }}” until:</p>
        <input v-model="silenceUntil" type="datetime-local" class="input" aria-label="Silence until" />
        <span class="small muted">Maximum silence duration is 30 days. Evaluation keeps running; expired silences return to firing when the condition still holds.</span>
      </div>
      <template #footer><button type="button" class="btn" @click="silenceOpen = false">Cancel</button><button type="button" class="btn btn-primary" @click="saveSilence">Silence alert</button></template>
    </AppModal>
  </div>
</template>