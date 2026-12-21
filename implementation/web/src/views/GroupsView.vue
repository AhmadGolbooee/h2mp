<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { ClientUser, UserGroup } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatDate } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const groups = ref<UserGroup[]>([])
const users = ref<ClientUser[]>([])
const loading = ref(true)
const error = ref('')
const search = ref('')
const selectedId = ref('')
const members = ref<string[]>([])
const membersLoading = ref(false)
const memberSearch = ref('')

const editOpen = ref(false)
const editing = ref<UserGroup | null>(null)
const form = ref({ name: '', description: '' })
const formError = ref('')
const saving = ref(false)

const selectedGroup = computed(() => groups.value.find((g) => g.id === selectedId.value) || null)
const filteredUsers = computed(() => {
  const q = memberSearch.value.trim().toLowerCase()
  if (!q) return users.value
  return users.value.filter((u) => u.username.toLowerCase().includes(q) || u.display_name.toLowerCase().includes(q))
})
const filteredGroups = computed(() => {
  const q = search.value.trim().toLowerCase()
  return q ? groups.value.filter((g) => g.name.toLowerCase().includes(q) || g.description.toLowerCase().includes(q)) : groups.value
})

async function load() {
  loading.value = true; error.value = ''
  try {
    const [g, u] = await Promise.all([
      api.get<{ items: UserGroup[] }>('/user-groups'),
      api.get<{ items: ClientUser[] }>('/users', { query: { limit: 200 } }),
    ])
    groups.value = g.items || []
    users.value = u.items || []
    if (!selectedId.value && groups.value.length > 0) selectedId.value = groups.value[0].id
    if (selectedId.value) await loadMembers()
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
async function loadMembers() {
  if (!selectedId.value) return
  membersLoading.value = true
  try {
    const resp = await api.get<{ group: UserGroup; member_ids: string[] }>(`/user-groups/${selectedId.value}`)
    members.value = resp.member_ids || []
  } catch (err) { ui.error('Unable to load members', errorMessage(err)) } finally { membersLoading.value = false }
}
function selectGroup(group: UserGroup) { selectedId.value = group.id; loadMembers() }
function openCreate() { editing.value = null; form.value = { name: '', description: '' }; formError.value = ''; editOpen.value = true }
function openEdit(group: UserGroup) { editing.value = group; form.value = { name: group.name, description: group.description }; formError.value = ''; editOpen.value = true }
async function saveGroup() {
  formError.value = ''
  if (!form.value.name.trim()) { formError.value = 'Name is required'; return }
  saving.value = true
  try {
    if (editing.value) {
      await api.patch(`/user-groups/${editing.value.id}`, form.value, { headers: { 'If-Match': `"${editing.value.version}"` } })
    } else {
      await api.post('/user-groups', form.value)
    }
    editOpen.value = false
    ui.success(editing.value ? 'Group updated' : 'Group created')
    await load()
  } catch (err) { formError.value = errorMessage(err) } finally { saving.value = false }
}
async function deleteGroup(group: UserGroup) {
  const ok = await ui.confirm({ title: 'Delete group', message: `Delete group “${group.name}”?`, resource: group.name, impact: 'Membership links are removed; users and their access profiles are unchanged. Groups carry no authorization semantics.', danger: true, confirmLabel: 'Delete group' })
  if (!ok) return
  try {
    await api.delete(`/user-groups/${group.id}`)
    if (selectedId.value === group.id) selectedId.value = ''
    ui.success('Group deleted')
    await load()
  } catch (err) { ui.error('Delete failed', errorMessage(err)) }
}
function toggleMember(id: string) { members.value = members.value.includes(id) ? members.value.filter((m) => m !== id) : [...members.value, id] }
async function saveMembers() {
  if (!selectedGroup.value) return
  const ok = await ui.confirm({ title: 'Update group members', message: `Replace membership for “${selectedGroup.value.name}” with ${members.value.length} user(s)?`, resource: selectedGroup.value.name, impact: 'Only organizational membership changes; no authorization is granted by group membership.', confirmLabel: 'Save membership' })
  if (!ok) return
  try {
    await api.put(`/user-groups/${selectedGroup.value.id}/members`, { user_ids: members.value })
    ui.success('Membership updated')
    await loadMembers()
  } catch (err) { ui.error('Unable to update membership', errorMessage(err)) }
}
function memberNames(): string[] {
  return members.value.map((id) => users.value.find((u) => u.id === id)?.username || id.slice(0, 8))
}

onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Groups</h1><div class="page-subtitle">Organizational groups and labels. Membership is not an authorization boundary.</div></div>
      <button v-if="auth.can('user:write')" type="button" class="btn btn-primary" @click="openCreate">New group</button>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <AppSkeleton v-if="loading && groups.length === 0" :rows="4" />
    <div v-else class="grid grid-2">
      <div class="card">
        <div class="table-toolbar">
          <input v-model="search" class="input input-sm" placeholder="Search groups" aria-label="Search groups" />
          <span class="small muted">{{ filteredGroups.length }} group(s)</span>
        </div>
        <div class="table-wrap"><table class="table"><thead><tr><th>Name</th><th>Description</th><th>Updated</th><th>Actions</th></tr></thead><tbody>
          <tr v-for="g in filteredGroups" :key="g.id" :class="{ selected: selectedId === g.id }">
            <td><button type="button" class="link-button strong" @click="selectGroup(g)">{{ g.name }}</button></td>
            <td class="small">{{ g.description || '—' }}</td>
            <td class="small">{{ formatDate(g.updated_at) }}</td>
            <td><div class="row gap-1"><button v-if="auth.can('user:write')" type="button" class="btn btn-sm" @click="openEdit(g)">Edit</button><button v-if="auth.can('user:write')" type="button" class="btn btn-sm btn-danger" @click="deleteGroup(g)">Delete</button></div></td>
          </tr>
          <tr v-if="filteredGroups.length === 0"><td colspan="4" class="table-empty">No groups yet</td></tr>
        </tbody></table></div>
      </div>
      <div class="card">
        <div class="card-header"><h2>{{ selectedGroup ? selectedGroup.name : 'Members' }}</h2><span class="small muted">{{ members.length }} member(s)</span></div>
        <div v-if="selectedGroup" class="card-body">
          <div class="row mb-2"><input v-model="memberSearch" class="input input-sm" placeholder="Search users" aria-label="Search users" /><button v-if="auth.can('user:write')" type="button" class="btn btn-sm btn-primary" @click="saveMembers">Save membership</button></div>
          <div v-if="membersLoading" class="small muted">Loading members…</div>
          <div v-else class="member-list">
            <label v-for="u in filteredUsers" :key="u.id" class="checkbox-row member-row">
              <input type="checkbox" :checked="members.includes(u.id)" :disabled="!auth.can('user:write')" @change="toggleMember(u.id)" />
              <span class="spacer"><span class="strong">{{ u.username }}</span> <span class="small muted">{{ u.display_name }}</span></span>
              <AppBadge :status="u.status" />
            </label>
            <div v-if="filteredUsers.length === 0" class="empty-state">No users match search</div>
          </div>
          <div class="small muted mt-2">Current: {{ memberNames().join(', ') || 'none' }}</div>
        </div>
        <div v-else class="card-body"><div class="empty-state">Select a group to manage members.</div></div>
      </div>
    </div>

    <AppModal :open="editOpen" :title="editing ? 'Edit group' : 'Create group'" size="sm" @close="editOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div class="stack-sm">
        <div class="form-field"><label for="g-name">Name</label><input id="g-name" v-model="form.name" class="input" maxlength="100" /></div>
        <div class="form-field"><label for="g-desc">Description</label><textarea id="g-desc" v-model="form.description" class="textarea" maxlength="500" /></div>
      </div>
      <template #footer><button type="button" class="btn" @click="editOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="saving" @click="saveGroup">{{ saving ? 'Saving…' : 'Save group' }}</button></template>
    </AppModal>
  </div>
</template>

<style scoped>
.member-list { max-height: 420px; overflow-y: auto; border: 1px solid var(--color-border); border-radius: 8px; padding: 6px; }
.member-row { padding: 5px 6px; border-bottom: 1px solid var(--color-border); }
</style>