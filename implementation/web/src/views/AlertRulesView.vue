<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { AlertRule } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { titleCase } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const rules = ref<AlertRule[]>([])
const loading = ref(true)
const error = ref('')
const modalOpen = ref(false)
const editing = ref<AlertRule | null>(null)
const form = ref<any>({ name: '', category: 'resource', metric: 'cpu_percent', comparator: 'gt', threshold: 85, window_seconds: 300, evaluation_interval_seconds: 60, cooldown_seconds: 300, severity: 'warning', enabled: true, params: '{}' })
const formError = ref('')
const saving = ref(false)

const categoryHints: Record<string, string> = {
  resource: 'Metric names: cpu_percent, memory_percent, disk_percent, load1 (average over window)',
  traffic: 'Compares total accepted bytes in window (metric traffic_bytes) against threshold',
  quota: 'Metric quota_percent compares used+reserved percent; any exhausted blocking quota fires',
  expiry: 'Metric user_expiry or subscription_expiry; threshold is days until expiry',
  health: 'Metric local_agent checks Agent online (1); metric instance_failed fires on failed/degraded instances',
  accounting: 'Open accounting gaps count compared against threshold',
  operations: 'Failed operations count within window compared against threshold',
  security: 'Failed authentication audit events within window compared against threshold',
  certificate_expiry: 'Certificates in inventory expiring within threshold days (default 7)',
}

