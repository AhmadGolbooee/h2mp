<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { FirewallPlanView, FirewallRule, InstanceView, OperationAccepted } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatRelative } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const plan = ref<FirewallPlanView | null>(null)
const instances = ref<InstanceView[]>([])
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const formError = ref('')
const editOpen = ref(false)
const editing = ref<FirewallRule | null>(null)
const form = ref<any>({ instance_id: '', rule_group: 'default', description: '', priority: 100, family: 'ipv4', protocol: 'udp', port_start: 443, port_end: 443, action: 'accept', source_cidrs: '', redirect_to_port: null, enabled: true })
const rollbackOpen = ref(false)
const rollbackSnapshot = ref('')

const rules = computed(() => plan.value?.rules || [])
const instanceName = (id?: string | null) => instances.value.find((i) => i.instance.id === id)?.instance.name || (id ? id.slice(0, 8) : '—')

async function waitTask(task: OperationAccepted, timeoutMs = 25000) {
  const deadline = Date.now() + timeoutMs
  while (Date.now() < deadline) {
    const op = await api.get<any>(`/operations/${task.operation_id}`)
    if (['succeeded', 'failed', 'cancelled', 'rolled_back', 'failed_rollback'].includes(op.status)) return op
    await new Promise((resolve) => setTimeout(resolve, 500))
  }
  return null
}
async function load() {
  loading.value = true; error.value = ''
  try {
    const [p, i] = await Promise.all([
      api.get<FirewallPlanView>('/firewall'),
      api.get<{ items: InstanceView[] }>('/instances', { query: { limit: 200 } }).catch(() => ({ items: [] })),
    ])
    plan.value = p; instances.value = i.items || []
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
function openCreate() {
  editing.value = null; formError.value = ''
  form.value = { instance_id: '', rule_group: 'default', description: '', priority: 100, family: 'ipv4', protocol: 'udp', port_start: 443, port_end: 443, action: 'accept', source_cidrs: '', redirect_to_port: null, enabled: true }
  editOpen.value = true
}
function openEdit(r: FirewallRule) {
  editing.value = r; formError.value = ''
  form.value = { instance_id: r.instance_id || '', rule_group: r.rule_group, description: r.description, priority: r.priority, family: r.family, protocol: r.protocol, port_start: r.port_start, port_end: r.port_end, action: r.action, source_cidrs: (r.source_cidrs || []).join(', '), redirect_to_port: r.redirect_to_port ?? null, enabled: r.enabled }
  editOpen.value = true
}
async function saveRule() {
  formError.value = ''
  const body = {
    instance_id: form.value.instance_id || null, rule_group: form.value.rule_group, description: form.value.description,
    priority: Number(form.value.priority), family: form.value.family, protocol: form.value.protocol,
    port_start: Number(form.value.port_start), port_end: Number(form.value.port_end), action: form.value.action,
    source_cidrs: String(form.value.source_cidrs || '').split(/[\s,]+/).map((s: string) => s.trim()).filter(Boolean),
    redirect_to_port: form.value.action === 'redirect' ? Number(form.value.redirect_to_port) : null,
    enabled: form.value.enabled,
  }
  busy.value = true
  try {
    if (editing.value) await api.patch(`/firewall-rules/${editing.value.id}`, body)
    else await api.post('/firewall-rules', body)
    editOpen.value = false; ui.success(editing.value ? 'Rule updated' : 'Rule created'); await load()
  } catch (err) { formError.value = errorMessage(err) } finally { busy.value = false }
}
async function removeRule(r: FirewallRule) {
  const ok = await ui.confirm({ title: 'Delete managed firewall rule', message: `Delete ${r.description || r.id.slice(0, 8)}?`, resource: `${r.protocol} ${r.port_start}-${r.port_end}`, impact: 'The desired rule is removed; apply is still required to change the actual inet h2mp table.', danger: true, confirmLabel: 'Delete rule' })
  if (!ok) return
  try { await api.delete(`/firewall-rules/${r.id}`); ui.success('Rule deleted'); await load() } catch (err) { ui.error('Delete failed', errorMessage(err)) }
}
async function observe() {
  busy.value = true
  try {
    const task = await api.post<OperationAccepted>('/firewall/observe', {})
    const op = await waitTask(task)
    if (op?.status === 'succeeded') ui.success('Firewall state observed', 'Actual inet h2mp hash updated.')
    else ui.warning('Observation failed or unavailable', op?.error_message || 'Agent/Helper did not complete')
    await load()
  } catch (err) { ui.error('Observation failed', errorMessage(err)) } finally { busy.value = false }
}
async function apply() {
  if (!plan.value) return
  const ok = await ui.confirm({
    title: 'Apply H2MP firewall rules', message: `Apply ${plan.value.desired_rules} managed rule(s) to inet h2mp?`,
    resource: plan.value.server_id, impact: 'Only the H2MP-owned inet h2mp table is snapshotted and atomically replaced. Unrelated IPv4/IPv6 tables are untouched; failures roll back to the snapshot. Rules are restricted to accept/redirect to avoid lockout.',
    danger: true, confirmLabel: 'Apply firewall',
  })
  if (!ok) return
  busy.value = true
  try {
    const task = await api.post<OperationAccepted>('/firewall/apply', { confirm: true })
    const op = await waitTask(task)
    if (op?.status === 'succeeded') ui.success('Firewall applied', 'Actual state verified by Helper.')
    else ui.warning('Firewall apply failed/pending', op?.error_message || 'Check operations history')
    await load()
  } catch (err) { ui.error('Apply failed', errorMessage(err)) } finally { busy.value = false }
}
function openRollback() { rollbackSnapshot.value = ''; formError.value = ''; rollbackOpen.value = true }
async function rollback() {
  formError.value = ''; busy.value = true
  try {
    const task = await api.post<OperationAccepted>('/firewall/rollback', { snapshot_id: rollbackSnapshot.value.trim(), confirm: true })
    rollbackOpen.value = false
    const op = await waitTask(task)
    if (op?.status === 'succeeded') ui.success('Firewall snapshot restored')
    else ui.warning('Rollback failed/pending', op?.error_message || 'Check operations history')
    await load()
  } catch (err) { formError.value = errorMessage(err) } finally { busy.value = false }
}
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Firewall</h1><div class="page-subtitle">Typed H2MP-owned inet h2mp desired rules, Helper plan/apply/rollback and drift detection. Raw nftables expressions and global flush are never accepted.</div></div>
      <div class="row">
        <button type="button" class="btn" :disabled="busy" @click="observe">Observe actual state</button>
        <button v-if="auth.can('firewall:write')" type="button" class="btn" @click="openRollback">Rollback snapshot</button>
        <button v-if="auth.can('firewall:write')" type="button" class="btn btn-primary" :disabled="busy" @click="apply">Apply rules</button>
      </div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <AppSkeleton v-if="loading && !plan" :rows="5" />
    <template v-else-if="plan">
      <div class="grid grid-4 mb-4">
        <div class="card kpi-card"><div class="kpi-label">Desired rules</div><div class="kpi-value">{{ plan.desired_rules }}</div><div class="kpi-meta">{{ plan.desired_chains }} chain(s) · {{ plan.desired_sha256.slice(0, 12) }}…</div></div>
        <div class="card kpi-card"><div class="kpi-label">Actual state</div><div class="kpi-value"><AppBadge :tone="plan.actual_known ? 'success' : 'warning'" :label="plan.actual_known ? 'Observed' : 'Unknown'" /></div><div class="kpi-meta">{{ plan.observed.observed_at ? formatRelative(plan.observed.observed_at) : 'never observed' }} · {{ plan.observed.source }}</div></div>
        <div class="card kpi-card"><div class="kpi-label">Drift</div><div class="kpi-value"><AppBadge :tone="plan.drift ? 'warning' : 'success'" :label="plan.drift ? 'Drift detected' : 'In sync'" /></div><div class="kpi-meta">desired vs applied/observed</div></div>
        <div class="card kpi-card"><div class="kpi-label">Observed hash</div><div class="kpi-value mono small-title">{{ (plan.observed.actual_sha256 || '—').slice(0, 16) }}</div><div class="kpi-meta">{{ plan.observed.table_present ? 'table present' : 'table absent' }}</div></div>
      </div>
      <div v-if="plan.warnings.length" class="alert-banner warning mb-3"><div v-for="(w, i) in plan.warnings" :key="i">{{ w }}</div></div>
      <div v-if="plan.observed.last_error" class="alert-banner danger mb-3">Last operation error: {{ plan.observed.last_error }}</div>
      <div class="card mb-4">
        <div class="card-header"><h2>Managed rules</h2><div class="row"><button v-if="auth.can('firewall:write')" type="button" class="btn btn-sm btn-primary" @click="openCreate">New managed rule</button></div></div>
        <div class="table-wrap"><table class="table">
          <thead><tr><th>Group / description</th><th>Family</th><th>Protocol</th><th>Ports</th><th>Action</th><th>Target</th><th>Source</th><th>Instance</th><th>Priority</th><th>Enabled</th><th>Applied</th><th>Actions</th></tr></thead>
          <tbody>
            <tr v-for="r in rules" :key="r.id">
              <td><div class="strong">{{ r.rule_group }}</div><div class="small muted">{{ r.description || '—' }}</div></td>
              <td>{{ r.family }}</td><td>{{ r.protocol }}</td><td>{{ r.port_start }}<span v-if="r.port_end !== r.port_start">–{{ r.port_end }}</span></td>
              <td><AppBadge :tone="r.action === 'redirect' ? 'info' : 'success'" :label="r.action" /></td>
              <td>{{ r.redirect_to_port ? ':' + r.redirect_to_port : '—' }}</td>
              <td class="small">{{ (r.source_cidrs || []).join(', ') || 'any' }}</td>
              <td class="small">{{ instanceName(r.instance_id) }}</td>
              <td>{{ r.priority }}</td>
              <td><AppBadge :tone="r.enabled ? 'success' : 'neutral'" :label="r.enabled ? 'Enabled' : 'Disabled'" /></td>
              <td><AppBadge :tone="r.applied_hash ? 'success' : 'warning'" :label="r.applied_hash ? 'Applied' : 'Pending'" /></td>
              <td><div class="row gap-1"><button v-if="auth.can('firewall:write')" type="button" class="btn btn-sm" @click="openEdit(r)">Edit</button><button v-if="auth.can('firewall:write')" type="button" class="btn btn-sm btn-danger" @click="removeRule(r)">Delete</button></div></td>
            </tr>
            <tr v-if="rules.length === 0"><td colspan="12" class="table-empty">No managed firewall rules. Create accept/redirect rules for H2MP listeners or hopping ranges.</td></tr>
          </tbody>
        </table></div>
        <div class="card-body small muted">Ownership boundary: only table <span class="mono">inet h2mp</span>. Apply snapshots the previous H2MP table, atomically loads the new typed script with <span class="mono">nft -f -</span>, verifies it and rolls back on failure. Unrelated tables and resolver configuration are never touched. Drop rules are intentionally unavailable for managed rules to prevent administrator lockout.</div>
      </div>
      <div class="card"><div class="card-header"><h2>Plan preview</h2><span class="small muted">Deterministic script hash {{ plan.desired_sha256 }}</span></div><div class="card-body"><pre class="code-block">{{ plan.compiled_script || '(empty desired state removes the H2MP table on apply)' }}</pre></div></div>
    </template>

    <AppModal :open="editOpen" :title="editing ? 'Edit managed firewall rule' : 'New managed firewall rule'" size="lg" @close="editOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div class="form-grid">
        <div class="form-field"><label for="fw-group">Rule group</label><input id="fw-group" v-model="form.rule_group" class="input" maxlength="64" /></div>
        <div class="form-field"><label for="fw-desc">Description</label><input id="fw-desc" v-model="form.description" class="input" maxlength="256" /></div>
        <div class="form-field"><label for="fw-family">Family</label><select id="fw-family" v-model="form.family" class="select"><option value="ipv4">IPv4 (inet wildcard when no source CIDR)</option><option value="ipv6">IPv6 (inet wildcard when no source CIDR)</option></select></div>
        <div class="form-field"><label for="fw-proto">Protocol</label><select id="fw-proto" v-model="form.protocol" class="select"><option value="udp">UDP</option><option value="tcp">TCP</option></select></div>
        <div class="form-field"><label for="fw-start">Port start</label><input id="fw-start" v-model.number="form.port_start" type="number" min="1" max="65535" class="input" /></div>
        <div class="form-field"><label for="fw-end">Port end</label><input id="fw-end" v-model.number="form.port_end" type="number" min="1" max="65535" class="input" /></div>
        <div class="form-field"><label for="fw-action">Action</label><select id="fw-action" v-model="form.action" class="select"><option value="accept">Accept</option><option value="redirect">Redirect to local port</option></select></div>
        <div v-if="form.action === 'redirect'" class="form-field"><label for="fw-target">Redirect to port</label><input id="fw-target" v-model.number="form.redirect_to_port" type="number" min="1" max="65535" class="input" /></div>
        <div class="form-field"><label for="fw-instance">Instance (optional)</label><select id="fw-instance" v-model="form.instance_id" class="select"><option value="">Server-wide</option><option v-for="i in instances" :key="i.instance.id" :value="i.instance.id">{{ i.instance.name }}</option></select></div>
        <div class="form-field"><label for="fw-priority">Priority (1–1000)</label><input id="fw-priority" v-model.number="form.priority" type="number" min="1" max="1000" class="input" /></div>
        <div class="form-field full"><label for="fw-source">Source CIDRs (optional, comma separated)</label><input id="fw-source" v-model="form.source_cidrs" class="input mono" placeholder="203.0.113.0/24, 2001:db8::/32" /></div>
        <div class="form-field"><label class="checkbox-row"><input v-model="form.enabled" type="checkbox" /> Enabled</label></div>
      </div>
      <template #footer><button type="button" class="btn" @click="editOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="busy" @click="saveRule">{{ busy ? 'Saving…' : 'Save rule' }}</button></template>
    </AppModal>

    <AppModal :open="rollbackOpen" title="Rollback firewall snapshot" size="sm" @close="rollbackOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div class="stack-sm">
        <p class="small muted">Restores an exact prior Helper snapshot of <span class="mono">inet h2mp</span> only. Unrelated tables remain untouched. Snapshot IDs come from previous apply results/operations.</p>
        <div class="form-field"><label for="fw-snapshot">Snapshot ID</label><input id="fw-snapshot" v-model="rollbackSnapshot" class="input mono" autocomplete="off" /></div>
      </div>
      <template #footer><button type="button" class="btn" @click="rollbackOpen = false">Cancel</button><button type="button" class="btn btn-danger" :disabled="busy || !rollbackSnapshot" @click="rollback">Rollback</button></template>
    </AppModal>
  </div>
</template>