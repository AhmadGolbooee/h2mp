<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { AuthPolicy, InstanceList, InstanceView } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatDate } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const policies = ref<AuthPolicy[]>([])
const instances = ref<InstanceView[]>([])
const loading = ref(true)
const error = ref('')
const editOpen = ref(false)
const editing = ref<AuthPolicy | null>(null)
const saving = ref(false)
const formError = ref('')
const form = ref<any>({ name: '', mode: 'http', instance_id: '', fail_closed: true, offline_snapshot_ttl_seconds: 900, priority: 100, enabled: true, allow_hwid: false, device_limit_default: null, online_limit_default: null, ip_limit_default: null })

function instanceName(id?: string | null) { return id ? (instances.value.find((i) => i.instance.id === id)?.instance.name || id.slice(0, 8)) : 'All instances' }
async function load() {
  loading.value = true; error.value = ''
  try {
    const [p, inst] = await Promise.all([
      api.get<{ items: AuthPolicy[] }>('/auth-policies'),
      api.get<InstanceList>('/instances', { query: { limit: 200 } }).catch(() => ({ items: [] })),
    ])
    policies.value = p.items || []; instances.value = inst.items || []
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
function openCreate() {
  editing.value = null; formError.value = ''
  form.value = { name: '', mode: 'http', instance_id: '', fail_closed: true, offline_snapshot_ttl_seconds: 900, priority: 100, enabled: true, allow_hwid: false, device_limit_default: null, online_limit_default: null, ip_limit_default: null }
  editOpen.value = true
}
function openEdit(p: AuthPolicy) {
  editing.value = p; formError.value = ''
  form.value = { name: p.name, mode: p.mode, instance_id: (p as any).instance_id || '', fail_closed: p.fail_closed, offline_snapshot_ttl_seconds: p.offline_snapshot_ttl_seconds, priority: p.priority, enabled: (p as any).enabled ?? true, allow_hwid: (p as any).allow_hwid ?? false, device_limit_default: (p as any).device_limit_default ?? null, online_limit_default: (p as any).online_limit_default ?? null, ip_limit_default: (p as any).ip_limit_default ?? null }
  editOpen.value = true
}
async function save() {
  formError.value = ''
  if (!form.value.name.trim()) { formError.value = 'Name is required'; return }
  saving.value = true
  try {
    const body: any = {
      name: form.value.name.trim(), mode: form.value.mode, fail_closed: !!form.value.fail_closed,
      offline_snapshot_ttl_seconds: Number(form.value.offline_snapshot_ttl_seconds), priority: Number(form.value.priority),
      enabled: !!form.value.enabled, allow_hwid: !!form.value.allow_hwid,
    }
    if (form.value.instance_id) body.instance_id = form.value.instance_id; else if (editing.value) body.clear_instance = true
    for (const k of ['device_limit_default', 'online_limit_default', 'ip_limit_default']) if (form.value[k] !== null && form.value[k] !== '') body[k] = Number(form.value[k])
    if (editing.value) await api.patch(`/auth-policies/${editing.value.id}`, body, { headers: { 'If-Match': `"${editing.value.version}"` } })
    else await api.post('/auth-policies', body)
    editOpen.value = false; ui.success(editing.value ? 'Auth policy updated' : 'Auth policy created'); await load()
  } catch (err) { formError.value = errorMessage(err) } finally { saving.value = false }
}
async function remove(p: AuthPolicy) {
  const ok = await ui.confirm({ title: 'Delete auth policy', message: `Delete auth policy “${p.name}”?`, resource: p.name, impact: 'Users assigned to this policy must be moved to another policy first.', danger: true, confirmLabel: 'Delete policy' })
  if (!ok) return
  try { await api.delete(`/auth-policies/${p.id}`); ui.success('Auth policy deleted'); await load() } catch (err) { ui.error('Delete failed', errorMessage(err)) }
}
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Auth policies</h1><div class="page-subtitle">Per-user authentication policy: mode, offline snapshot TTL, fail-closed behavior, limits and priority. The built-in default policy applies when a user has no policy.</div></div>
      <button v-if="auth.can('policy:write')" type="button" class="btn btn-primary" @click="openCreate">New auth policy</button>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <AppSkeleton v-if="loading && policies.length === 0" :rows="4" />
    <div v-else class="grid grid-2">
      <div v-for="p in policies" :key="p.id" class="card">
        <div class="card-header"><h2>{{ p.name }}</h2><AppBadge :status="`v${p.version}`" /></div>
        <div class="card-body">
          <dl class="kv-list">
            <dt>Mode</dt><dd>{{ p.mode }}</dd>
            <dt>Instance</dt><dd>{{ instanceName((p as any).instance_id) }}</dd>
            <dt>Fail closed</dt><dd>{{ p.fail_closed ? 'Yes' : 'No' }}</dd>
            <dt>Offline snapshot TTL</dt><dd>{{ p.offline_snapshot_ttl_seconds }}s</dd>
            <dt>Priority</dt><dd>{{ p.priority }}</dd>
            <dt>Enabled</dt><dd>{{ (p as any).enabled === false ? 'No' : 'Yes' }}</dd>
            <dt>Updated</dt><dd>{{ formatDate((p as any).updated_at) }}</dd>
          </dl>
        </div>
        <div class="card-body row">
          <button v-if="auth.can('policy:write')" type="button" class="btn btn-sm btn-primary" @click="openEdit(p)">Edit</button>
          <button v-if="auth.can('policy:write')" type="button" class="btn btn-sm btn-danger" @click="remove(p)">Delete</button>
        </div>
      </div>
      <div v-if="policies.length === 0" class="card"><div class="empty-state"><div class="empty-title">No custom auth policies</div><div>Users without an explicit policy use the built-in default policy.</div></div></div>
    </div>

    <AppModal :open="editOpen" :title="editing ? 'Edit auth policy' : 'New auth policy'" size="lg" @close="editOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div class="form-grid">
        <div class="form-field"><label for="apol-name">Name</label><input id="apol-name" v-model="form.name" class="input" maxlength="100" /></div>
        <div class="form-field"><label for="apol-mode">Mode</label><select id="apol-mode" v-model="form.mode" class="select"><option value="http">http (platform-managed)</option><option value="static_userpass">static_userpass</option><option value="static_password">static_password</option></select></div>
        <div class="form-field"><label for="apol-inst">Instance (optional)</label><select id="apol-inst" v-model="form.instance_id" class="select"><option value="">All instances</option><option v-for="i in instances" :key="i.instance.id" :value="i.instance.id">{{ i.instance.name }}</option></select></div>
        <div class="form-field"><label for="apol-ttl">Offline snapshot TTL (seconds)</label><input id="apol-ttl" v-model.number="form.offline_snapshot_ttl_seconds" type="number" min="0" max="86400" class="input" /></div>
        <div class="form-field"><label for="apol-priority">Priority</label><input id="apol-priority" v-model.number="form.priority" type="number" class="input" /></div>
        <div class="form-field"><label class="checkbox-row"><input v-model="form.fail_closed" type="checkbox" />Fail closed when authd/offline state unavailable</label><label class="checkbox-row"><input v-model="form.enabled" type="checkbox" />Enabled</label></div>
        <div class="form-field"><label for="apol-dev">Device limit (optional)</label><input id="apol-dev" v-model.number="form.device_limit_default" type="number" min="0" class="input" /></div>
        <div class="form-field"><label for="apol-onl">Online limit (optional)</label><input id="apol-onl" v-model.number="form.online_limit_default" type="number" min="0" class="input" /></div>
        <div class="form-field"><label for="apol-ip">IP limit (optional)</label><input id="apol-ip" v-model.number="form.ip_limit_default" type="number" min="0" class="input" /></div>
      </div>
      <template #footer><button type="button" class="btn" @click="editOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="saving" @click="save">{{ saving ? 'Saving…' : 'Save policy' }}</button></template>
    </AppModal>
  </div>
</template>
