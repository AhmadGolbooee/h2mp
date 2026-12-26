<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { HoppingPreview, HoppingProfile, InstanceView, OperationAccepted } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatRelative } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const profiles = ref<HoppingProfile[]>([])
const instances = ref<InstanceView[]>([])
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const formError = ref('')
const editOpen = ref(false)
const editing = ref<HoppingProfile | null>(null)
const form = ref<any>({ name: '', instance_id: '', port_set: '20000-20100', interval_mode: 'fixed', interval_seconds: 30, min_interval_seconds: 15, max_interval_seconds: 45, enabled: true })
const previewOpen = ref(false)
const preview = ref<HoppingPreview | null>(null)

async function waitTask(task: OperationAccepted, timeoutMs = 25000) {
  const deadline = Date.now() + timeoutMs
  while (Date.now() < deadline) {
    const op = await api.get<any>(`/operations/${task.operation_id}`)
    if (['succeeded', 'failed', 'cancelled', 'rolled_back', 'failed_rollback'].includes(op.status)) return op
    await new Promise((resolve) => setTimeout(resolve, 500))
  }
  return null
}
function instanceName(id: string) { return instances.value.find((i) => i.instance.id === id)?.instance.name || id.slice(0, 8) }
async function load() {
  loading.value = true; error.value = ''
  try {
    const [p, i] = await Promise.all([
      api.get<{ items: HoppingProfile[] }>('/hopping-profiles'),
      api.get<{ items: InstanceView[] }>('/instances', { query: { limit: 200 } }).catch(() => ({ items: [] })),
    ])
    profiles.value = p.items || []; instances.value = i.items || []
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
function openCreate() {
  editing.value = null; formError.value = ''
  form.value = { name: '', instance_id: instances.value[0]?.instance.id || '', port_set: '20000-20100', interval_mode: 'fixed', interval_seconds: 30, min_interval_seconds: 15, max_interval_seconds: 45, enabled: true }
  editOpen.value = true
}
function profilePortSet(p: HoppingProfile) {
  return p.port_set || (p.port_start === p.port_end ? String(p.port_start) : `${p.port_start}-${p.port_end}`)
}
function openEdit(p: HoppingProfile) {
  editing.value = p; formError.value = ''
  form.value = { name: p.name, instance_id: p.instance_id, port_set: profilePortSet(p), interval_mode: p.interval_mode, interval_seconds: p.interval_seconds ?? 30, min_interval_seconds: p.min_interval_seconds ?? 15, max_interval_seconds: p.max_interval_seconds ?? 45, enabled: p.enabled }
  editOpen.value = true
}
async function save() {
  formError.value = ''; busy.value = true
  try {
    const body: any = { name: form.value.name, instance_id: form.value.instance_id, port_set: form.value.port_set, interval_mode: form.value.interval_mode, enabled: form.value.enabled }
    if (form.value.interval_mode === 'fixed') body.interval_seconds = Number(form.value.interval_seconds)
    else { body.min_interval_seconds = Number(form.value.min_interval_seconds); body.max_interval_seconds = Number(form.value.max_interval_seconds) }
    if (editing.value) await api.patch(`/hopping-profiles/${editing.value.id}`, body)
    else await api.post('/hopping-profiles', body)
    editOpen.value = false; ui.success(editing.value ? 'Hopping profile updated' : 'Hopping profile created'); await load()
  } catch (err) { formError.value = errorMessage(err) } finally { busy.value = false }
}
async function openPreview(p: HoppingProfile) {
  try { preview.value = await api.post<HoppingPreview>(`/hopping-profiles/${p.id}/preview`); previewOpen.value = true }
  catch (err) { ui.error('Preview failed', errorMessage(err)) }
}
async function apply(p: HoppingProfile) {
  const ok = await ui.confirm({ title: 'Apply hopping profile', message: `Apply ${p.name} (UDP ${profilePortSet(p)})?`, resource: instanceName(p.instance_id), impact: 'Reserves the non-base UDP ports, creates managed redirect rules in inet h2mp and applies them through the Agent/Helper with snapshot/rollback. The base listen port is served directly by Core. Client subscriptions include the port set only after apply succeeds.', danger: true, confirmLabel: 'Apply hopping' })
  if (!ok) return
  busy.value = true
  try {
    const task = await api.post<OperationAccepted>(`/hopping-profiles/${p.id}/apply`, { confirm: true })
    const op = await waitTask(task)
    if (op?.status === 'succeeded') ui.success('Hopping applied', 'Managed redirects verified by Helper; client configs now include the port set.')
    else ui.warning('Hopping apply failed/pending', op?.error_message || 'Check operations history')
    await load()
  } catch (err) { ui.error('Apply failed', errorMessage(err)) } finally { busy.value = false }
}
async function disable(p: HoppingProfile) {
  const ok = await ui.confirm({ title: 'Disable hopping profile', message: `Disable ${p.name}?`, resource: instanceName(p.instance_id), impact: 'Removes the managed hopping redirect rule and releases the UDP allocation, then applies the firewall change.', danger: true, confirmLabel: 'Disable' })
  if (!ok) return
  busy.value = true
  try {
    const task = await api.post<OperationAccepted>(`/hopping-profiles/${p.id}/disable`, { confirm: true })
    const op = await waitTask(task)
    if (op?.status === 'succeeded') ui.success('Hopping disabled')
    else ui.warning('Disable apply pending/failed', op?.error_message || 'Check operations history')
    await load()
  } catch (err) { ui.error('Disable failed', errorMessage(err)) } finally { busy.value = false }
}
async function rollback(p: HoppingProfile) {
  const ok = await ui.confirm({ title: 'Rollback hopping firewall snapshot', message: `Restore snapshot ${p.last_snapshot_id?.slice(0, 12)}… for ${p.name}?`, resource: instanceName(p.instance_id), impact: 'Restores only the prior inet h2mp table snapshot; re-check profile/observed drift afterwards.', danger: true, confirmLabel: 'Rollback' })
  if (!ok) return
  busy.value = true
  try {
    const task = await api.post<OperationAccepted>(`/hopping-profiles/${p.id}/rollback`, { confirm: true })
    const op = await waitTask(task)
    if (op?.status === 'succeeded') ui.success('Hopping snapshot restored')
    else ui.warning('Rollback failed/pending', op?.error_message || 'Check operations history')
    await load()
  } catch (err) { ui.error('Rollback failed', errorMessage(err)) } finally { busy.value = false }
}
async function remove(p: HoppingProfile) {
  const ok = await ui.confirm({ title: 'Delete hopping profile', message: `Delete ${p.name}?`, resource: instanceName(p.instance_id), impact: 'Soft-deletes the profile and detaches its managed rule/allocation; apply the firewall to reconcile the actual table if it was active.', danger: true, confirmLabel: 'Delete' })
  if (!ok) return
  try { await api.delete(`/hopping-profiles/${p.id}`); ui.success('Hopping profile deleted'); await load() } catch (err) { ui.error('Delete failed', errorMessage(err)) }
}
function intervalLabel(p: HoppingProfile) {
  if (p.interval_mode === 'fixed') return `${p.interval_seconds ?? '—'}s fixed`
  return `${p.min_interval_seconds ?? '—'}–${p.max_interval_seconds ?? '—'}s random`
}
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Port hopping</h1><div class="page-subtitle">Official Hysteria 2 UDP port-hopping profiles. The Core listens on one base port; the Helper redirects every other configured port inside inet h2mp; clients receive the exact port set/interval in validated formats.</div></div>
      <div class="row"><button type="button" class="btn" :disabled="loading" @click="load">Refresh</button><button v-if="auth.can('firewall:write')" type="button" class="btn btn-primary" @click="openCreate">New hopping profile</button></div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <div class="card mb-4"><div class="card-body small muted">Official pinned Core v2.14.1 client behavior: <span class="mono">server: host:443,8443,2053-2096</span> (comma-separated ports/ranges) with <span class="mono">transport.udp.hopInterval</span> or <span class="mono">minHopInterval</span>/<span class="mono">maxHopInterval</span> (minimum 5s, default 30s). H2MP deliberately does not let the Core process manage host firewall rules; the Helper-owned nftables redirect is the official manual DNAT/redirect equivalent. The instance base listen port may be included in the set and is served directly by Core; only other ports get redirect rules. sing-box/Mihomo/Xray/URI each use their own exact port-set syntax. URI output can encode the port set but not a custom hop interval; Clash/sing-box/JSON formats include validated hopping fields.</div></div>
    <AppSkeleton v-if="loading && profiles.length === 0" :rows="4" />
    <div v-else class="card">
      <div class="table-wrap"><table class="table">
        <thead><tr><th>Name</th><th>Instance</th><th>UDP port set</th><th>Interval</th><th>Status</th><th>Applied</th><th>Last snapshot</th><th>Actions</th></tr></thead>
        <tbody>
          <tr v-for="p in profiles" :key="p.id">
            <td><div class="strong">{{ p.name }}</div><div class="small muted">v{{ p.version }} {{ p.enabled ? 'enabled' : 'disabled' }}</div></td>
            <td class="small">{{ instanceName(p.instance_id) }}</td>
            <td class="mono small">{{ profilePortSet(p) }}</td>
            <td class="small">{{ intervalLabel(p) }}</td>
            <td><AppBadge :status="p.status" /><div v-if="p.last_error" class="small text-danger">{{ p.last_error }}</div></td>
            <td class="small muted">{{ p.applied_at ? formatRelative(p.applied_at) : 'never' }}</td>
            <td class="mono small">{{ p.last_snapshot_id ? p.last_snapshot_id.slice(0, 10) + '…' : '—' }}</td>
            <td><div class="row gap-1">
              <button type="button" class="btn btn-sm" @click="openPreview(p)">Preview</button>
              <button v-if="auth.can('firewall:write')" type="button" class="btn btn-sm" @click="openEdit(p)">Edit</button>
              <button v-if="auth.can('firewall:write') && p.enabled" type="button" class="btn btn-sm btn-primary" :disabled="busy" @click="apply(p)">Apply</button>
              <button v-if="auth.can('firewall:write') && p.enabled" type="button" class="btn btn-sm" :disabled="busy" @click="disable(p)">Disable</button>
              <button v-if="auth.can('firewall:write') && p.last_snapshot_id" type="button" class="btn btn-sm" :disabled="busy" @click="rollback(p)">Rollback</button>
              <button v-if="auth.can('firewall:write')" type="button" class="btn btn-sm btn-danger" @click="remove(p)">Delete</button>
            </div></td>
          </tr>
          <tr v-if="profiles.length === 0"><td colspan="8" class="table-empty">No hopping profiles yet. Create one with individual ports and/or ranges (for example 443,8443,2053-2096), preview, then apply.</td></tr>
        </tbody>
      </table></div>
      <div class="card-body small muted">Port Set validation: UDP only, ports 1–65535, individual ports and inclusive ranges separated by commas, duplicates/overlaps normalized, at most 4096 unique ports, interval ≥5s (fixed or min/max random). Including the instance base listen port is allowed (served directly by Core); other ports are redirected by Helper-managed rules. Conflicts with active allocations are rejected before host mutation. All changes are audited; apply uses the DB-backed operations engine with Agent/Helper snapshot/rollback.</div>
    </div>

    <AppModal :open="editOpen" :title="editing ? 'Edit hopping profile' : 'New hopping profile'" size="md" @close="editOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div class="form-grid">
        <div class="form-field"><label for="hop-name">Name</label><input id="hop-name" v-model="form.name" class="input" maxlength="100" /></div>
        <div class="form-field"><label for="hop-instance">Instance</label><select id="hop-instance" v-model="form.instance_id" class="select" :disabled="!!editing"><option v-for="i in instances" :key="i.instance.id" :value="i.instance.id">{{ i.instance.name }} ({{ i.instance.status }})</option></select></div>
        <div class="form-field"><label for="hop-ports">UDP port set (individual ports and ranges)</label><input id="hop-ports" v-model.trim="form.port_set" class="input mono" placeholder="443,8443,2053-2096" /><span class="form-help">Comma-separated individual ports and inclusive ranges. Example: 443,8443,2053,2083,2087,2096,80,8080. Duplicates are removed; the base listen port may be included and is served directly by Core.</span></div>
        <div class="form-field"><label for="hop-mode">Interval mode</label><select id="hop-mode" v-model="form.interval_mode" class="select"><option value="fixed">Fixed hopInterval</option><option value="random">Random minHopInterval/maxHopInterval</option></select></div>
        <div v-if="form.interval_mode === 'fixed'" class="form-field"><label for="hop-sec">Interval seconds (≥5)</label><input id="hop-sec" v-model.number="form.interval_seconds" type="number" min="5" max="86400" class="input" /></div>
        <template v-else>
          <div class="form-field"><label for="hop-min">Min interval seconds (≥5)</label><input id="hop-min" v-model.number="form.min_interval_seconds" type="number" min="5" max="86400" class="input" /></div>
          <div class="form-field"><label for="hop-max">Max interval seconds</label><input id="hop-max" v-model.number="form.max_interval_seconds" type="number" min="5" max="86400" class="input" /></div>
        </template>
        <div class="form-field"><label class="checkbox-row"><input v-model="form.enabled" type="checkbox" /> Enabled</label></div>
      </div>
      <template #footer><button type="button" class="btn" @click="editOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="busy" @click="save">{{ busy ? 'Saving…' : 'Save profile' }}</button></template>
    </AppModal>

    <AppModal :open="previewOpen" title="Hopping preview" size="md" @close="previewOpen = false">
      <div v-if="preview" class="stack-sm">
        <dl class="kv-list">
          <dt>Instance</dt><dd>{{ preview.instance_name }} · Core base port {{ preview.base_port }}</dd>
          <dt>UDP port set</dt><dd class="mono">{{ preview.port_set || preview.port_range }}</dd>
          <dt>Redirected ports</dt><dd class="mono">{{ preview.redirect_ports || 'none (base port only)' }}</dd>
          <dt>Interval</dt><dd>{{ preview.interval }}</dd>
          <dt>Allocation</dt><dd>{{ preview.allocation }}</dd>
          <dt>Firewall</dt><dd>{{ preview.firewall_action }}</dd>
          <dt>Compatible</dt><dd><AppBadge :tone="preview.compatible ? 'success' : 'warning'" :label="preview.compatible ? 'Ready' : 'Warnings'" /></dd>
        </dl>
        <div v-if="preview.warnings.length" class="alert-banner warning"><div v-for="(w, i) in preview.warnings" :key="i">{{ w }}</div></div>
        <p class="small muted">{{ preview.client_behavior }}</p>
        <p class="small muted">{{ preview.uri_interval_note }}</p>
      </div>
      <template #footer><button type="button" class="btn" @click="previewOpen = false">Close</button></template>
    </AppModal>
  </div>
</template>