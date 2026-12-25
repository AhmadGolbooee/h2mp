<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { Backup, NodeLive, ServerInfo } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatBytes, formatDateTime, formatRate, formatRelative } from '@/utils/format'

interface ManagedServer extends ServerInfo {
  location?: string
  tags?: string[]
  agent?: Record<string, any>
  last_seen_at?: string
  core_agent_version?: string
  desired_generation?: number
  observed_generation?: number
  revoked_at?: string
  decommissioned_at?: string
}
interface EnrollmentToken { server_id: string; token: string; expires_at: string; ttl_seconds: number }

const auth = useAuthStore()
const ui = useUiStore()
const servers = ref<ManagedServer[]>([])
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const createOpen = ref(false)
const createError = ref('')
const form = ref({ name: '', location: '', tags: '' })
const enrollment = ref<EnrollmentToken | null>(null)
const tokenOpen = ref(false)

const liveByServer = ref<Record<string, NodeLive>>({})
const liveOpen = ref(false)
const liveServer = ref<ManagedServer | null>(null)
const liveError = ref('')
let liveTimer: number | undefined

const nodeBackupsOpen = ref(false)
const nodeBackupServer = ref<ManagedServer | null>(null)
const nodeBackups = ref<Backup[]>([])
const nodeBackupLoading = ref(false)
const nodeBackupBusy = ref(false)
const nodeBackupMessage = ref('')
const nodeRestoreOpen = ref(false)
const nodeRestoreTarget = ref<Backup | null>(null)
const nodeRestoreConfirm = ref('')
const nodeRestorePassword = ref('')
const nodeRestoreCode = ref('')
const nodeRestoreError = ref('')
const nodeRestoreBusy = ref(false)

const localCount = computed(() => servers.value.filter((s) => s.kind === 'local').length)
const remoteCount = computed(() => servers.value.filter((s) => s.kind === 'remote').length)
const onlineCount = computed(() => servers.value.filter((s) => s.status === 'online').length)

