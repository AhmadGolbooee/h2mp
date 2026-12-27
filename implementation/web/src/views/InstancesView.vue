<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, errorMessage } from '@/api/client'
import type { ConfigTemplate, InstanceList, InstanceView, ServerInfo } from '@/api/types'
import AppTable from '@/components/ui/AppTable.vue'
import type { TableColumn } from '@/components/ui/AppTable.vue'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppPagination from '@/components/ui/AppPagination.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSavedViews from '@/components/ui/AppSavedViews.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatDateTime } from '@/utils/format'

const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()
const items = ref<InstanceView[]>([])
const loading = ref(true)
const error = ref('')
const nextCursor = ref('')
const cursorStack = ref<string[]>([])
const filters = ref({ status: '', enabled: '', sort: 'created_at_desc' })
const limit = ref(50)
const templates = ref<ConfigTemplate[]>([])
const servers = ref<ServerInfo[]>([])
const columns: TableColumn[] = [
  { key: 'name', label: 'Name' },
  { key: 'status', label: 'Status' },
  { key: 'enabled', label: 'Enabled' },
  { key: 'generation', label: 'Config', align: 'right' },
  { key: 'auth_mode', label: 'Auth' },
  { key: 'created_at', label: 'Created' },
  { key: 'actions', label: 'Actions', align: 'right' },
]

const createOpen = ref(false)
const createForm = ref({ name: '', serverId: '', templateUrl: '', configText: '' })
const createError = ref('')
const saving = ref(false)

function selectableServers(): ServerInfo[] {
  return servers.value.filter((s) => s.status !== 'revoked' && s.status !== 'decommissioned')
}
function defaultServerId(): string {
  const list = selectableServers()
  const local = list.find((s) => s.kind === 'local')
  if (local) return local.server_id
  const online = list.find((s) => s.status === 'online')
  return (online || list[0])?.server_id || ''
}
async function loadServers() {
  try { servers.value = (await api.get<{ items: ServerInfo[] }>('/servers')).items || [] } catch { servers.value = [] }
}

