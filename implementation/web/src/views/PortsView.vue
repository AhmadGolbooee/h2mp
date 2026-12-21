<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { InstanceView, OperationAccepted, PortAllocation } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatDateTime, formatRelative } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const ports = ref<PortAllocation[]>([])
const instances = ref<InstanceView[]>([])
const history = ref<any[]>([])
const loading = ref(true)
const error = ref('')
const createOpen = ref(false)
const formError = ref('')
const busy = ref(false)
const form = ref<any>({ instance_id: '', protocol: 'udp', purpose: 'core', mode: 'reserve', port_start: 443, port_end: 443, pool_start: 20000, pool_end: 20100, count: 1 })
const filterStatus = ref('')

async function waitTask(task: OperationAccepted, timeoutMs = 20000) {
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
    const [p, i, h] = await Promise.all([
      api.get<{ items: PortAllocation[] }>('/ports', { query: { status: filterStatus.value } }),
      api.get<{ items: InstanceView[] }>('/instances', { query: { limit: 200 } }).catch(() => ({ items: [] })),
      api.get<{ items: any[] }>('/ports/history', { query: { limit: 50 } }).catch(() => ({ items: [] })),
    ])
    ports.value = p.items || []; instances.value = i.items || []; history.value = h.items || []
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
function openCreate() { formError.value = ''; createOpen.value = true }
async function createPort() {
  formError.value = ''; busy.value = true
  try {
    const body: Record<string, any> = {
      instance_id: form.value.instance_id || null, protocol: form.value.protocol, purpose: form.value.purpose,
    }
    if (form.value.mode === 'auto') {
      body.pool_start = Number(form.value.pool_start); body.pool_end = Number(form.value.pool_end); body.count = Number(form.value.count)
    } else {
      body.port_start = Number(form.value.port_start); body.port_end = Number(form.value.port_end || form.value.port_start)
    }
    await api.post('/ports', body)
    createOpen.value = false; ui.success('Port allocation created'); await load()
  } catch (err) { formError.value = errorMessage(err) } finally { busy.value = false }
}
async function releasePort(p: PortAllocation) {
  const ok = await ui.confirm({ title: 'Release port allocation', message: `Release ${p.protocol} ${p.port_start}${p.port_end !== p.port_start ? '–' + p.port_end : ''}?`, resource: p.purpose, impact: 'Marks the allocation released and frees the range for reuse; firewall rules are managed separately.', danger: true, confirmLabel: 'Release' })
  if (!ok) return
  try { await api.delete(`/ports/${p.id}`); ui.success('Port released'); await load() } catch (err) { ui.error('Release failed', errorMessage(err)) }
}
async function checkPort(p: PortAllocation) {
  busy.value = true
  try {
    const task = await api.post<OperationAccepted>(`/ports/${p.id}/check`, {})
    const op = await waitTask(task)
    if (op?.status === 'succeeded') ui.success('Availability probe completed', 'Result is based on an actual local bind probe through the Helper.')
    else ui.warning('Availability probe unavailable', op?.error_message || 'Result remains unknown, not available')
    await load()
  } catch (err) { ui.error('Check failed', errorMessage(err)) } finally { busy.value = false }
}
function instanceName(id?: string | null) { return ports.value.find((p) => p.instance_id === id)?.instance_name || instances.value.find((i) => i.instance.id === id)?.instance.name || (id ? id.slice(0, 8) : '—') }
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Port management</h1><div class="page-subtitle">Port/range inventory, reservation, conflict detection and actual local availability probes through the restricted Helper.</div></div>
      <div class="row"><button type="button" class="btn" :disabled="loading" @click="load">Refresh</button><button v-if="auth.can('firewall:write') || auth.can('instance:config:write')" type="button" class="btn btn-primary" @click="openCreate">Allocate port</button></div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <div class="card mb-4"><div class="card-body filter-bar">
      <div class="form-field"><label for="port-status">Status</label><select id="port-status" v-model="filterStatus" class="select select-sm" @change="load"><option value="">All</option><option value="active">Active</option><option value="reserved">Reserved</option><option value="released">Released</option></select></div>
    </div></div>
    <AppSkeleton v-if="loading && ports.length === 0" :rows="5" />
    <div v-else class="card mb-4">
      <div class="table-wrap"><table class="table">
        <thead><tr><th>Protocol / ports</th><th>Purpose</th><th>Instance</th><th>Status</th><th>Config</th><th>Firewall</th><th>Availability</th><th>Checked</th><th>Actions</th></tr></thead>
        <tbody>
          <tr v-for="p in ports" :key="p.id">
            <td><span class="strong">{{ p.protocol.toUpperCase() }}</span> <span class="mono">{{ p.port_start }}<span v-if="p.port_end !== p.port_start">–{{ p.port_end }}</span></span></td>
            <td><span class="tag">{{ p.purpose }}</span></td>
            <td class="small">{{ p.instance_name || instanceName(p.instance_id) }}</td>
            <td><AppBadge :status="p.status" /></td>
            <td><AppBadge :tone="p.config_status === 'tracked' || p.config_status === 'allocated' ? 'success' : 'neutral'" :label="p.config_status || 'unknown'" /></td>
            <td><AppBadge :tone="p.firewall_status === 'rule_present' ? 'success' : p.firewall_status === 'pending_apply' ? 'warning' : 'neutral'" :label="p.firewall_status || 'none'" /></td>
            <td><AppBadge :tone="p.check_status === 'available' ? 'success' : p.check_status === 'unavailable' ? 'danger' : p.check_status === 'unsupported' ? 'warning' : 'neutral'" :label="p.check_status || 'unknown'" /></td>
            <td class="small muted">{{ p.last_checked_at ? formatRelative(p.last_checked_at) : 'never' }}</td>
            <td><div class="row gap-1">
              <button v-if="p.status !== 'released' && auth.can('firewall:read')" type="button" class="btn btn-sm" :disabled="busy" @click="checkPort(p)">Check availability</button>
              <button v-if="p.status !== 'released' && (auth.can('firewall:write') || auth.can('instance:config:write'))" type="button" class="btn btn-sm btn-danger" @click="releasePort(p)">Release</button>
            </div></td>
          </tr>
          <tr v-if="ports.length === 0"><td colspan="9" class="table-empty">No port allocations yet.</td></tr>
        </tbody>
      </table></div>
      <div class="card-body small muted">A database row is not proof that a port is free. Availability is <span class="strong">Unknown</span> until an actual Helper bind probe succeeds; when the Helper/Agent is unavailable the result stays Unknown (never Available). Released allocations release database reservations only. Actual OS conflicts are reported as Unavailable.</div>
    </div>
    <div class="card"><div class="card-header"><h2>Port operation history</h2><span class="small muted">{{ history.length }} recent probe operation(s)</span></div>
      <div class="table-wrap"><table class="table"><thead><tr><th>Operation</th><th>Status</th><th>Created</th><th>Result summary</th></tr></thead><tbody>
        <tr v-for="t in history" :key="t.id"><td class="mono small">{{ t.id.slice(0, 8) }}</td><td><AppBadge :status="t.status" /></td><td class="small">{{ formatDateTime(t.created_at) }}</td><td class="small muted">{{ t.error_code || t.status }}</td></tr>
        <tr v-if="history.length === 0"><td colspan="4" class="table-empty">No port probes yet</td></tr>
      </tbody></table></div>
    </div>

    <AppModal :open="createOpen" title="Allocate ports" size="md" @close="createOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div class="form-grid">
        <div class="form-field"><label for="port-instance">Instance (optional)</label><select id="port-instance" v-model="form.instance_id" class="select"><option value="">Server-wide</option><option v-for="i in instances" :key="i.instance.id" :value="i.instance.id">{{ i.instance.name }}</option></select></div>
        <div class="form-field"><label for="port-proto">Protocol</label><select id="port-proto" v-model="form.protocol" class="select"><option value="udp">UDP</option><option value="tcp">TCP</option></select></div>
        <div class="form-field"><label for="port-purpose">Purpose</label><select id="port-purpose" v-model="form.purpose" class="select"><option value="core">Core listener</option><option value="hopping">Port hopping</option><option value="masquerade">Masquerade</option><option value="panel">Panel</option><option value="adapter">Loopback adapter</option></select></div>
        <div class="form-field"><label for="port-mode">Allocation mode</label><select id="port-mode" v-model="form.mode" class="select"><option value="reserve">Reserve exact range</option><option value="auto">Auto-allocate from pool</option></select></div>
        <template v-if="form.mode === 'auto'">
          <div class="form-field"><label for="port-pool-start">Pool start</label><input id="port-pool-start" v-model.number="form.pool_start" type="number" min="1" max="65535" class="input" /></div>
          <div class="form-field"><label for="port-pool-end">Pool end</label><input id="port-pool-end" v-model.number="form.pool_end" type="number" min="1" max="65535" class="input" /></div>
          <div class="form-field"><label for="port-count">Count</label><input id="port-count" v-model.number="form.count" type="number" min="1" max="1024" class="input" /></div>
        </template>
        <template v-else>
          <div class="form-field"><label for="port-start">Port start</label><input id="port-start" v-model.number="form.port_start" type="number" min="1" max="65535" class="input" /></div>
          <div class="form-field"><label for="port-end">Port end</label><input id="port-end" v-model.number="form.port_end" type="number" min="1" max="65535" class="input" /></div>
        </template>
      </div>
      <template #footer><button type="button" class="btn" @click="createOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="busy" @click="createPort">Allocate</button></template>
    </AppModal>
  </div>
</template>