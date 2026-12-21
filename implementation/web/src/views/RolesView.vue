<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { titleCase } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const roles = ref<Array<{ id: string; name: string; description: string; is_builtin: boolean; permissions: string[] }>>([])
const permissions = ref<Array<{ code: string; description: string; category: string }>>([])
const loading = ref(true)
const error = ref('')
const modalOpen = ref(false)
const editing = ref<any | null>(null)
const form = ref({ name: '', description: '', permissions: [] as string[] })
const formError = ref('')
const saving = ref(false)
const categoryFilter = ref('')

const categories = ref<string[]>([])
async function load() {
  loading.value = true; error.value = ''
  try {
    const [r, p] = await Promise.all([api.get<{ items: any[] }>('/roles'), api.get<{ items: any[] }>('/permissions')])
    roles.value = r.items || []; permissions.value = p.items || []
    categories.value = Array.from(new Set(permissions.value.map((x) => x.category || 'other'))).sort()
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
function openCreate() { editing.value = null; form.value = { name: '', description: '', permissions: [] }; formError.value = ''; modalOpen.value = true }
function openEdit(role: any) { editing.value = role; form.value = { name: role.name, description: role.description, permissions: [...role.permissions] }; formError.value = ''; modalOpen.value = true }
function togglePermission(code: string) { form.value.permissions = form.value.permissions.includes(code) ? form.value.permissions.filter((p) => p !== code) : [...form.value.permissions, code] }
function selectCategory(category: string) {
  const codes = permissions.value.filter((p) => (p.category || 'other') === category).map((p) => p.code)
  const all = codes.every((c) => form.value.permissions.includes(c))
  form.value.permissions = all ? form.value.permissions.filter((p) => !codes.includes(p)) : Array.from(new Set([...form.value.permissions, ...codes]))
}
async function saveRole() {
  formError.value = ''
  if (!form.value.name.trim()) { formError.value = 'Name is required'; return }
  saving.value = true
  try {
    if (editing.value) await api.patch(`/roles/${editing.value.id}`, { name: form.value.name, description: form.value.description, permissions: form.value.permissions })
    else await api.post('/roles', form.value)
    modalOpen.value = false; ui.success(editing.value ? 'Role updated' : 'Role created'); await load()
  } catch (err) { formError.value = errorMessage(err) } finally { saving.value = false }
}
async function removeRole(role: any) {
  const ok = await ui.confirm({ title: 'Delete custom role', message: `Delete role “${role.name}”?`, resource: role.name, impact: 'The role and bindings are removed; affected administrators lose permissions immediately. Built-in roles cannot be deleted.', danger: true, confirmLabel: 'Delete role' })
  if (!ok) return
  try { await api.delete(`/roles/${role.id}`); ui.success('Role deleted'); await load() } catch (err) { ui.error('Delete failed', errorMessage(err)) }
}
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header"><div><h1>Roles & permissions</h1><div class="page-subtitle">Backend-enforced RBAC. UI visibility is not authorization; the API remains the security boundary.</div></div><button v-if="auth.can('role:write')" type="button" class="btn btn-primary" @click="openCreate">New custom role</button></div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <AppSkeleton v-if="loading && roles.length === 0" :rows="4" />
    <div v-else class="stack">
      <div v-for="role in roles" :key="role.id" class="card">
        <div class="card-header"><div class="row"><h2>{{ role.name }}</h2><AppBadge :tone="role.is_builtin ? 'info' : 'neutral'" :label="role.is_builtin ? 'Built-in' : 'Custom'" /><span class="small muted">{{ role.description }}</span></div><div class="row gap-1"><button v-if="auth.can('role:write') && !role.is_builtin" type="button" class="btn btn-sm" @click="openEdit(role)">Edit</button><button v-if="auth.can('role:write') && !role.is_builtin" type="button" class="btn btn-sm btn-danger" @click="removeRole(role)">Delete</button></div></div>
        <div class="card-body"><div class="row"><span v-for="p in role.permissions" :key="p" class="tag mono">{{ p }}</span><span v-if="role.permissions.length === 0" class="small muted">All permissions (Owner)</span></div></div>
      </div>
      <div class="card"><div class="card-header"><h2>Permission catalogue</h2><span class="small muted">{{ permissions.length }} permissions</span></div><div class="table-wrap"><table class="table"><thead><tr><th>Code</th><th>Category</th><th>Description</th></tr></thead><tbody>
        <tr v-for="p in permissions" :key="p.code"><td class="mono small">{{ p.code }}</td><td>{{ titleCase(p.category || 'other') }}</td><td class="small">{{ p.description }}</td></tr>
      </tbody></table></div></div>
    </div>

    <AppModal :open="modalOpen" :title="editing ? 'Edit custom role' : 'Create custom role'" size="lg" @close="modalOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div class="form-grid mb-3">
        <div class="form-field"><label for="r-name">Name</label><input id="r-name" v-model="form.name" class="input" maxlength="100" /></div>
        <div class="form-field"><label for="r-desc">Description</label><input id="r-desc" v-model="form.description" class="input" /></div>
      </div>
      <div class="row mb-2"><label for="role-cat-filter" class="small muted">Filter category</label><select id="role-cat-filter" v-model="categoryFilter" class="select select-sm"><option value="">All</option><option v-for="c in categories" :key="c" :value="c">{{ titleCase(c) }}</option></select></div>
      <div class="permission-matrix">
        <div v-for="category in categories" :key="category" class="permission-group" :class="{ hidden: categoryFilter && categoryFilter !== category }">
          <div class="row-between"><h3>{{ titleCase(category) }}</h3><button type="button" class="btn btn-sm" @click="selectCategory(category)">Toggle category</button></div>
          <label v-for="p in permissions.filter((x) => (x.category || 'other') === category)" :key="p.code" class="checkbox-row permission-row">
            <input type="checkbox" :checked="form.permissions.includes(p.code)" @change="togglePermission(p.code)" />
            <span class="mono small">{{ p.code }}</span><span class="small muted">{{ p.description }}</span>
          </label>
        </div>
      </div>
      <template #footer><button type="button" class="btn" @click="modalOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="saving" @click="saveRole">{{ saving ? 'Saving…' : 'Save role' }}</button></template>
    </AppModal>
  </div>
</template>

<style scoped>
.permission-matrix { max-height: 440px; overflow-y: auto; border: 1px solid var(--color-border); border-radius: 8px; padding: 10px; }
.permission-group { margin-bottom: 14px; }
.permission-row { padding: 4px 0; border-bottom: 1px solid var(--color-border); display: grid; grid-template-columns: 18px 190px 1fr; gap: 8px; align-items: center; }
</style>