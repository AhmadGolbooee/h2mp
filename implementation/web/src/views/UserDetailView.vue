<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, errorMessage } from '@/api/client'
import type { AccessProfile, AuthPolicy, QuotaForecast, UserDetail, UserNote } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatBytes, formatDate, formatDateTime, formatRelative, titleCase } from '@/utils/format'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()
const userId = computed(() => String(route.params.id || ''))
const detail = ref<UserDetail | null>(null)
const forecast = ref<QuotaForecast[]>([])
const timeline = ref<any[]>([])
const loading = ref(true)
const error = ref('')
const tab = ref('overview')
const profiles = ref<AccessProfile[]>([])
const policies = ref<AuthPolicy[]>([])

const editOpen = ref(false)
const editForm = ref({ display_name: '', status: '', expires_at: '', access_profile_id: '', auth_policy_id: '', notes: '', tags: '' })
const editBusy = ref(false)
const editError = ref('')

const noteOpen = ref(false)
const noteForm = ref({ body: '' })
const editingNote = ref<UserNote | null>(null)

const secretModal = ref(false)
const secretValue = ref('')
const secretTitle = ref('')
const secretUser = ref('')

const quotaOpen = ref(false)
const quotaForm = ref<Array<{ period: string; limit_bytes: number; reset_anchor: string; action: string; enabled: boolean }>>([])
const quotaBusy = ref(false)

const user = computed(() => detail.value?.user)
const activeSubscription = computed(() => detail.value?.subscription || null)
const nativeFormats = ['xray', 'xray-fragment', 'singbox-full', 'singbox-full-fragment', 'mihomo'] as const
const nativeLabels: Record<string, string> = {
  xray: 'Xray JSON — Normal',
  'xray-fragment': 'Xray JSON — Fragment',
  'singbox-full': 'sing-box JSON — Normal',
  'singbox-full-fragment': 'sing-box JSON — Fragment',
  mihomo: 'Mihomo YAML (complete)',
}
const subPaths = computed<Record<string, string>>(() => activeSubscription.value?.url_paths || {})
const subDefaultUrl = computed(() => activeSubscription.value?.url_path ? absoluteUrl(activeSubscription.value.url_path) : '')
function absoluteUrl(path: string) { return typeof window !== 'undefined' && window.location ? window.location.origin + path : path }
function copyText(value: string, label: string) {
  navigator.clipboard?.writeText(value).then(() => ui.success(`${label} copied`)).catch(() => ui.info('Copy unavailable'))
}
function copySubLinks() {
  const lines = [subDefaultUrl.value, ...nativeFormats.filter((f) => subPaths.value[f]).map((f) => `${nativeLabels[f]}: ${absoluteUrl(subPaths.value[f] || '')}`)].filter(Boolean)
  copyText(lines.join('\n'), 'Subscription links')
}
const notes = computed(() => detail.value?.notes || [])
const groups = computed(() => detail.value?.groups || [])
const quotas = computed(() => detail.value?.quotas || [])
const usage = computed(() => detail.value?.usage)
const isDeleted = computed(() => user.value?.status === 'deleted')

function profileName(id: string) { return profiles.value.find((p) => p.id === id)?.name || id.slice(0, 8) }
function policyName(id?: string | null) { return !id ? 'Default policy' : policies.value.find((p) => p.id === id)?.name || id.slice(0, 8) }
function copySecret() { navigator.clipboard?.writeText(secretValue.value).then(() => ui.success('Copied')).catch(() => ui.info('Copy unavailable')) }