async function load() {
  loading.value = true; error.value = ''
  try { rules.value = (await api.get<{ items: AlertRule[] }>('/alert-rules')).items || [] } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
function openCreate() {
  editing.value = null; formError.value = ''
  form.value = { name: '', category: 'resource', metric: 'cpu_percent', comparator: 'gt', threshold: 85, window_seconds: 300, evaluation_interval_seconds: 60, cooldown_seconds: 300, severity: 'warning', enabled: true, params: '{}' }
  modalOpen.value = true
}
function openEdit(rule: AlertRule) {
  editing.value = rule; formError.value = ''
  form.value = { name: rule.name, category: rule.category, metric: rule.metric, comparator: rule.comparator, threshold: rule.threshold, window_seconds: rule.window_seconds, evaluation_interval_seconds: rule.evaluation_interval_seconds, cooldown_seconds: rule.cooldown_seconds, severity: rule.severity, enabled: rule.enabled, params: JSON.stringify(rule.params || {}, null, 2) }
  modalOpen.value = true
}
async function saveRule() {
  formError.value = ''
  let params: any
  try { params = JSON.parse(form.value.params || '{}') } catch { formError.value = 'Params must be valid JSON'; return }
  if (!form.value.name.trim()) { formError.value = 'Name is required'; return }
  saving.value = true
  try {
    const body = { ...form.value, params, threshold: Number(form.value.threshold), window_seconds: Number(form.value.window_seconds), evaluation_interval_seconds: Number(form.value.evaluation_interval_seconds), cooldown_seconds: Number(form.value.cooldown_seconds) }
    if (editing.value) await api.patch(`/alert-rules/${editing.value.id}`, body, { headers: { 'If-Match': `"${editing.value.version}"` } })
    else await api.post('/alert-rules', body)
    modalOpen.value = false; ui.success(editing.value ? 'Alert rule updated' : 'Alert rule created'); await load()
  } catch (err) { formError.value = errorMessage(err) } finally { saving.value = false }
}
async function toggleRule(rule: AlertRule) {
  try {
    await api.patch(`/alert-rules/${rule.id}`, { ...rule, enabled: !rule.enabled, params: rule.params }, { headers: { 'If-Match': `"${rule.version}"` } })
    ui.success(rule.enabled ? 'Rule disabled' : 'Rule enabled'); await load()
  } catch (err) { ui.error('Unable to update rule', errorMessage(err)) }
}
async function remove(rule: AlertRule) {
  const ok = await ui.confirm({ title: 'Delete alert rule', message: `Delete rule “${rule.name}”?`, resource: rule.name, impact: 'Existing alerts remain in history; this rule stops producing new alerts. Deletion is audited.', danger: true, confirmLabel: 'Delete rule' })
  if (!ok) return
  try { await api.delete(`/alert-rules/${rule.id}`); ui.success('Rule deleted'); await load() } catch (err) { ui.error('Delete failed', errorMessage(err)) }
}
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Alert rules</h1><div class="page-subtitle">Deterministic, explainable threshold/event rules with cooldown and fingerprint deduplication. Rules never auto-punish users.</div></div>
      <div class="row"><router-link to="/alerts" class="btn">Alerts</router-link><button v-if="auth.can('alert:write')" type="button" class="btn btn-primary" @click="openCreate">New rule</button></div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <AppSkeleton v-if="loading && rules.length === 0" :rows="4" />
    <div v-else class="card">
      <div class="table-wrap"><table class="table"><thead><tr><th>Name</th><th>Category</th><th>Condition</th><th>Window / interval / cooldown</th><th>Severity</th><th>Enabled</th><th>Actions</th></tr></thead><tbody>
        <tr v-for="rule in rules" :key="rule.id">
          <td class="strong">{{ rule.name }}</td>
          <td>{{ titleCase(rule.category) }}</td>
          <td class="small"><span class="mono">{{ rule.metric || 'event' }}</span> {{ rule.comparator }} {{ rule.threshold }}</td>
          <td class="small">{{ rule.window_seconds }}s / {{ rule.evaluation_interval_seconds }}s / {{ rule.cooldown_seconds }}s</td>
          <td><AppBadge :status="rule.severity" :tone="rule.severity === 'critical' ? 'danger' : rule.severity === 'warning' ? 'warning' : 'info'" /></td>
          <td><AppBadge :tone="rule.enabled ? 'success' : 'neutral'" :label="rule.enabled ? 'Enabled' : 'Disabled'" /></td>
          <td><div class="row gap-1"><button v-if="auth.can('alert:write')" type="button" class="btn btn-sm" @click="openEdit(rule)">Edit</button><button v-if="auth.can('alert:write')" type="button" class="btn btn-sm" @click="toggleRule(rule)">{{ rule.enabled ? 'Disable' : 'Enable' }}</button><button v-if="auth.can('alert:write')" type="button" class="btn btn-sm btn-danger" @click="remove(rule)">Delete</button></div></td>
        </tr>
        <tr v-if="rules.length === 0"><td colspan="7" class="table-empty">No alert rules. Create one or use defaults seeded by the server runtime.</td></tr>
      </tbody></table></div>
    </div>

    <AppModal :open="modalOpen" :title="editing ? 'Edit alert rule' : 'Create alert rule'" size="lg" @close="modalOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div class="form-grid">
        <div class="form-field"><label for="ar-name">Name</label><input id="ar-name" v-model="form.name" class="input" maxlength="100" /></div>
        <div class="form-field"><label for="ar-cat">Category</label><select id="ar-cat" v-model="form.category" class="select"><option v-for="c in ['resource','traffic','quota','expiry','health','accounting','operations','security','certificate_expiry']" :key="c" :value="c">{{ titleCase(c) }}</option></select></div>
        <div class="form-field"><label for="ar-metric">Metric / target</label><input id="ar-metric" v-model="form.metric" class="input" maxlength="128" /></div>
        <div class="form-field"><label for="ar-cmp">Comparator</label><select id="ar-cmp" v-model="form.comparator" class="select"><option v-for="c in ['gt','gte','lt','lte','eq','neq']" :key="c" :value="c">{{ c }}</option></select></div>
        <div class="form-field"><label for="ar-threshold">Threshold</label><input id="ar-threshold" v-model.number="form.threshold" type="number" step="any" class="input" /></div>
        <div class="form-field"><label for="ar-severity">Severity</label><select id="ar-severity" v-model="form.severity" class="select"><option value="info">Info</option><option value="warning">Warning</option><option value="critical">Critical</option></select></div>
        <div class="form-field"><label for="ar-window">Window seconds (1–604800)</label><input id="ar-window" v-model.number="form.window_seconds" type="number" min="1" max="604800" class="input" /></div>
        <div class="form-field"><label for="ar-interval">Evaluation interval seconds (5–86400)</label><input id="ar-interval" v-model.number="form.evaluation_interval_seconds" type="number" min="5" max="86400" class="input" /></div>
        <div class="form-field"><label for="ar-cooldown">Cooldown seconds (0–604800)</label><input id="ar-cooldown" v-model.number="form.cooldown_seconds" type="number" min="0" max="604800" class="input" /></div>
        <div class="form-field"><label class="checkbox-row"><input v-model="form.enabled" type="checkbox" /> Enabled</label></div>
        <div class="form-field full"><label for="ar-params">Extra parameters (JSON object)</label><textarea id="ar-params" v-model="form.params" class="textarea mono" rows="4" /></div>
        <div class="form-field full"><div class="alert-banner">{{ categoryHints[form.category] }}</div></div>
      </div>
      <template #footer><button type="button" class="btn" @click="modalOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="saving" @click="saveRule">{{ saving ? 'Saving…' : 'Save rule' }}</button></template>
    </AppModal>
  </div>
</template>