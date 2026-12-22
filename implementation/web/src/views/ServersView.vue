<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { ServerInfo } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatDateTime, formatRelative } from '@/utils/format'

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

const localCount = computed(() => servers.value.filter((s) => s.kind === 'local').length)
const remoteCount = computed(() => servers.value.filter((s) => s.kind === 'remote').length)
const onlineCount = computed(() => servers.value.filter((s) => s.status === 'online').length)

async function load() {
  loading.value = true
  error.value = ''
  try {
    servers.value = (await api.get<{ items: ManagedServer[] }>('/servers')).items || []
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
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
onMounted(load)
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
        <thead><tr><th>Server</th><th>Kind</th><th>Status</th><th>Agent / certificate</th><th>Instances</th><th>Last seen</th><th>Actions</th></tr></thead>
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
            <td class="small muted">{{ server.last_seen_at ? formatRelative(server.last_seen_at) : 'never' }}<div>{{ server.last_seen_at ? formatDateTime(server.last_seen_at) : '' }}</div></td>
            <td><div class="row gap-1">
              <button v-if="server.kind === 'remote' && server.status === 'pending' && auth.can('enrollment:create')" type="button" class="btn btn-sm" :disabled="busy" @click="createToken(server)">Enrollment token</button>
              <button v-if="server.kind === 'remote' && server.status !== 'revoked' && auth.can('server:write')" type="button" class="btn btn-sm btn-danger" :disabled="busy" @click="revoke(server)">Revoke</button>
              <button v-if="server.kind === 'remote' && server.status !== 'revoked' && auth.can('server:delete')" type="button" class="btn btn-sm btn-danger" :disabled="busy" @click="decommission(server)">Decommission</button>
            </div></td>
          </tr>
          <tr v-if="servers.length === 0"><td colspan="7" class="table-empty">No servers yet.</td></tr>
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
  </div>
</template>

<style scoped>
.token-box { white-space: pre-wrap; word-break: break-all; background: var(--surface-muted, #f5f5f5); padding: 12px; border-radius: 6px; }
.selectable { user-select: text; }
</style>