async function load() {
  loading.value = true; error.value = ''
  try {
    detail.value = await api.get<UserDetail>(`/users/${userId.value}/detail`)
    forecast.value = await api.get<{ items: QuotaForecast[] }>('/analytics/quota-forecast', { query: { user_id: userId.value } }).then((r) => r.items || []).catch(() => [])
    timeline.value = await api.get<{ items: any[] }>(`/users/${userId.value}/timeline`).then((r) => r.items || []).catch(() => [])
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
async function loadReference() {
  try { profiles.value = (await api.get<{ items: AccessProfile[] }>('/access-profiles')).items || [] } catch { profiles.value = [] }
  try { policies.value = (await api.get<{ items: AuthPolicy[] }>('/auth-policies')).items || [] } catch { policies.value = [] }
}
function openEdit() {
  if (!user.value) return
  editError.value = ''
  editForm.value = {
    display_name: user.value.display_name || '', status: user.value.status || '', expires_at: user.value.expires_at ? new Date(user.value.expires_at).toISOString().slice(0, 16) : '',
    access_profile_id: user.value.access_profile_id, auth_policy_id: user.value.auth_policy_id || '', notes: user.value.notes || '', tags: (user.value.tags || []).join(', '),
  }
  editOpen.value = true
}
async function saveEdit() {
  if (!user.value) return
  editBusy.value = true; editError.value = ''
  try {
    await api.patch(`/users/${user.value.id}`, {
      display_name: editForm.value.display_name, status: editForm.value.status || undefined,
      expires_at: editForm.value.expires_at ? new Date(editForm.value.expires_at).toISOString() : undefined,
      access_profile_id: editForm.value.access_profile_id, auth_policy_id: editForm.value.auth_policy_id || undefined,
      clear_auth_policy: !editForm.value.auth_policy_id,
      notes: editForm.value.notes, tags: editForm.value.tags.split(',').map((t) => t.trim()).filter(Boolean),
    }, { headers: { 'If-Match': `"${user.value.version}"` } })
    editOpen.value = false
    ui.success('User updated')
    await load()
  } catch (err) { editError.value = errorMessage(err) } finally { editBusy.value = false }
}
async function toggleEnabled() {
  if (!user.value) return
  const enable = user.value.status !== 'active'
  const ok = await ui.confirm({ title: enable ? 'Enable user' : 'Disable user', message: `${enable ? 'Enable' : 'Disable'} ${user.value.username}?`, resource: user.value.username, impact: enable ? 'Authentication is allowed subject to policy/quota.' : 'New authentication denied and active sessions kicked.', danger: !enable, confirmLabel: enable ? 'Enable' : 'Disable' })
  if (!ok) return
  try { await api.post(`/users/${user.value.id}/${enable ? 'enable' : 'disable'}`); ui.success(enable ? 'User enabled' : 'User disabled'); await load() } catch (err) { ui.error('Action failed', errorMessage(err)) }
}
async function rotateCredential() {
  if (!user.value) return
  const ok = await ui.confirm({ title: 'Rotate credential', message: `Rotate credential for ${user.value.username}?`, resource: user.value.username, impact: 'Old credential is revoked immediately; active connections are kicked.', danger: true, confirmLabel: 'Rotate' })
  if (!ok) return
  try {
    const result = await api.post<any>(`/users/${user.value.id}/credentials/rotate`, { kind: user.value.credential?.kind || 'userpass' })
    secretValue.value = result.secret || ''; secretTitle.value = 'Rotated credential (shown once)'; secretUser.value = user.value.username; secretModal.value = true
    await load()
  } catch (err) { ui.error('Rotate failed', errorMessage(err)) }
}
async function kick() {
  if (!user.value) return
  const ok = await ui.confirm({ title: 'Kick sessions', message: `Disconnect all active connections for ${user.value.username}?`, resource: user.value.username, impact: 'Kick is one-shot; use disable for durable denial.', danger: true, confirmLabel: 'Kick' })
  if (!ok) return
  try { await api.post(`/users/${user.value.id}/kick`); ui.success('Kick requested'); await load() } catch (err) { ui.error('Kick failed', errorMessage(err)) }
}
async function removeUser() {
  if (!user.value) return
  const ok = await ui.confirm({ title: 'Delete user', message: `Soft-delete ${user.value.username}?`, resource: user.value.username, impact: 'The user cannot authenticate or receive subscriptions; audit history remains immutable.', danger: true, confirmLabel: 'Delete user' })
  if (!ok) return
  try { await api.delete(`/users/${user.value.id}`); ui.success('User deleted'); router.push('/users') } catch (err) { ui.error('Delete failed', errorMessage(err)) }
}
async function createSubscription() {
  if (!user.value) return
  try {
    const result = await api.post<any>('/subscriptions', { user_id: user.value.id })
    secretValue.value = result.token || ''; secretTitle.value = 'Subscription token (shown once)'; secretUser.value = user.value.username; secretModal.value = true
    await load()
  } catch (err) { ui.error('Unable to create subscription', errorMessage(err)) }
}
async function rotateSubscription() {
  if (!activeSubscription.value) return
  const ok = await ui.confirm({ title: 'Rotate subscription', message: `Rotate token for ${user.value?.username}?`, resource: activeSubscription.value.token_prefix, impact: 'Old subscription link stops working immediately; expiry is preserved.', danger: true, confirmLabel: 'Rotate token' })
  if (!ok) return
  try {
    const result = await api.post<any>(`/subscriptions/${activeSubscription.value.id}/rotate`, {}, { headers: { 'If-Match': `"${activeSubscription.value.version}"` } })
    secretValue.value = result.token || ''; secretTitle.value = 'Rotated subscription token (shown once)'; secretUser.value = user.value?.username || ''; secretModal.value = true
    await load()
  } catch (err) { ui.error('Rotate failed', errorMessage(err)) }
}
async function revokeSubscription() {
  if (!activeSubscription.value) return
  const ok = await ui.confirm({ title: 'Revoke subscription', message: `Revoke subscription for ${user.value?.username}?`, resource: activeSubscription.value.token_prefix, impact: 'The public link fails closed immediately. A new subscription can be created later.', danger: true, confirmLabel: 'Revoke' })
  if (!ok) return
  try { await api.delete(`/subscriptions/${activeSubscription.value.id}`); ui.success('Subscription revoked'); await load() } catch (err) { ui.error('Revoke failed', errorMessage(err)) }
}

function openNote(note?: UserNote) {
  editingNote.value = note || null
  noteForm.value = { body: note?.body || '' }
  noteOpen.value = true
}
async function saveNote() {
  try {
    if (editingNote.value) {
      await api.patch(`/users/${userId.value}/notes/${editingNote.value.id}`, { body: noteForm.value.body }, { headers: { 'If-Match': `"${editingNote.value.version}"` } })
    } else {
      await api.post(`/users/${userId.value}/notes`, { body: noteForm.value.body })
    }
    noteOpen.value = false
    ui.success(editingNote.value ? 'Note updated' : 'Note added')
    await load()
  } catch (err) { ui.error('Unable to save note', errorMessage(err)) }
}
async function deleteNote(note: UserNote) {
  const ok = await ui.confirm({ title: 'Delete note', message: 'Delete this internal note?', confirmLabel: 'Delete', danger: true })
  if (!ok) return
  try { await api.delete(`/users/${userId.value}/notes/${note.id}`); ui.success('Note deleted'); await load() } catch (err) { ui.error('Unable to delete note', errorMessage(err)) }
}

function openQuotaEdit() {
  quotaForm.value = quotas.value.map((q) => ({ period: q.period, limit_bytes: q.limit_bytes, reset_anchor: q.reset_anchor, action: q.action, enabled: q.enabled }))
  if (quotaForm.value.length === 0) quotaForm.value.push({ period: 'monthly', limit_bytes: 0, reset_anchor: new Date().toISOString().slice(0, 10) + 'T00:00:00Z', action: 'block_auth', enabled: true })
  quotaOpen.value = true
}
function addQuota() { quotaForm.value.push({ period: 'monthly', limit_bytes: 0, reset_anchor: new Date().toISOString().slice(0, 10) + 'T00:00:00Z', action: 'block_auth', enabled: true }) }
async function saveQuotas() {
  quotaBusy.value = true
  try {
    await api.put(`/users/${userId.value}/quota`, { quotas: quotaForm.value.map((q) => ({ ...q, reset_anchor: q.reset_anchor.length <= 10 ? q.reset_anchor + 'T00:00:00Z' : q.reset_anchor })) })
    quotaOpen.value = false
    ui.success('Quotas updated')
    await load()
  } catch (err) { ui.error('Unable to update quotas', errorMessage(err)) } finally { quotaBusy.value = false }
}

onMounted(async () => { await loadReference(); await load() })
</script>

<template>
  <div>
    <div class="page-header">
      <div>
        <h1>{{ user?.username || 'User' }}</h1>
        <div class="page-subtitle">User detail, subscription, quota forecast, notes, sessions and audit history.</div>
      </div>
      <div class="row">
        <router-link to="/users" class="btn">Back to users</router-link>
        <button v-if="auth.can('user:write') && !isDeleted" type="button" class="btn" @click="openEdit">Edit</button>
        <button v-if="auth.can('user:write') && !isDeleted" type="button" class="btn" @click="toggleEnabled">{{ user?.status === 'active' ? 'Disable' : 'Enable' }}</button>
        <button v-if="auth.can('user:write') && !isDeleted" type="button" class="btn" @click="rotateCredential">Rotate credential</button>
        <button v-if="auth.can('session:kick') && !isDeleted" type="button" class="btn" @click="kick">Kick</button>
        <button v-if="auth.can('user:delete') && !isDeleted" type="button" class="btn btn-danger" @click="removeUser">Delete</button>
      </div>
    </div>

    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <AppSkeleton v-if="loading && !detail" :rows="6" />
    <template v-else-if="detail && user">
      <div class="grid grid-4 mb-4">
        <div class="card kpi-card"><div class="kpi-label">Status</div><div class="kpi-value"><AppBadge :status="user.status" /></div><div class="kpi-meta">Version {{ user.version }}</div></div>
        <div class="card kpi-card"><div class="kpi-label">Access profile</div><div class="kpi-value small-title">{{ profileName(user.access_profile_id) }}</div><div class="kpi-meta">{{ policyName(user.auth_policy_id) }}</div></div>
        <div class="card kpi-card"><div class="kpi-label">Account expires</div><div class="kpi-value small-title">{{ formatDate(user.expires_at) }}</div><div class="kpi-meta">Last auth {{ formatRelative(user.last_auth_at) }}</div></div>
        <div class="card kpi-card"><div class="kpi-label">Subscription</div><div class="kpi-value small-title">{{ activeSubscription ? titleCase(activeSubscription.status) : 'None' }}</div><div class="kpi-meta">{{ activeSubscription ? 'Expires ' + formatDate(activeSubscription.expires_at) : 'No active subscription' }}</div></div>
      </div>

      <div class="tabs">
        <button type="button" class="tab" :class="{ active: tab === 'overview' }" @click="tab = 'overview'">Overview</button>
        <button type="button" class="tab" :class="{ active: tab === 'subscription' }" @click="tab = 'subscription'">Subscription</button>
        <button type="button" class="tab" :class="{ active: tab === 'quota' }" @click="tab = 'quota'">Quota & forecast</button>
        <button type="button" class="tab" :class="{ active: tab === 'notes' }" @click="tab = 'notes'">Notes</button>
        <button type="button" class="tab" :class="{ active: tab === 'timeline' }" @click="tab = 'timeline'">Timeline</button>
        <button type="button" class="tab" :class="{ active: tab === 'sessions' }" @click="tab = 'sessions'">Sessions & operations</button>
        <button type="button" class="tab" :class="{ active: tab === 'audit' }" @click="tab = 'audit'">Audit</button>
      </div>

      <div v-if="tab === 'overview'" class="grid grid-2">
        <div class="card"><div class="card-header"><h2>Account</h2></div><div class="card-body">
          <dl class="kv-list">
            <dt>User ID</dt><dd class="mono">{{ user.id }}</dd>
            <dt>Username</dt><dd>{{ user.username }}</dd>
            <dt>Display name</dt><dd>{{ user.display_name || '—' }}</dd>
            <dt>Status</dt><dd><AppBadge :status="user.status" /></dd>
            <dt>Account expires</dt><dd>{{ formatDateTime(user.expires_at) }}</dd>
            <dt>Access profile</dt><dd>{{ profileName(user.access_profile_id) }}</dd>
            <dt>Auth policy</dt><dd>{{ policyName(user.auth_policy_id) }}</dd>
            <dt>Credential</dt><dd>{{ user.credential ? `${titleCase(user.credential.kind)} · ${titleCase(user.credential.status)}` : 'None active' }}</dd>
            <dt>Created</dt><dd>{{ formatDateTime(user.created_at) }}</dd>
            <dt>Updated</dt><dd>{{ formatDateTime(user.updated_at) }}</dd>
            <dt>Notes</dt><dd>{{ user.notes || '—' }}</dd>
            <dt>Tags</dt><dd><span v-for="tag in (user.tags || [])" :key="tag" class="tag">{{ tag }}</span><span v-if="!(user.tags || []).length">—</span></dd>
          </dl>
        </div></div>
        <div class="stack">
          <div class="card"><div class="card-header"><h2>Groups & related instances</h2></div><div class="card-body">
            <div class="row mb-3"><span class="small muted">Groups</span><span v-for="g in groups" :key="g.id" class="tag">{{ g.name }}</span><span v-if="groups.length === 0" class="small muted">No groups</span></div>
            <div class="row"><span class="small muted">Linked instances</span><span v-for="id in detail.instance_ids" :key="id" class="tag mono">{{ id.slice(0, 8) }}</span><span v-if="detail.instance_ids.length === 0" class="small muted">No linked instances</span></div>
          </div></div>
          <div class="card"><div class="card-header"><h2>Quick actions</h2></div><div class="card-body row">
            <button v-if="auth.can('user:write') && !isDeleted" type="button" class="btn" @click="openNote()">Add note</button>
            <button v-if="auth.can('user:write') && !isDeleted" type="button" class="btn" @click="openQuotaEdit">Edit quotas</button>
            <button v-if="auth.can('subscription:write') && !isDeleted" type="button" class="btn" @click="createSubscription">{{ activeSubscription ? 'Create blocked (active exists)' : 'Create subscription' }}</button>
            <router-link v-if="activeSubscription" class="btn" :to="`/subscriptions/${activeSubscription.id}`">Open subscription</router-link>
          </div></div>
        </div>
      </div>

      <div v-else-if="tab === 'subscription'" class="card">
        <div class="card-header"><h2>Subscription</h2><div class="row"><button v-if="activeSubscription && auth.can('subscription:write')" type="button" class="btn btn-sm" @click="rotateSubscription">Rotate token</button><button v-if="activeSubscription && auth.can('subscription:write')" type="button" class="btn btn-sm btn-danger" @click="revokeSubscription">Revoke</button></div></div>
        <div v-if="activeSubscription" class="card-body">
          <dl class="kv-list">
            <dt>ID</dt><dd class="mono">{{ activeSubscription.id }}</dd>
            <dt>Status</dt><dd><AppBadge :status="activeSubscription.status" /></dd>
            <dt>Token prefix</dt><dd class="mono">{{ activeSubscription.token_prefix }}</dd>
            <dt>Formats</dt><dd><span v-for="f in activeSubscription.formats" :key="f" class="tag">{{ f }}</span></dd>
            <dt>Expires</dt><dd>{{ formatDateTime(activeSubscription.expires_at) }}</dd>
            <dt>Fetch count</dt><dd>{{ activeSubscription.fetch_count }}</dd>
            <dt>Last fetched</dt><dd>{{ formatDateTime(activeSubscription.last_fetched_at) }}</dd>
            <dt>Rotated</dt><dd>{{ formatDateTime(activeSubscription.rotated_at) }}</dd>
            <dt>Version</dt><dd>{{ activeSubscription.version }}</dd>
          </dl>
          <div v-if="subDefaultUrl" class="stack-sm mt-3">
            <div class="row-between"><strong>Subscription URLs (stored encrypted)</strong><button type="button" class="btn btn-sm" @click="copySubLinks">Copy all links</button></div>
            <div class="form-field"><label>Default URL</label><div class="row"><input class="input mono" readonly :value="subDefaultUrl" /><button type="button" class="btn btn-sm" @click="copyText(subDefaultUrl, 'Default URL')">Copy</button></div></div>
            <div v-for="f in nativeFormats" :key="f" v-show="subPaths[f]" class="form-field">
              <label>{{ nativeLabels[f] }}</label>
              <div class="row"><input class="input mono" readonly :value="absoluteUrl(subPaths[f] || '')" /><button type="button" class="btn btn-sm" @click="copyText(absoluteUrl(subPaths[f] || ''), nativeLabels[f] || f)">Copy</button></div>
            </div>
            <div class="form-field"><label>Usage endpoint (JSON)</label><div class="row"><input class="input mono" readonly :value="`${subDefaultUrl}/usage`" /><button type="button" class="btn btn-sm" @click="copyText(`${subDefaultUrl}/usage`, 'Usage endpoint')">Copy</button></div></div>
            <div class="small muted">Clients receive used/total/expiry traffic in the standard <span class="mono">Subscription-Userinfo</span> response header when fetching this link.</div>
          </div>
          <div v-else class="alert-banner warning mt-3">This legacy subscription has no stored link. Rotate it once to generate and persist Xray/sing-box/Mihomo links.</div>
        </div>
        <div v-else class="card-body"><div class="empty-state"><div class="empty-title">No active subscription</div><div>Create one from the overview tab.</div></div></div>
      </div>

      <div v-else-if="tab === 'quota'" class="stack">
        <div class="card"><div class="card-header"><h2>Quota definitions</h2><button v-if="auth.can('quota:write')" type="button" class="btn btn-sm" @click="openQuotaEdit">Edit quotas</button></div>
          <div class="table-wrap"><table class="table"><thead><tr><th>Period</th><th>Limit</th><th>Action</th><th>Enabled</th><th>Reset anchor</th></tr></thead><tbody>
            <tr v-for="q in quotas" :key="q.id"><td>{{ titleCase(q.period) }}</td><td>{{ formatBytes(q.limit_bytes) }}</td><td><AppBadge :status="q.action" :tone="q.action === 'notify_only' ? 'info' : q.action === 'disable' ? 'danger' : 'warning'" /></td><td>{{ q.enabled ? 'Yes' : 'No' }}</td><td class="small">{{ q.reset_anchor }}</td></tr>
            <tr v-if="quotas.length === 0"><td colspan="5" class="table-empty">No quotas configured</td></tr>
          </tbody></table></div>
        </div>
        <div class="card"><div class="card-header"><h2>Deterministic forecast</h2><span class="small muted">Estimates, not guarantees</span></div>
          <div class="table-wrap"><table class="table"><thead><tr><th>Quota</th><th>Used</th><th>Reserved</th><th>Remaining</th><th>7d average/day</th><th>Estimated exhaustion</th><th>Action</th></tr></thead><tbody>
            <tr v-for="f in forecast" :key="f.quota_id"><td>{{ titleCase(f.period) }}</td><td>{{ formatBytes(f.used_bytes) }}</td><td>{{ formatBytes(f.reserved_bytes) }}</td><td>{{ formatBytes(f.remaining_bytes) }}</td><td>{{ formatBytes(f.average_bytes_per_day) }}</td><td>{{ f.exhausted ? 'Already exhausted' : f.estimated_exhaustion_at ? formatDateTime(f.estimated_exhaustion_at) : 'Insufficient recent data' }}</td><td><AppBadge :status="f.action" /></td></tr>
            <tr v-if="forecast.length === 0"><td colspan="7" class="table-empty">No quota forecast available</td></tr>
          </tbody></table></div>
          <div class="card-body"><p class="small muted">Method: accepted traffic over the last 7 days divided by 7, applied to the current remaining quota. Assumes similar future usage; no ML model is used.</p></div>
        </div>
        <div v-if="usage" class="card"><div class="card-header"><h2>Current usage</h2></div><div class="card-body"><pre class="code-block">{{ JSON.stringify(usage, null, 2) }}</pre></div></div>
      </div>

      <div v-else-if="tab === 'notes'" class="card">
        <div class="card-header"><h2>Internal notes</h2><button v-if="auth.can('user:write')" type="button" class="btn btn-sm" @click="openNote()">Add note</button></div>
        <div class="card-body">
          <div v-for="note in notes" :key="note.id" class="timeline-item">
            <span class="timeline-dot note" />
            <div class="timeline-content">
              <div class="row-between"><span class="small muted">{{ note.author_id.slice(0, 8) }} · {{ formatDateTime(note.created_at) }}</span><div class="row gap-1"><button v-if="auth.can('user:write')" type="button" class="btn btn-sm" @click="openNote(note)">Edit</button><button v-if="auth.can('user:write')" type="button" class="btn btn-sm btn-danger" @click="deleteNote(note)">Delete</button></div></div>
              <p class="mt-1">{{ note.body }}</p>
            </div>
          </div>
          <div v-if="notes.length === 0" class="empty-state">No internal notes yet</div>
        </div>
      </div>

      <div v-else-if="tab === 'timeline'" class="card">
        <div class="card-header"><h2>User timeline</h2></div>
        <div class="card-body">
          <ul class="timeline">
            <li v-for="item in timeline" :key="item.kind + item.id" class="timeline-item">
              <span class="timeline-dot" :class="{ note: item.kind === 'note' }" />
              <div class="timeline-content">
                <div class="row-between"><span class="strong small">{{ item.kind === 'note' ? 'Internal note' : item.action }}</span><span class="small muted">{{ formatDateTime(item.at) }}</span></div>
                <div v-if="item.body" class="small mt-1">{{ item.body }}</div>
                <div v-else class="small muted">{{ item.actor_type }} · {{ item.outcome }}</div>
              </div>
            </li>
          </ul>
          <div v-if="timeline.length === 0" class="empty-state">No timeline entries</div>
        </div>
      </div>

      <div v-else-if="tab === 'sessions'" class="grid grid-2">
        <div class="card"><div class="card-header"><h2>Online sessions</h2></div><div class="card-body">
          <div v-for="s in detail.online_sessions" :key="s.instance_id" class="row-between border-row"><span class="mono small">{{ s.instance_id.slice(0, 8) }}</span><span>{{ s.online_count }} online</span><span class="small muted">{{ formatRelative(s.observed_at) }}</span></div>
          <div v-if="detail.online_sessions.length === 0" class="empty-state">No online session evidence</div>
          <p class="small muted mt-2">Session evidence is Agent-derived /online data; per-session mapping is not available (documented G-B24 limitation).</p>
        </div></div>
        <div class="card"><div class="card-header"><h2>Recent operations</h2></div><div class="table-wrap"><table class="table"><thead><tr><th>Type</th><th>Status</th><th>Created</th></tr></thead><tbody>
          <tr v-for="task in detail.recent_operations" :key="task.id"><td>{{ task.type }}</td><td><AppBadge :status="task.status" /></td><td class="small">{{ formatRelative(task.created_at) }}</td></tr>
          <tr v-if="detail.recent_operations.length === 0"><td colspan="3" class="table-empty">No operations</td></tr>
        </tbody></table></div></div>
      </div>

      <div v-else class="card">
        <div class="card-header"><h2>Audit history</h2><router-link to="/audit" class="small">Open audit explorer →</router-link></div>
        <div class="table-wrap"><table class="table"><thead><tr><th>Time</th><th>Action</th><th>Actor</th><th>Outcome</th></tr></thead><tbody>
          <tr v-for="ev in detail.recent_audit" :key="ev.id"><td class="small">{{ formatDateTime(ev.ts) }}</td><td>{{ ev.action }}</td><td class="small">{{ ev.actor_type }} {{ ev.actor_id ? ev.actor_id.slice(0, 8) : '' }}</td><td><AppBadge :status="ev.outcome" :tone="ev.outcome === 'success' ? 'success' : 'danger'" /></td></tr>
          <tr v-if="detail.recent_audit.length === 0"><td colspan="4" class="table-empty">No audit events</td></tr>
        </tbody></table></div>
      </div>
    </template>

    <AppModal :open="editOpen" title="Edit client user" size="lg" @close="editOpen = false">
      <div v-if="editError" class="alert-banner danger mb-3">{{ editError }}</div>
      <div class="form-grid">
        <div class="form-field"><label for="eu-display">Display name</label><input id="eu-display" v-model="editForm.display_name" class="input" /></div>
        <div class="form-field"><label for="eu-status">Status</label><select id="eu-status" v-model="editForm.status" class="select"><option value="active">Active</option><option value="disabled">Disabled</option><option value="expired">Expired</option><option value="quota_exceeded">Quota exceeded</option></select></div>
        <div class="form-field"><label for="eu-profile">Access profile</label><select id="eu-profile" v-model="editForm.access_profile_id" class="select"><option v-for="p in profiles" :key="p.id" :value="p.id">{{ p.name }}</option></select></div>
        <div class="form-field"><label for="eu-policy">Auth policy</label><select id="eu-policy" v-model="editForm.auth_policy_id" class="select"><option value="">Default policy</option><option v-for="p in policies" :key="p.id" :value="p.id">{{ p.name }}</option></select></div>
        <div class="form-field"><label for="eu-expires">Account expires</label><input id="eu-expires" v-model="editForm.expires_at" type="datetime-local" class="input" /></div>
        <div class="form-field"><label for="eu-tags">Tags</label><input id="eu-tags" v-model="editForm.tags" class="input" /></div>
        <div class="form-field full"><label for="eu-notes">Notes</label><textarea id="eu-notes" v-model="editForm.notes" class="textarea" /></div>
      </div>
      <template #footer><button type="button" class="btn" @click="editOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="editBusy" @click="saveEdit">{{ editBusy ? 'Saving…' : 'Save changes' }}</button></template>
    </AppModal>

    <AppModal :open="noteOpen" :title="editingNote ? 'Edit note' : 'Add note'" size="sm" @close="noteOpen = false">
      <div class="form-field"><label for="note-body">Note</label><textarea id="note-body" v-model="noteForm.body" class="textarea" maxlength="4000" /></div>
      <template #footer><button type="button" class="btn" @click="noteOpen = false">Cancel</button><button type="button" class="btn btn-primary" @click="saveNote">Save note</button></template>
    </AppModal>

    <AppModal :open="quotaOpen" title="Edit user quotas" size="lg" @close="quotaOpen = false">
      <div class="stack">
        <div v-for="(q, idx) in quotaForm" :key="idx" class="card"><div class="card-body form-grid">
          <div class="form-field"><label>Period</label><select v-model="q.period" class="select"><option value="daily">Daily</option><option value="weekly">Weekly</option><option value="monthly">Monthly</option><option value="total">Total</option></select></div>
          <div class="form-field"><label>Limit bytes (0 = zero quota)</label><input v-model.number="q.limit_bytes" type="number" min="0" class="input" /></div>
          <div class="form-field"><label>Action</label><select v-model="q.action" class="select"><option value="block_auth">Block auth</option><option value="disable">Disable user</option><option value="notify_only">Notify only</option></select></div>
          <div class="form-field"><label>Reset anchor (UTC)</label><input v-model="q.reset_anchor" class="input" placeholder="2026-01-01T00:00:00Z" /></div>
          <div class="form-field"><label class="checkbox-row"><input v-model="q.enabled" type="checkbox" /> Enabled</label></div>
        </div></div>
        <div class="row"><button type="button" class="btn" @click="addQuota">Add quota</button><span class="small muted">Replacing quotas is audited and preserves M7 semantics (disable &gt; block_auth &gt; notify_only).</span></div>
      </div>
      <template #footer><button type="button" class="btn" @click="quotaOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="quotaBusy" @click="saveQuotas">Save quotas</button></template>
    </AppModal>

    <AppModal :open="secretModal" :title="secretTitle" size="sm" @close="secretModal = false">
      <div class="alert-banner warning mb-3">Shown only once. Store it securely; it cannot be retrieved later.</div>
      <dl class="kv-list"><dt>User</dt><dd>{{ secretUser }}</dd><dt>Secret</dt><dd class="mono">{{ secretValue }}</dd></dl>
      <template #footer><button type="button" class="btn" @click="copySecret">Copy</button><button type="button" class="btn btn-primary" @click="secretModal = false; secretValue = ''">Done</button></template>
    </AppModal>
  </div>
</template>

<style scoped>
.small-title { font-size: 16px; line-height: 1.3; }
.border-row { border-bottom: 1px solid var(--color-border); padding: 8px 0; }
</style>