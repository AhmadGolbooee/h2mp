<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, errorMessage } from '@/api/client'
import type { AccessProfile, AuthPolicy, ClientUser, UserGroup } from '@/api/types'
import AppTable from '@/components/ui/AppTable.vue'
import type { TableColumn } from '@/components/ui/AppTable.vue'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppPagination from '@/components/ui/AppPagination.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSavedViews from '@/components/ui/AppSavedViews.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatDate, formatDateTime, titleCase } from '@/utils/format'
import { csvObjects, downloadBlob } from '@/utils/csv'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()

const users = ref<ClientUser[]>([])
const loading = ref(true)
const error = ref('')
const nextCursor = ref('')
const cursorStack = ref<string[]>([])
const limit = ref(50)
const sort = ref('created_at_desc')
const filters = ref({ status: '', access_profile_id: '', group_id: '' })
const profiles = ref<AccessProfile[]>([])
const policies = ref<AuthPolicy[]>([])
const groups = ref<UserGroup[]>([])
const selected = ref<string[]>([])
const allColumns: TableColumn[] = [
  { key: 'username', label: 'Username' },
  { key: 'display_name', label: 'Display name' },
  { key: 'status', label: 'Status' },
  { key: 'access_profile_id', label: 'Access profile' },
  { key: 'expires_at', label: 'Expires' },
  { key: 'tags', label: 'Tags' },
  { key: 'last_auth_at', label: 'Last auth' },
  { key: 'actions', label: 'Actions', align: 'right' },
]
const visibleColumnKeys = ref<string[]>(allColumns.map((c) => c.key))
const displayColumns = computed(() => allColumns.filter((c) => visibleColumnKeys.value.includes(c.key)))
const columnsModal = ref(false)
const columnsDraft = ref<string[]>([])
const totalInfo = computed(() => `${users.value.length} user(s) on this page`)

const createOpen = ref(false)
const saving = ref(false)
const formError = ref('')
const newUser = ref({ username: '', display_name: '', access_profile_id: '', auth_policy_id: '', status: '', expires_at: '', notes: '', tags: '', credential_kind: 'userpass', quota_enabled: false, quota_period: 'total', quota_limit_gb: 10, quota_action: 'block_auth' })
const secretModal = ref(false)
const secretValue = ref('')
const secretTitle = ref('Credential secret')
const secretUsername = ref('')

const bulkOpen = ref(false)
const bulkAction = ref('disable')
const bulkProfileId = ref('')
const bulkPreview = ref<any>(null)
const bulkBusy = ref(false)
const bulkResult = ref<any>(null)

const importOpen = ref(false)
const importFormat = ref<'json' | 'csv'>('csv')
const importText = ref('')
const importResult = ref<any>(null)
const importBusy = ref(false)
const importMode = ref<'preview' | 'execute'>('preview')

const exportOpen = ref(false)
const exportFields = ref(['id', 'username', 'display_name', 'status', 'expires_at', 'access_profile_id', 'tags', 'last_auth_at', 'created_at'])

function profileName(id: string) {
  return profiles.value.find((p) => p.id === id)?.name || id.slice(0, 8)
}
function copySecret() {
  navigator.clipboard?.writeText(secretValue.value).then(() => ui.success('Copied to clipboard')).catch(() => ui.info('Copy unavailable'))
}