async function load(cursor = '') {
  loading.value = true; error.value = ''
  try {
    const resp = await api.get<InstanceList>('/instances', { query: { limit: limit.value, cursor, sort: filters.value.sort, status: filters.value.status, enabled: filters.value.enabled } })
    items.value = resp.items || []
    nextCursor.value = resp.next_cursor || ''
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
async function loadTemplates() {
  try { templates.value = (await api.get<{ items: ConfigTemplate[] }>('/config-templates')).items || [] } catch { templates.value = [] }
}
function applyFilters() { cursorStack.value = []; load() }
function resetFilters() { filters.value = { status: '', enabled: '', sort: 'created_at_desc' }; applyFilters() }
function nextPage() { if (!nextCursor.value) return; cursorStack.value.push(nextCursor.value); load(nextCursor.value) }
function prevPage() { cursorStack.value.pop(); load(cursorStack.value[cursorStack.value.length - 1] || '') }
function applySavedView(view: { filters: Record<string, any>; sort: string; page_size: number }) {
  filters.value = { status: view.filters.status || '', enabled: view.filters.enabled || '', sort: view.sort || 'created_at_desc' }
  if (view.page_size) limit.value = view.page_size
  applyFilters()
}
async function openCreate() {
  createError.value = ''
  await loadServers()
  const tpl = templates.value.find((t) => (t.config as any)?.auth?.type === 'http') || templates.value[0]
  const host = window.location.hostname || 'vpn.example.com'
  const defaultConfig = `{\n  "listen": ":24443",\n  "tls": {"sni_guard": "strict", "sans": ["${host}"]},\n  "auth": {"type": "http"},\n  "traffic_stats_port": 29031\n}`
  createForm.value = { name: '', serverId: defaultServerId(), templateUrl: tpl?.id || '', configText: tpl ? JSON.stringify(tpl.config, null, 2) : defaultConfig }
  createOpen.value = true
}
function chooseTemplate() {
  const tpl = templates.value.find((t) => t.id === createForm.value.templateUrl)
  if (tpl) createForm.value.configText = JSON.stringify(tpl.config, null, 2)
}
async function createInstance() {
  createError.value = ''
  if (!createForm.value.name.trim()) { createError.value = 'Name is required'; return }
  if (!createForm.value.serverId) { createError.value = 'Select a target server (local or an enrolled Remote Node). Enroll a Remote Node first if none is listed.'; return }
  let config: any
  try { config = JSON.parse(createForm.value.configText) } catch { createError.value = 'Config must be valid JSON'; return }
  saving.value = true
  try {
    const result = await api.post<any>('/instances', { name: createForm.value.name.trim(), server_id: createForm.value.serverId, config })
    createOpen.value = false
    ui.success('Instance created', 'Initial config revision 1 validated. Apply it to start the core.')
    await load()
    router.push(`/instances/${result.instance.id}`)
  } catch (err) { createError.value = errorMessage(err) } finally { saving.value = false }
}
async function action(instance: InstanceView, actionName: string) {
  const destructive = actionName === 'stop' || actionName === 'restart'
  if (destructive) {
    const ok = await ui.confirm({ title: `${actionName} instance`, message: `${actionName} ${instance.instance.name}?`, resource: instance.instance.name, impact: actionName === 'stop' ? 'Active tunnels through this instance are interrupted.' : 'The core service is restarted and active tunnels are interrupted.', danger: true, confirmLabel: actionName })
    if (!ok) return
  }
  try {
    await api.post(`/instances/${instance.instance.id}/actions/${actionName}`)
    ui.success(`Instance ${actionName} requested`)
    await load()
  } catch (err) { ui.error('Action failed', errorMessage(err)) }
}
async function remove(instance: InstanceView) {
  const ok = await ui.confirm({ title: 'Decommission instance', message: `Delete/decommission ${instance.instance.name}?`, resource: instance.instance.name, impact: 'Only stopped/failed instances can be decommissioned synchronously. Running instances must be stopped first. Port allocation is released; full unit removal is deferred to M11/M12.', danger: true, confirmLabel: 'Decommission' })
  if (!ok) return
  try { await api.delete(`/instances/${instance.instance.id}`); ui.success('Instance decommissioned'); await load() } catch (err) { ui.error('Decommission failed', errorMessage(err)) }
}
onMounted(async () => { await loadTemplates(); await load() })
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Instances</h1><div class="page-subtitle">Local Hysteria 2 instances, validated config revisions, lifecycle operations and safe decommission.</div></div>
      <button v-if="auth.can('instance:config:write')" type="button" class="btn btn-primary" @click="openCreate">New instance</button>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <div class="card">
      <div class="table-toolbar">
        <select v-model="filters.status" class="select select-sm" aria-label="Status filter" @change="applyFilters"><option value="">All statuses</option><option value="provisioning">Provisioning</option><option value="running">Running</option><option value="stopped">Stopped</option><option value="degraded">Degraded</option><option value="failed">Failed</option><option value="decommissioned">Decommissioned</option></select>
        <select v-model="filters.enabled" class="select select-sm" aria-label="Enabled filter" @change="applyFilters"><option value="">Any enabled state</option><option value="true">Enabled</option><option value="false">Disabled</option></select>
        <select v-model="filters.sort" class="select select-sm" aria-label="Sort" @change="applyFilters"><option value="created_at_desc">Newest first</option><option value="created_at_asc">Oldest first</option></select>
        <button type="button" class="btn btn-sm" @click="resetFilters">Reset</button>
        <span class="spacer" />
        <AppSavedViews resource="instances" :filters="filters" :columns="columns.map((c) => c.key)" :sort="filters.sort" :page-size="limit" @apply="applySavedView" />
        <button type="button" class="btn btn-sm" :disabled="loading" @click="load(cursorStack[cursorStack.length - 1] || '')">Refresh</button>
      </div>
      <AppTable :columns="columns" :rows="items" :loading="loading" empty-text="No instances yet">
        <template #cell-name="{ row }"><router-link :to="`/instances/${row.instance.id}`" class="strong">{{ row.instance.name }}</router-link></template>
        <template #cell-status="{ row }"><AppBadge :status="row.instance.status" /></template>
        <template #cell-enabled="{ row }"><AppBadge :tone="row.instance.enabled ? 'success' : 'neutral'" :label="row.instance.enabled ? 'Enabled' : 'Disabled'" /></template>
        <template #cell-generation="{ row }">{{ row.config?.generation ?? '—' }}</template>
        <template #cell-auth_mode="{ row }">{{ row.instance.auth_mode }}</template>
        <template #cell-created_at="{ row }"><span class="small">{{ formatDateTime(row.instance.created_at) }}</span></template>
        <template #cell-actions="{ row }">
          <div class="row gap-1">
            <router-link class="btn btn-sm" :to="`/instances/${row.instance.id}`">Open</router-link>
            <button v-if="auth.can('instance:operate')" type="button" class="btn btn-sm" @click="action(row, row.instance.status === 'running' ? 'stop' : 'start')">{{ row.instance.status === 'running' ? 'Stop' : 'Start' }}</button>
            <button v-if="auth.can('instance:operate')" type="button" class="btn btn-sm" @click="action(row, 'restart')">Restart</button>
            <button v-if="auth.can('instance:delete')" type="button" class="btn btn-sm btn-danger" @click="remove(row)">Delete</button>
          </div>
        </template>
      </AppTable>
      <AppPagination :has-prev="cursorStack.length > 0" :has-next="!!nextCursor" :info="`${items.length} instance(s)`" :loading="loading" @prev="prevPage" @next="nextPage" />
    </div>

    <AppModal :open="createOpen" title="Create instance" size="lg" @close="createOpen = false">
      <div v-if="createError" class="alert-banner danger mb-3">{{ createError }}</div>
      <div class="form-grid">
        <div class="form-field"><label for="i-name">Name</label><input id="i-name" v-model="createForm.name" class="input" maxlength="64" /></div>
        <div class="form-field"><label for="i-server">Server</label><select id="i-server" v-model="createForm.serverId" class="select"><option v-if="selectableServers().length === 0" value="">No servers available</option><option v-for="s in selectableServers()" :key="s.server_id" :value="s.server_id">{{ s.name }} ({{ s.kind }}, {{ s.status }})</option></select><span class="form-help">Choose the local server or an enrolled Remote Node responsible for this Interface.</span></div>
        <div v-if="selectableServers().length === 0" class="form-field full"><div class="alert-banner warning">No server is enrolled yet. Enroll a Remote Node from Servers &amp; agents before creating an Interface on a Control Plane-only panel.</div></div>
        <div class="form-field"><label for="i-template">Approved template</label><select id="i-template" v-model="createForm.templateUrl" class="select" @change="chooseTemplate"><option v-for="t in templates" :key="t.id" :value="t.id">{{ t.name }}</option></select></div>
        <div class="form-field full"><label for="i-config">Core config (JSON)</label><textarea id="i-config" v-model="createForm.configText" class="textarea mono" rows="12" /></div>
      </div>
      <div class="alert-banner mt-3">Configs are validated and stored encrypted as a revision. HTTP auth callbacks, stats secrets and certificates are generated/managed by the platform; do not paste platform-managed secrets. For ISP/DPI-filtered networks add <span class="mono">"obfs":{"type":"salamander","password":"..."}</span> and use listen <span class="mono">:443</span>.</div>
      <template #footer><button type="button" class="btn" @click="createOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="saving" @click="createInstance">{{ saving ? 'Creating…' : 'Create instance' }}</button></template>
    </AppModal>
  </div>
</template>