async function loadLive() {
  try {
    const results = await Promise.allSettled(servers.value.map(async (server) => {
      const data = await api.get<NodeLive>(`/servers/${server.server_id}/live`)
      liveByServer.value = { ...liveByServer.value, [server.server_id]: data }
    }))
    if (liveServer.value) {
      const current = liveByServer.value[liveServer.value.server_id]
      if (!current) { liveError.value = 'Unable to load live stats for this node.'; return }
      liveError.value = ''
    }
    const failures = results.filter((r) => r.status === 'rejected').length
    if (failures === results.length && results.length > 0 && !liveError.value) {
      liveError.value = 'Live node statistics are unavailable.'
    }
  } catch {
    liveError.value = 'Live node statistics are unavailable.'
  }
}
async function load() {
  loading.value = true
  error.value = ''
  try {
    servers.value = (await api.get<{ items: ManagedServer[] }>('/servers')).items || []
    await loadLive()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}
function liveFor(serverId: string): NodeLive | undefined { return liveByServer.value[serverId] }
function openLive(server: ManagedServer) {
  liveServer.value = server
  liveError.value = ''
  liveOpen.value = true
  void loadLive()
}
function openCreate() {
  form.value = { name: '', location: '', tags: '' }
  createError.value = ''
  createOpen.value = true
}
async function createServer() {
  createError.value = ''
  busy.value = true
  try {
    const tags = form.value.tags.split(',').map((v) => v.trim()).filter(Boolean)
    const created = await api.post<ManagedServer>('/servers', {
      name: form.value.name.trim(),
      location: form.value.location.trim(),
      tags,
    })
    createOpen.value = false
    ui.success('Remote server created', 'Create a one-time enrollment token next and install the Agent with the pinned CA.')
    await load()
    await createToken(created)
  } catch (err) {
    createError.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}
async function createToken(server: ManagedServer) {
  busy.value = true
  try {
    enrollment.value = await api.post<EnrollmentToken>(`/servers/${server.server_id}/enrollment-tokens`, { ttl_seconds: 900 })
    tokenOpen.value = true
  } catch (err) {
    ui.error('Unable to create enrollment token', errorMessage(err))
  } finally {
    busy.value = false
  }
}
async function revoke(server: ManagedServer) {
  const ok = await ui.confirm({
    title: 'Revoke Agent credentials',
    message: `Revoke all Agent certificates for ${server.name}?`,
    resource: server.server_id,
    impact: 'The next Agent request is rejected immediately. Instances and Core keep their last state; historical audit/accounting is retained. Re-enrollment requires a new server/token.',
    danger: true,
    confirmLabel: 'Revoke credentials',
  })
  if (!ok) return
  busy.value = true
  try {
    await api.post(`/servers/${server.server_id}/agent/revoke`, { reason: 'admin_revoked' })
    ui.success('Agent credentials revoked')
    await load()
  } catch (err) {
    ui.error('Revocation failed', errorMessage(err))
  } finally {
    busy.value = false
  }
}
async function decommission(server: ManagedServer) {
  const ok = await ui.confirm({
    title: 'Decommission server',
    message: `Decommission ${server.name}?`,
    resource: server.server_id,
    impact: 'Credentials are revoked and the node is marked decommissioned. Historical operations, usage and audit records are preserved; this is not a data-delete shortcut.',
    danger: true,
    confirmLabel: 'Decommission',
  })
  if (!ok) return
  busy.value = true
  try {
    await api.send('DELETE', `/api/v1/servers/${server.server_id}`, { body: { reason: 'decommissioned' } })
    ui.success('Server decommissioned')
    await load()
  } catch (err) {
    ui.error('Decommission failed', errorMessage(err))
  } finally {
    busy.value = false
  }
}
async function copyToken() {
  if (!enrollment.value) return
  try {
    await navigator.clipboard.writeText(enrollment.value.token)
    ui.success('Enrollment token copied')
  } catch {
    ui.warning('Clipboard unavailable', 'Select the token text manually; it is shown only once.')
  }
}

async function openNodeBackups(server: ManagedServer) {
  nodeBackupServer.value = server
  nodeBackups.value = []
  nodeBackupMessage.value = ''
  nodeBackupsOpen.value = true
  await loadNodeBackups()
}
async function loadNodeBackups() {
  if (!nodeBackupServer.value) return
  nodeBackupLoading.value = true
  try {
    const r = await api.get<{ items: Backup[] }>(`/servers/${nodeBackupServer.value.server_id}/backups`, { query: { limit: 100 } })
    nodeBackups.value = r.items || []
  } catch (err) { ui.error('Unable to load node backups', errorMessage(err)) } finally { nodeBackupLoading.value = false }
}
async function createNodeBackup() {
  if (!nodeBackupServer.value) return
  nodeBackupBusy.value = true; nodeBackupMessage.value = ''
  try {
    const view = await api.post<{ backup: Backup; operation_task_id: string }>(`/servers/${nodeBackupServer.value.server_id}/backups`)
    nodeBackupMessage.value = `Backup task queued (operation ${view.operation_task_id}). The Agent writes an encrypted node backup and reports completion; refresh to see updates.`
    ui.success('Node backup queued')
    await loadNodeBackups()
  } catch (err) { ui.error('Node backup failed', errorMessage(err)) } finally { nodeBackupBusy.value = false }
}
function openNodeRestore(backup: Backup) {
  nodeRestoreTarget.value = backup
  nodeRestoreConfirm.value = ''
  nodeRestorePassword.value = ''
  nodeRestoreCode.value = ''
  nodeRestoreError.value = ''
  nodeRestoreOpen.value = true
}
async function executeNodeRestore() {
  if (!nodeRestoreTarget.value) return
  nodeRestoreError.value = ''
  if (nodeRestoreConfirm.value.trim() !== `RESTORE ${nodeRestoreTarget.value.id}`) {
    nodeRestoreError.value = `Type RESTORE ${nodeRestoreTarget.value.id} to confirm`
    return
  }
  if (!nodeRestorePassword.value) { nodeRestoreError.value = 'Enter your current password for step-up confirmation'; return }
  nodeRestoreBusy.value = true
  try {
    await api.post('/auth/step-up', { current_password: nodeRestorePassword.value, code: nodeRestoreCode.value || '' })
    const view = await api.post<{ restore: { id: string }; operation_task_id: string }>(`/backups/${nodeRestoreTarget.value.id}/restore-remote`, { confirmation: nodeRestoreConfirm.value.trim() })
    nodeRestorePassword.value = ''; nodeRestoreCode.value = ''
    nodeRestoreOpen.value = false
    nodeBackupMessage.value = `Node restore task queued (operation ${view.operation_task_id}). The Agent validates and restores the node backup via its privileged helper.`
    ui.success('Node restore queued', `Restore ${view.restore.id.slice(0, 8)} queued for the owning Agent.`)
    await loadNodeBackups()
  } catch (err) { nodeRestoreError.value = errorMessage(err) } finally { nodeRestoreBusy.value = false }
}
onMounted(() => {
  void load()
  liveTimer = window.setInterval(() => { if (servers.value.length > 0) void loadLive() }, 5000)
})
onUnmounted(() => { if (liveTimer) window.clearInterval(liveTimer) })
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Servers & agents</h1><div class="page-subtitle">Centralized node inventory, one-time Agent enrollment and certificate lifecycle. Heartbeat data is never treated as online after the configured freshness bound.</div></div>
      <div class="row"><button type="button" class="btn" :disabled="loading" @click="load">Refresh</button><button v-if="auth.can('server:write')" type="button" class="btn btn-primary" @click="openCreate">Add remote server</button></div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <div class="grid grid-4 mb-4">
      <div class="card kpi-card"><div class="kpi-label">Total nodes</div><div class="kpi-value">{{ servers.length }}</div><div class="kpi-meta">{{ localCount }} local Â· {{ remoteCount }} remote</div></div>
      <div class="card kpi-card"><div class="kpi-label">Online</div><div class="kpi-value"><AppBadge tone="success" :label="String(onlineCount)" /></div><div class="kpi-meta">Fresh heartbeat only</div></div>
      <div class="card kpi-card"><div class="kpi-label">Pending enrollment</div><div class="kpi-value">{{ servers.filter((s) => s.status === 'pending').length }}</div><div class="kpi-meta">One-time token required</div></div>
      <div class="card kpi-card"><div class="kpi-label">Revoked / decommissioned</div><div class="kpi-value">{{ servers.filter((s) => s.status === 'revoked' || s.decommissioned_at).length }}</div><div class="kpi-meta">History retained</div></div>
    </div>
    <AppSkeleton v-if="loading && servers.length === 0" :rows="6" />
    <div v-else class="card">
      <div class="table-wrap"><table class="table">
        <thead><tr><th>Server</th><th>Kind</th><th>Status</th><th>Agent / certificate</th><th>Instances</th><th>Connected users</th><th>Live traffic (total)</th><th>Last seen</th><th>Actions</th></tr></thead>
        <tbody>
          <tr v-for="server in servers" :key="server.server_id">
            <td><span class="strong">{{ server.name }}</span><div class="small muted mono">{{ server.server_id }}</div><div v-if="server.location" class="small muted">{{ server.location }}</div></td>
            <td><span class="tag">{{ server.kind }}</span></td>
            <td><AppBadge :status="server.status" /><div v-if="server.revoked_at" class="small muted">revoked {{ formatRelative(server.revoked_at) }}</div></td>
            <td class="small">
              <div v-if="server.agent_id" class="mono small">{{ server.agent_id }}</div>
              <div v-if="server.agent" class="muted">{{ server.agent.agent_version }} Â· {{ server.agent.protocol_version }}<span v-if="server.agent.os"> Â· {{ server.agent.os }}/{{ server.agent.arch }}</span></div>
              <div v-else class="muted">No enrolled Agent</div>
              <div v-if="server.core_agent_version" class="muted">core-agent {{ server.core_agent_version }}</div>
            </td>
            <td><span class="strong">{{ (server.instance_ids || []).length }}</span><div v-for="id in (server.instance_ids || []).slice(0, 3)" :key="id" class="small mono muted">{{ id.slice(0, 8) }}</div></td>
            <td class="small">
              <template v-if="liveFor(server.server_id)">
                <span class="strong">{{ liveFor(server.server_id)!.connected_users }}</span> user(s)
                <div class="muted">{{ liveFor(server.server_id)!.connected_connections }} connection(s)</div>
                <div v-if="liveFor(server.server_id)!.online_data_stale" class="text-danger">online evidence stale</div>
              </template>
              <span v-else class="muted">-</span>
            </td>
            <td class="small">
              <template v-if="liveFor(server.server_id)">
                <div>Upload: <span class="strong">{{ formatRate(liveFor(server.server_id)!.total_upload_bytes_per_second) }}</span></div>
                <div>Download: <span class="strong">{{ formatRate(liveFor(server.server_id)!.total_download_bytes_per_second) }}</span></div>
              </template>
              <span v-else class="muted">-</span>
            </td>
            <td class="small muted">{{ server.last_seen_at ? formatRelative(server.last_seen_at) : 'never' }}<div>{{ server.last_seen_at ? formatDateTime(server.last_seen_at) : '' }}</div></td>
            <td><div class="row gap-1">
              <button type="button" class="btn btn-sm" @click="openLive(server)">Live info</button>
              <button v-if="server.kind === 'remote' && server.status === 'pending' && auth.can('enrollment:create')" type="button" class="btn btn-sm" :disabled="busy" @click="createToken(server)">Enrollment token</button>
              <button v-if="server.kind === 'remote' && server.status !== 'revoked' && auth.can('backup:read')" type="button" class="btn btn-sm" :disabled="busy" @click="openNodeBackups(server)">Node backups</button>
              <button v-if="server.kind === 'remote' && server.status !== 'revoked' && auth.can('server:write')" type="button" class="btn btn-sm btn-danger" :disabled="busy" @click="revoke(server)">Revoke</button>
              <button v-if="server.kind === 'remote' && server.status !== 'revoked' && auth.can('server:delete')" type="button" class="btn btn-sm btn-danger" :disabled="busy" @click="decommission(server)">Decommission</button>
            </div></td>
          </tr>
          <tr v-if="servers.length === 0"><td colspan="9" class="table-empty">No servers yet.</td></tr>
        </tbody>
      </table></div>
      <div class="card-body small muted">Remote Agent management is outbound-only: no inbound SSH or agent listener is required on a node. A stale heartbeat is shown as offline, never online. Enrollment tokens are displayed once and stored only as keyed hashes.</div>
    </div>

    <AppModal :open="createOpen" title="Add remote server" size="md" @close="createOpen = false">
      <div v-if="createError" class="alert-banner danger mb-3">{{ createError }}</div>
      <div class="form-grid">
        <div class="form-field"><label for="server-name">Name</label><input id="server-name" v-model="form.name" class="input" maxlength="128" placeholder="eu-edge-1" /></div>
        <div class="form-field"><label for="server-location">Location (optional)</label><input id="server-location" v-model="form.location" class="input" maxlength="128" placeholder="EU / Amsterdam" /></div>
        <div class="form-field"><label for="server-tags">Tags (comma-separated)</label><input id="server-tags" v-model="form.tags" class="input" placeholder="edge,eu" /></div>
      </div>
      <template #footer><button type="button" class="btn" @click="createOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="busy || !form.name.trim()" @click="createServer">{{ busy ? 'Creatingâ€¦' : 'Create server' }}</button></template>
    </AppModal>

    <AppModal :open="tokenOpen" title="One-time Agent enrollment token" size="md" @close="tokenOpen = false">
      <div v-if="enrollment" class="stack-sm">
        <div class="alert-banner warning">This token is shown once and expires in {{ enrollment.ttl_seconds }} seconds ({{ formatDateTime(enrollment.expires_at) }}). Install the signed Agent with this token and the pinned control-plane CA. Do not place it in shell history or logs.</div>
        <div class="form-field"><label>Server ID</label><div class="mono selectable">{{ enrollment.server_id }}</div></div>
        <div class="form-field"><label>Enrollment token</label><pre class="mono selectable token-box">{{ enrollment.token }}</pre></div>
      </div>
      <template #footer><button type="button" class="btn" @click="tokenOpen = false">Close</button><button type="button" class="btn btn-primary" @click="copyToken">Copy token</button></template>
    </AppModal>

    <AppModal :open="liveOpen" :title="`Live node info - ${liveServer?.name || ''}`" size="lg" @close="liveOpen = false">
      <div v-if="liveError" class="alert-banner danger mb-3">{{ liveError }}</div>
      <template v-if="liveServer && liveFor(liveServer.server_id)">
        <div class="grid grid-3 mb-3">
          <div class="card kpi-card"><div class="kpi-label">Connected users</div><div class="kpi-value">{{ liveFor(liveServer.server_id)!.connected_users }}</div><div class="kpi-meta">{{ liveFor(liveServer.server_id)!.connected_connections }} connection(s)</div></div>
          <div class="card kpi-card"><div class="kpi-label">Total upload</div><div class="kpi-value small-title">{{ formatRate(liveFor(liveServer.server_id)!.total_upload_bytes_per_second) }}</div><div class="kpi-meta">{{ liveFor(liveServer.server_id)!.window_seconds }}s window</div></div>
          <div class="card kpi-card"><div class="kpi-label">Total download</div><div class="kpi-value small-title">{{ formatRate(liveFor(liveServer.server_id)!.total_download_bytes_per_second) }}</div><div class="kpi-meta">Sampled {{ formatRelative(liveFor(liveServer.server_id)!.sampled_at) }}</div></div>
        </div>
        <div v-if="liveFor(liveServer.server_id)!.online_data_stale" class="alert-banner warning mb-3">Some online session evidence for this node is stale and was excluded from the connected-user count. Traffic rates come only from accepted accounting events in the last {{ liveFor(liveServer.server_id)!.window_seconds }} seconds.</div>
        <div class="table-wrap"><table class="table">
          <thead><tr><th>User</th><th>Instances</th><th>Connections</th><th>Upload</th><th>Download</th><th>Total rate</th></tr></thead>
          <tbody>
            <tr v-for="u in liveFor(liveServer.server_id)!.users" :key="u.user_id">
              <td><span class="strong">{{ u.username }}</span><div class="small mono muted">{{ u.user_id.slice(0, 8) }}</div></td>
              <td class="small"><span v-for="inst in u.instances" :key="inst" class="tag">{{ inst }}</span><span v-if="u.instances.length === 0" class="muted">-</span></td>
              <td>{{ u.online_connections }}</td>
              <td>{{ formatRate(u.upload_bytes_per_second) }}</td>
              <td>{{ formatRate(u.download_bytes_per_second) }}</td>
              <td>{{ formatRate(u.upload_bytes_per_second + u.download_bytes_per_second) }}</td>
            </tr>
            <tr v-if="liveFor(liveServer.server_id)!.users.length === 0"><td colspan="6" class="table-empty">No connected users or recent traffic on this node.</td></tr>
          </tbody>
        </table></div>
        <div class="small muted mt-2">Rates are computed from per-user accepted traffic events in the last {{ liveFor(liveServer.server_id)!.window_seconds }} seconds divided by the window length. Auto-refreshes every 5 seconds while this page is open.</div>
      </template>
      <template #footer><button type="button" class="btn" :disabled="!liveServer" @click="liveServer && loadLive()">Refresh now</button><button type="button" class="btn btn-primary" @click="liveOpen = false">Close</button></template>
    </AppModal>

    <AppModal :open="nodeBackupsOpen" :title="`Node backups - ${nodeBackupServer?.name || ''}`" size="lg" @close="nodeBackupsOpen = false">
      <div v-if="nodeBackupMessage" class="alert-banner success mb-3">{{ nodeBackupMessage }}</div>
      <div class="row mb-3">
        <button v-if="auth.can('backup:create')" type="button" class="btn btn-primary" :disabled="nodeBackupBusy" @click="createNodeBackup">{{ nodeBackupBusy ? 'Queueing...' : 'Create node backup' }}</button>
        <button type="button" class="btn" :disabled="nodeBackupLoading" @click="loadNodeBackups">Refresh</button>
      </div>
      <AppSkeleton v-if="nodeBackupLoading && nodeBackups.length === 0" :rows="3" />
      <div v-else class="table-wrap"><table class="table">
        <thead><tr><th>ID</th><th>Status</th><th>Size</th><th>Schema</th><th>Created</th><th>Verified</th><th>Actions</th></tr></thead>
        <tbody>
          <tr v-for="b in nodeBackups" :key="b.id">
            <td class="mono small">{{ b.id.slice(0, 8) }}</td>
            <td><AppBadge :status="b.status" /></td>
            <td>{{ b.size_bytes ? formatBytes(b.size_bytes) : '-' }}</td>
            <td>{{ b.schema_version || '-' }}</td>
            <td class="small">{{ formatDateTime(b.created_at) }}</td>
            <td class="small">{{ b.verified_at ? formatRelative(b.verified_at) : '-' }}</td>
            <td><button v-if="auth.can('backup:restore') && (b.status === 'completed' || b.status === 'verified')" type="button" class="btn btn-sm btn-danger" @click="openNodeRestore(b)">Restore</button></td>
          </tr>
          <tr v-if="nodeBackups.length === 0"><td colspan="7" class="table-empty">No node-scoped backups yet.</td></tr>
        </tbody>
      </table></div>
      <div class="small muted mt-2">Node backups are created by the owning Agent with a Control Plane-wrapped key delivered only over mTLS. The archive stays on the node state directory; restore is queued through the same Agent and requires typed confirmation plus step-up re-authentication.</div>
      <template #footer><button type="button" class="btn" @click="nodeBackupsOpen = false">Close</button></template>
    </AppModal>

    <AppModal :open="nodeRestoreOpen" title="Restore node backup" size="md" @close="nodeRestoreOpen = false">
      <div v-if="nodeRestoreError" class="alert-banner danger mb-3">{{ nodeRestoreError }}</div>
      <div class="stack-sm">
        <div class="alert-banner warning">The owning Agent validates the backup and restores it on the node using the privileged helper. This can overwrite node configuration/state; proceed only with a verified backup.</div>
        <div class="form-field"><label for="nr-confirm">Type <span class="mono">RESTORE {{ nodeRestoreTarget?.id }}</span></label><input id="nr-confirm" v-model="nodeRestoreConfirm" class="input mono" autocomplete="off" /></div>
        <div class="form-field"><label for="nr-pw">Current password (step-up)</label><input id="nr-pw" v-model="nodeRestorePassword" type="password" class="input" autocomplete="current-password" /></div>
        <div v-if="auth.me?.totp_enabled" class="form-field"><label for="nr-code">TOTP code</label><input id="nr-code" v-model="nodeRestoreCode" class="input mono" inputmode="numeric" autocomplete="one-time-code" /></div>
      </div>
      <template #footer><button type="button" class="btn" @click="nodeRestoreOpen = false">Cancel</button><button type="button" class="btn btn-danger" :disabled="nodeRestoreBusy" @click="executeNodeRestore">{{ nodeRestoreBusy ? 'Queueing...' : 'Queue restore' }}</button></template>
    </AppModal>
  </div>
</template>

<style scoped>
.token-box { white-space: pre-wrap; word-break: break-all; background: var(--surface-muted, #f5f5f5); padding: 12px; border-radius: 6px; }
.selectable { user-select: text; }
</style>