async function load(cursor = '') {
  loading.value = true
  error.value = ''
  try {
    const resp = await api.get<{ items: ClientUser[]; next_cursor?: string }>('/users', {
      query: { limit: limit.value, cursor, sort: sort.value, status: filters.value.status, access_profile_id: filters.value.access_profile_id, group_id: filters.value.group_id },
    })
    users.value = resp.items || []
    nextCursor.value = resp.next_cursor || ''
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}
async function loadReference() {
  try {
    const [p, pol, g] = await Promise.all([
      api.get<{ items: AccessProfile[] }>('/access-profiles'),
      api.get<{ items: AuthPolicy[] }>('/auth-policies'),
      api.get<{ items: UserGroup[] }>('/user-groups'),
    ])
    profiles.value = p.items || []
    policies.value = pol.items || []
    groups.value = g.items || []
  } catch {
    // reference data optional for read-only roles
  }
}
function applyFilters() { cursorStack.value = []; load() }
function nextPage() { if (!nextCursor.value) return; cursorStack.value.push(''); load(nextCursor.value) }
function prevPage() {
  if (cursorStack.value.length === 0) return
  cursorStack.value.pop()
  const cursor = cursorStack.value[cursorStack.value.length - 1] || ''
  load(cursor)
}
function resetFilters() { filters.value = { status: '', access_profile_id: '', group_id: '' }; applyFilters() }
function getAllFilterParams() { return { ...filters.value, sort: sort.value } }
function applySavedView(view: { filters: Record<string, any>; columns: string[]; sort: string; page_size: number }) {
  filters.value = { status: view.filters.status || '', access_profile_id: view.filters.access_profile_id || '', group_id: view.filters.group_id || '' }
  if (view.sort) sort.value = view.sort
  if (view.page_size) limit.value = view.page_size
  if (view.columns?.length) visibleColumnKeys.value = view.columns.filter((c) => allColumns.some((col) => col.key === c))
  applyFilters()
}
function openColumns() { columnsDraft.value = [...visibleColumnKeys.value]; columnsModal.value = true }
function saveColumns() {
  if (!columnsDraft.value.includes('username')) columnsDraft.value.unshift('username')
  visibleColumnKeys.value = [...columnsDraft.value]
  columnsModal.value = false
}

function openCreate() {
  formError.value = ''
  newUser.value = { username: '', display_name: '', access_profile_id: profiles.value.find((p) => p.is_default)?.id || profiles.value[0]?.id || '', auth_policy_id: '', status: '', expires_at: '', notes: '', tags: '', credential_kind: 'userpass', quota_enabled: false, quota_period: 'total', quota_limit_gb: 10, quota_action: 'block_auth' }
  createOpen.value = true
}
async function createUser() {
  formError.value = ''
  if (!newUser.value.username.trim()) { formError.value = 'Username and access profile are required'; return }
  // Reference data may still be loading when the dialog opens; fall back to
  // the default profile at submit time instead of failing the guard.
  if (!newUser.value.access_profile_id) {
    const fallback = profiles.value.find((p) => p.is_default)?.id || profiles.value[0]?.id || ''
    if (!fallback) { formError.value = 'Username and access profile are required'; return }
    newUser.value.access_profile_id = fallback
  }
  const body: Record<string, any> = {
    username: newUser.value.username.trim(), display_name: newUser.value.display_name,
    access_profile_id: newUser.value.access_profile_id, credential_kind: newUser.value.credential_kind,
    notes: newUser.value.notes,
  }
  if (newUser.value.auth_policy_id) body.auth_policy_id = newUser.value.auth_policy_id
  if (newUser.value.status) body.status = newUser.value.status
  if (newUser.value.expires_at) body.expires_at = new Date(newUser.value.expires_at).toISOString()
  if (newUser.value.tags.trim()) body.tags = newUser.value.tags.split(',').map((t) => t.trim()).filter(Boolean)
  if (newUser.value.quota_enabled) {
    const gb = Number(newUser.value.quota_limit_gb)
    if (!Number.isFinite(gb) || gb < 0) { formError.value = 'Traffic limit must be a non-negative number of GiB'; return }
    const anchor = new Date().toISOString().slice(0, 10) + 'T00:00:00Z'
    body.quotas = [{
      period: newUser.value.quota_period,
      limit_bytes: Math.round(gb * 1024 * 1024 * 1024),
      reset_anchor: anchor,
      action: newUser.value.quota_action,
      enabled: true,
    }]
  }
  saving.value = true
  try {
    const result = await api.post<any>('/users', body)
    createOpen.value = false
    secretValue.value = result.secret || ''
    secretUsername.value = result.user?.username || newUser.value.username
    secretTitle.value = 'New user credential (shown once)'
    secretModal.value = true
    await load()
  } catch (err) {
    formError.value = errorMessage(err)
  } finally {
    saving.value = false
  }
}
async function toggleEnabled(user: ClientUser) {
  const enable = user.status !== 'active'
  const ok = await ui.confirm({ title: enable ? 'Enable user' : 'Disable user', message: `${enable ? 'Enable' : 'Disable'} ${user.username}?`, resource: user.username, impact: enable ? 'New authentication becomes allowed (subject to policy/quota).' : 'New authentication is denied and existing sessions are kicked.', danger: !enable, confirmLabel: enable ? 'Enable' : 'Disable' })
  if (!ok) return
  try {
    await api.post(`/users/${user.id}/${enable ? 'enable' : 'disable'}`)
    ui.success(enable ? 'User enabled' : 'User disabled')
    await load(cursorStack.value[cursorStack.value.length - 1] || '')
  } catch (err) { ui.error('Action failed', errorMessage(err)) }
}
async function rotateCredential(user: ClientUser) {
  const ok = await ui.confirm({ title: 'Rotate credential', message: `Rotate proxy credential for ${user.username}?`, resource: user.username, impact: 'The previous credential is revoked immediately and all active connections are kicked.', danger: true, confirmLabel: 'Rotate' })
  if (!ok) return
  try {
    const result = await api.post<any>(`/users/${user.id}/credentials/rotate`, { kind: (user as any).credential?.kind || 'userpass' })
    secretValue.value = result.secret || ''
    secretUsername.value = user.username
    secretTitle.value = 'Rotated credential (shown once)'
    secretModal.value = true
    await load(cursorStack.value[cursorStack.value.length - 1] || '')
  } catch (err) { ui.error('Rotate failed', errorMessage(err)) }
}
async function kickUser(user: ClientUser) {
  const ok = await ui.confirm({ title: 'Kick user sessions', message: `Disconnect all active connections for ${user.username}?`, resource: user.username, impact: 'Kick is one-shot; use disable for durable denial.', danger: true, confirmLabel: 'Kick' })
  if (!ok) return
  try { await api.post(`/users/${user.id}/kick`); ui.success('Kick requested'); await load(cursorStack.value[cursorStack.value.length - 1] || '') } catch (err) { ui.error('Kick failed', errorMessage(err)) }
}
async function deleteUser(user: ClientUser) {
  const ok = await ui.confirm({ title: 'Delete user', message: `Soft-delete ${user.username}?`, resource: user.username, impact: 'The user is marked deleted and cannot authenticate; subscription delivery fails closed. Audit history is preserved.', danger: true, confirmLabel: 'Delete user' })
  if (!ok) return
  try { await api.delete(`/users/${user.id}`); ui.success('User deleted'); await load(cursorStack.value[cursorStack.value.length - 1] || '') } catch (err) { ui.error('Delete failed', errorMessage(err)) }
}
function toggleSelected(id: string) {
  selected.value = selected.value.includes(id) ? selected.value.filter((x) => x !== id) : [...selected.value, id]
}
function openBulk() {
  bulkPreview.value = null; bulkResult.value = null
  bulkProfileId.value = profiles.value[0]?.id || ''
  bulkOpen.value = true
}
async function previewBulk() {
  bulkBusy.value = true; bulkResult.value = null
  try {
    bulkPreview.value = await api.post<any>('/users/bulk/preview', { action: bulkAction.value, user_ids: selected.value, access_profile_id: bulkProfileId.value })
  } catch (err) { ui.error('Preview failed', errorMessage(err)) } finally { bulkBusy.value = false }
}
async function executeBulk() {
  const ok = await ui.confirm({ title: 'Execute bulk action', message: `Apply “${bulkAction.value}” to ${selected.value.length} selected user(s)?`, resource: `${selected.value.length} users`, impact: 'Each affected user is validated and audited individually; partial failures are reported per item.', danger: ['delete', 'disable'].includes(bulkAction.value), confirmLabel: 'Execute' })
  if (!ok) return
  bulkBusy.value = true
  try {
    bulkResult.value = await api.post<any>('/users/bulk/execute', { action: bulkAction.value, user_ids: selected.value, access_profile_id: bulkProfileId.value })
    bulkPreview.value = bulkResult.value
    ui.success('Bulk action completed', `${bulkResult.value.items.filter((i: any) => i.ok).length} succeeded`)
    selected.value = []
    await load()
  } catch (err) { ui.error('Bulk action failed', errorMessage(err)) } finally { bulkBusy.value = false }
}

function openImport() { importResult.value = null; importText.value = ''; importFormat.value = 'csv'; importOpen.value = true }
function onImportFile(event: Event) {
  const file = (event.target as HTMLInputElement).files?.[0]
  if (!file) return
  const reader = new FileReader()
  reader.onload = () => { importText.value = String(reader.result || ''); importFormat.value = file.name.endsWith('.json') ? 'json' : 'csv' }
  reader.readAsText(file)
}
function parsedImportRows(): any[] {
  if (!importText.value.trim()) return []
  if (importFormat.value === 'json') {
    const parsed = JSON.parse(importText.value)
    return Array.isArray(parsed) ? parsed : Array.isArray(parsed.rows) ? parsed.rows : []
  }
  return csvObjects(importText.value).map((row) => ({
    username: row.username, display_name: row.display_name || '', status: row.status || '', expires_at: row.expires_at ? new Date(row.expires_at).toISOString() : null,
    access_profile_id: row.access_profile_id || profiles.value.find((p) => p.is_default)?.id || profiles.value[0]?.id || '',
    auth_policy_id: row.auth_policy_id || '', notes: row.notes || '',
    tags: row.tags ? row.tags.split(/[;|]/).map((t) => t.trim()).filter(Boolean) : [], credential_kind: row.credential_kind || 'userpass',
  }))
}
async function runImport(execute: boolean) {
  importBusy.value = true; importMode.value = execute ? 'execute' : 'preview'
  try {
    const rows = parsedImportRows()
    if (rows.length === 0) { ui.warning('Nothing to import', 'Provide JSON rows or CSV with a header row'); return }
    importResult.value = await api.post<any>(`/users/import/${execute ? 'execute' : 'preview'}`, { rows })
    if (execute) { ui.success('Import executed'); await load() }
  } catch (err) { ui.error('Import failed', errorMessage(err)) } finally { importBusy.value = false }
}

async function exportUsers() {
  try {
    const resp = await api.blob('/users/export', { query: { format: 'csv', fields: exportFields.value.join(',') } })
    downloadBlob(resp.blob, 'users.csv')
    exportOpen.value = false
    ui.success('Users exported')
  } catch (err) { ui.error('Export failed', errorMessage(err)) }
}

watch(() => route.query.new, (value) => { if (value === '1') { openCreate(); router.replace({ query: {} }) } })
onMounted(async () => {
  await loadReference()
  await load()
  if (route.query.new === '1') { openCreate(); router.replace({ query: {} }) }
})
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Users</h1><div class="page-subtitle">Client users, credentials, status, bulk actions, import/export and organization.</div></div>
      <div class="row">
        <button type="button" class="btn" @click="openImport">Import</button>
        <button type="button" class="btn" @click="exportOpen = true">Export</button>
        <button v-if="auth.can('user:write')" type="button" class="btn btn-primary" @click="openCreate"><span>+</span> New user</button>
      </div>
    </div>

    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <div class="card">
      <div class="table-toolbar">
        <select v-model="filters.status" class="select select-sm" aria-label="Status filter" @change="applyFilters">
          <option value="">All statuses</option><option value="active">Active</option><option value="disabled">Disabled</option><option value="expired">Expired</option><option value="quota_exceeded">Quota exceeded</option><option value="deleted">Deleted</option>
        </select>
        <select v-model="filters.access_profile_id" class="select select-sm" aria-label="Profile filter" @change="applyFilters">
          <option value="">All profiles</option><option v-for="p in profiles" :key="p.id" :value="p.id">{{ p.name }}</option>
        </select>
        <select v-model="filters.group_id" class="select select-sm" aria-label="Group filter" @change="applyFilters">
          <option value="">All groups</option><option v-for="g in groups" :key="g.id" :value="g.id">{{ g.name }}</option>
        </select>
        <select v-model="sort" class="select select-sm" aria-label="Sort" @change="applyFilters">
          <option value="created_at_desc">Newest first</option><option value="created_at_asc">Oldest first</option>
        </select>
        <button type="button" class="btn btn-sm" @click="resetFilters">Reset</button>
        <span class="spacer" />
        <AppSavedViews resource="users" :filters="getAllFilterParams()" :columns="visibleColumnKeys" :sort="sort" :page-size="limit" @apply="applySavedView" />
        <button type="button" class="btn btn-sm" @click="openColumns">Columns</button>
        <button type="button" class="btn btn-sm" :disabled="loading" @click="load(cursorStack[cursorStack.length - 1] || '')">Refresh</button>
      </div>
      <div v-if="selected.length > 0" class="table-toolbar">
        <span class="strong">{{ selected.length }} selected</span>
        <button v-if="auth.can('user:write')" type="button" class="btn btn-sm btn-primary" @click="openBulk">Bulk actions</button>
        <button type="button" class="btn btn-sm" @click="selected = []">Clear selection</button>
      </div>
      <AppTable :columns="displayColumns" :rows="users" :loading="loading" :selectable="auth.can('user:write')" :selected-ids="selected" empty-text="No users match the current filters" @toggle="toggleSelected">
        <template #cell-username="{ row }"><router-link :to="`/users/${row.id}`" class="strong">{{ row.username }}</router-link></template>
        <template #cell-display_name="{ row }">{{ row.display_name || '—' }}</template>
        <template #cell-status="{ row }"><AppBadge :status="row.status" /></template>
        <template #cell-access_profile_id="{ row }"><span class="small">{{ profileName(row.access_profile_id) }}</span></template>
        <template #cell-expires_at="{ row }"><span class="small">{{ formatDate(row.expires_at) }}</span></template>
        <template #cell-tags="{ row }"><span v-for="tag in (row.tags || [])" :key="tag" class="tag">{{ tag }}</span><span v-if="!(row.tags || []).length">—</span></template>
        <template #cell-last_auth_at="{ row }"><span class="small muted">{{ formatDateTime(row.last_auth_at) }}</span></template>
        <template #cell-actions="{ row }">
          <div class="row gap-1">
            <router-link class="btn btn-sm" :to="`/users/${row.id}`">Open</router-link>
            <button v-if="auth.can('user:write') && row.status !== 'deleted'" type="button" class="btn btn-sm" @click="toggleEnabled(row)">{{ row.status === 'active' ? 'Disable' : 'Enable' }}</button>
            <button v-if="auth.can('user:write') && row.status !== 'deleted'" type="button" class="btn btn-sm" @click="rotateCredential(row)">Rotate</button>
            <button v-if="auth.can('session:kick') && row.status !== 'deleted'" type="button" class="btn btn-sm" @click="kickUser(row)">Kick</button>
            <button v-if="auth.can('user:delete') && row.status !== 'deleted'" type="button" class="btn btn-sm btn-danger" @click="deleteUser(row)">Delete</button>
          </div>
        </template>
      </AppTable>
      <AppPagination :has-prev="cursorStack.length > 0" :has-next="!!nextCursor" :info="totalInfo" :loading="loading" @prev="prevPage" @next="nextPage" />
    </div>

    <AppModal :open="createOpen" title="Create client user" size="lg" @close="createOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div class="form-grid">
        <div class="form-field"><label for="u-username">Username</label><input id="u-username" v-model="newUser.username" class="input" maxlength="100" /></div>
        <div class="form-field"><label for="u-display">Display name</label><input id="u-display" v-model="newUser.display_name" class="input" /></div>
        <div class="form-field"><label for="u-profile">Access profile</label><select id="u-profile" v-model="newUser.access_profile_id" class="select"><option v-for="p in profiles" :key="p.id" :value="p.id">{{ p.name }}{{ p.is_default ? ' (default)' : '' }}</option></select></div>
        <div class="form-field"><label for="u-policy">Auth policy (optional)</label><select id="u-policy" v-model="newUser.auth_policy_id" class="select"><option value="">Default policy</option><option v-for="p in policies" :key="p.id" :value="p.id">{{ p.name }}</option></select></div>
        <div class="form-field"><label for="u-kind">Credential kind</label><select id="u-kind" v-model="newUser.credential_kind" class="select"><option value="userpass">Generated userpass (username + password)</option><option value="proxy_password">Generated proxy password</option></select></div>
        <div class="form-field"><label for="u-status">Initial status (optional)</label><select id="u-status" v-model="newUser.status" class="select"><option value="">Active</option><option value="disabled">Disabled</option></select></div>
        <div class="form-field"><label for="u-expires">Account expires (optional)</label><input id="u-expires" v-model="newUser.expires_at" type="datetime-local" class="input" /><span class="form-help">Independent from subscription expiration.</span></div>
        <div class="form-field"><label for="u-tags">Tags (comma separated)</label><input id="u-tags" v-model="newUser.tags" class="input" placeholder="vip, team-a" /></div>
        <div class="form-field full"><label for="u-notes">Internal notes</label><textarea id="u-notes" v-model="newUser.notes" class="textarea" /></div>
      </div>
      <div v-if="auth.can('quota:write')" class="stack-sm mt-3">
        <label class="checkbox-row"><input v-model="newUser.quota_enabled" type="checkbox" /> Set a traffic usage limit at creation</label>
        <div v-if="newUser.quota_enabled" class="form-grid">
          <div class="form-field"><label for="u-quota-period">Quota period</label><select id="u-quota-period" v-model="newUser.quota_period" class="select"><option value="total">Total (one-time allowance)</option><option value="monthly">Monthly</option><option value="weekly">Weekly</option><option value="daily">Daily</option></select></div>
          <div class="form-field"><label for="u-quota-limit">Traffic limit (GiB)</label><input id="u-quota-limit" v-model="newUser.quota_limit_gb" type="number" min="0" step="0.1" class="input" /><span class="form-help">Decimal GiB allowed. 0 makes the quota immediately exhausted.</span></div>
          <div class="form-field"><label for="u-quota-action">When limit is reached</label><select id="u-quota-action" v-model="newUser.quota_action" class="select"><option value="block_auth">Block authentication and subscription (block_auth)</option><option value="disable">Disable user (disable)</option><option value="notify_only">Notify only (do not block)</option></select></div>
        </div>
        <div class="small muted">The subscription link reports used and total traffic through the standard <span class="mono">Subscription-Userinfo</span> header, and the usage endpoint <span class="mono">/sub/v1/&lt;token&gt;/usage</span> is available to the user.</div>
      </div>
      <template #footer><button type="button" class="btn" @click="createOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="saving" @click="createUser">{{ saving ? 'Creating…' : 'Create user' }}</button></template>
    </AppModal>

    <AppModal :open="secretModal" :title="secretTitle" size="sm" @close="secretModal = false">
      <div class="alert-banner warning mb-3"><strong>Shown only once.</strong> This secret is not stored in plaintext and cannot be retrieved again. Copy it securely now.</div>
      <dl class="kv-list"><dt>Username</dt><dd>{{ secretUsername }}</dd><dt>Secret</dt><dd class="mono">{{ secretValue }}</dd></dl>
      <template #footer><button type="button" class="btn" @click="copySecret">Copy secret</button><button type="button" class="btn btn-primary" @click="secretModal = false; secretValue = ''">I stored it securely</button></template>
    </AppModal>

    <AppModal :open="bulkOpen" title="Bulk user actions" size="lg" @close="bulkOpen = false">
      <div class="stack">
        <div class="form-grid">
          <div class="form-field"><label for="bulk-action">Action</label><select id="bulk-action" v-model="bulkAction" class="select"><option value="enable">Enable</option><option value="disable">Disable</option><option value="delete">Soft-delete</option><option value="set_profile">Change access profile</option></select></div>
          <div v-if="bulkAction === 'set_profile'" class="form-field"><label for="bulk-profile">Access profile</label><select id="bulk-profile" v-model="bulkProfileId" class="select"><option v-for="p in profiles" :key="p.id" :value="p.id">{{ p.name }}</option></select></div>
        </div>
        <div class="row"><button type="button" class="btn" :disabled="bulkBusy" @click="previewBulk">Preview affected resources</button><button type="button" class="btn btn-primary" :disabled="bulkBusy || !bulkPreview" @click="executeBulk">Execute</button></div>
        <div v-if="bulkPreview" class="table-wrap card">
          <table class="table"><thead><tr><th>ID</th><th>Status</th><th>Result</th></tr></thead><tbody>
            <tr v-for="item in bulkPreview.items" :key="item.id"><td class="mono small">{{ item.id }}</td><td>{{ item.status || '—' }}</td><td><AppBadge v-if="item.ok" status="success" /><span v-else class="small text-danger">{{ item.error }}</span></td></tr>
          </tbody></table>
        </div>
      </div>
    </AppModal>

    <AppModal :open="importOpen" title="Import users" size="lg" @close="importOpen = false">
      <div class="stack">
        <div class="row">
          <select v-model="importFormat" class="select select-sm"><option value="csv">CSV</option><option value="json">JSON</option></select>
          <input type="file" accept=".csv,.json,text/csv,application/json" class="input input-sm" @change="onImportFile" />
          <span class="small muted">CSV headers: username, display_name, access_profile_id, status, expires_at, notes, tags</span>
        </div>
        <textarea v-model="importText" class="textarea mono" rows="10" placeholder="username,display_name,access_profile_id,status,notes,tags&#10;alice,Alice,<profile-id>,active,imported note,vip|team" />
        <div class="row"><button type="button" class="btn" :disabled="importBusy" @click="runImport(false)">Dry-run preview</button><button type="button" class="btn btn-primary" :disabled="importBusy" @click="runImport(true)">Execute import</button></div>
        <div v-if="importResult" class="card">
          <div class="card-body">
            <div class="row mb-2"><AppBadge :tone="importResult.failed ? 'warning' : 'success'" :label="importResult.dry_run ? 'Dry run' : 'Imported'" /><span>Created: {{ importResult.created }} · Failed: {{ importResult.failed }} · Duplicates: {{ importResult.duplicates }}</span></div>
            <div class="table-wrap"><table class="table"><thead><tr><th>Row</th><th>Username</th><th>Result</th><th>Credential</th></tr></thead><tbody>
              <tr v-for="row in importResult.results" :key="row.row"><td>{{ row.row }}</td><td>{{ row.username }}</td><td><AppBadge :tone="row.ok ? 'success' : 'danger'" :label="row.ok ? 'OK' : row.code || 'error'" /><span v-if="row.error" class="small"> {{ row.error }}</span></td><td class="mono small">{{ row.secret || '—' }}</td></tr>
            </tbody></table></div>
            <div v-if="importResult.secret_shown" class="alert-banner warning mt-3">Credentials shown in this result are one-time secrets; copy them now and do not store them in logs.</div>
          </div>
        </div>
      </div>
    </AppModal>

    <AppModal :open="exportOpen" title="Export users" size="sm" @close="exportOpen = false">
      <div class="stack-sm">
        <p class="small muted">Secrets, password hashes, credential ciphertext and token verifiers are never exported. CSV cells are formula-injection protected.</p>
        <div v-for="field in ['id','username','display_name','status','expires_at','access_profile_id','auth_policy_id','notes','tags','last_auth_at','created_at','updated_at']" :key="field" class="checkbox-row">
          <input :id="`exp-${field}`" v-model="exportFields" type="checkbox" :value="field" /><label :for="`exp-${field}`" class="small">{{ titleCase(field) }}</label>
        </div>
      </div>
      <template #footer><button type="button" class="btn" @click="exportOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="exportFields.length === 0" @click="exportUsers">Export CSV</button></template>
    </AppModal>

    <AppModal :open="columnsModal" title="Visible columns" size="sm" @close="columnsModal = false">
      <div class="stack-sm">
        <label v-for="col in allColumns" :key="col.key" class="checkbox-row" :class="{ hidden: col.key === 'username' }"><input v-model="columnsDraft" type="checkbox" :value="col.key" />{{ col.label }}</label>
      </div>
      <template #footer><button type="button" class="btn" @click="columnsModal = false">Cancel</button><button type="button" class="btn btn-primary" @click="saveColumns">Apply columns</button></template>
    </AppModal>
  </div>
</template>
