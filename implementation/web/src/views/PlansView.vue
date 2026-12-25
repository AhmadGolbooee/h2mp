<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { AccessProfile, ClientUser, SubscriptionPlan } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatBytes, formatDate } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const plans = ref<SubscriptionPlan[]>([])
const profiles = ref<AccessProfile[]>([])
const users = ref<ClientUser[]>([])
const loading = ref(true)
const error = ref('')
const editOpen = ref(false)
const editing = ref<SubscriptionPlan | null>(null)
const allFormats = ['uri', 'clash', 'singbox', 'json', 'xray', 'singbox-full', 'mihomo']
const form = ref<any>({ name: '', description: '', access_profile_id: '', formats: [...allFormats], expires_in_days: null, quotas: [] })
const formError = ref('')
const saving = ref(false)
const applyPlan = ref<SubscriptionPlan | null>(null)
const applyUserId = ref('')
const applyBusy = ref(false)
const applyResult = ref<any>(null)

function profileName(id: string) { return profiles.value.find((p) => p.id === id)?.name || id.slice(0, 8) }
function openCreate() {
  editing.value = null; formError.value = ''
  form.value = { name: '', description: '', access_profile_id: profiles.value.find((p) => p.is_default)?.id || profiles.value[0]?.id || '', formats: [...allFormats], expires_in_days: null, quotas: [] }
  editOpen.value = true
}
function openEdit(plan: SubscriptionPlan) {
  editing.value = plan; formError.value = ''
  form.value = { name: plan.name, description: plan.description, access_profile_id: plan.access_profile_id, formats: [...plan.formats], expires_in_days: plan.expires_in_days ?? null, quotas: plan.quotas.map((q) => ({ ...q })) }
  editOpen.value = true
}
function addQuota() { form.value.quotas.push({ period: 'monthly', limit_bytes: 0, reset_anchor: new Date().toISOString().slice(0, 10) + 'T00:00:00Z', action: 'block_auth', enabled: true }) }
async function load() {
  loading.value = true; error.value = ''
  try {
    const [p, pr, us] = await Promise.all([
      api.get<{ items: SubscriptionPlan[] }>('/subscription-plans'),
      api.get<{ items: AccessProfile[] }>('/access-profiles'),
      api.get<{ items: ClientUser[] }>('/users', { query: { limit: 200 } }),
    ])
    plans.value = p.items || []; profiles.value = pr.items || []; users.value = us.items || []
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
async function savePlan() {
  formError.value = ''
  if (!form.value.name.trim() || !form.value.access_profile_id) { formError.value = 'Name and access profile are required'; return }
  if (form.value.formats.length === 0) { formError.value = 'Select at least one format'; return }
  saving.value = true
  try {
    const body = { ...form.value, expires_in_days: form.value.expires_in_days ? Number(form.value.expires_in_days) : null }
    if (editing.value) await api.patch(`/subscription-plans/${editing.value.id}`, body, { headers: { 'If-Match': `"${editing.value.version}"` } })
    else await api.post('/subscription-plans', body)
    editOpen.value = false; ui.success(editing.value ? 'Plan updated' : 'Plan created'); await load()
  } catch (err) { formError.value = errorMessage(err) } finally { saving.value = false }
}
async function duplicate(plan: SubscriptionPlan) {
  const ok = await ui.confirm({ title: 'Duplicate plan', message: `Create a copy of “${plan.name}”?`, resource: plan.name, impact: 'The copy is an independent plan; applying it does not affect existing users until explicitly applied.', confirmLabel: 'Duplicate' })
  if (!ok) return
  try { await api.post(`/subscription-plans/${plan.id}/duplicate`, { name: `${plan.name} copy` }); ui.success('Plan duplicated'); await load() } catch (err) { ui.error('Duplicate failed', errorMessage(err)) }
}
async function validate(plan: SubscriptionPlan) {
  try {
    const result = await api.post<any>(`/subscription-plans/${plan.id}/validate`)
    if (result.valid) ui.success('Plan is valid', `${result.formats.length} format(s), ${result.quotas} quota template(s)`)
    else ui.warning('Plan has validation errors', result.errors.join('; '))
  } catch (err) { ui.error('Validation failed', errorMessage(err)) }
}
async function remove(plan: SubscriptionPlan) {
  const ok = await ui.confirm({ title: 'Delete plan', message: `Delete “${plan.name}”?`, resource: plan.name, impact: 'Existing users/subscriptions are not changed; the template is removed.', danger: true, confirmLabel: 'Delete plan' })
  if (!ok) return
  try { await api.delete(`/subscription-plans/${plan.id}`); ui.success('Plan deleted'); await load() } catch (err) { ui.error('Delete failed', errorMessage(err)) }
}
function openApply(plan: SubscriptionPlan) { applyPlan.value = plan; applyUserId.value = ''; applyResult.value = null }
async function applyToUser() {
  if (!applyPlan.value || !applyUserId.value) return
  applyBusy.value = true; applyResult.value = null
  try {
    applyResult.value = await api.post<any>(`/subscription-plans/${applyPlan.value.id}/apply`, { user_id: applyUserId.value })
    ui.success('Plan applied', 'Access profile and quota templates applied; active subscription formats updated where applicable.')
    await load()
  } catch (err) { ui.error('Apply failed', errorMessage(err)) } finally { applyBusy.value = false }
}
const applyUserName = computed(() => users.value.find((u) => u.id === applyUserId.value)?.username || '')
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Subscription plans</h1><div class="page-subtitle">Reusable configuration templates for access profile, formats, expiry defaults and quotas. Not a billing system.</div></div>
      <div class="row"><router-link to="/subscriptions" class="btn">Subscriptions</router-link><button v-if="auth.can('subscription:write')" type="button" class="btn btn-primary" @click="openCreate">New plan</button></div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <AppSkeleton v-if="loading && plans.length === 0" :rows="4" />
    <div v-else class="grid grid-2">
      <div v-for="plan in plans" :key="plan.id" class="card">
        <div class="card-header"><h2>{{ plan.name }}</h2><AppBadge :status="`v${plan.version}`" /></div>
        <div class="card-body">
          <p class="small muted mb-2">{{ plan.description || 'No description' }}</p>
          <dl class="kv-list">
            <dt>Access profile</dt><dd>{{ profileName(plan.access_profile_id) }}</dd>
            <dt>Formats</dt><dd><span v-for="f in plan.formats" :key="f" class="tag">{{ f }}</span><span v-if="plan.formats.length === 0">—</span></dd>
            <dt>Expiry default</dt><dd>{{ plan.expires_in_days ? `${plan.expires_in_days} days` : 'None' }}</dd>
            <dt>Quota templates</dt><dd>{{ plan.quotas.length }}</dd>
            <dt>Updated</dt><dd>{{ formatDate(plan.updated_at) }}</dd>
          </dl>
          <div v-if="plan.quotas.length" class="mt-2">
            <div v-for="(q, i) in plan.quotas" :key="i" class="small muted">{{ q.period }} · {{ formatBytes(q.limit_bytes) }} · {{ q.action }}</div>
          </div>
        </div>
        <div class="card-body row">
          <button v-if="auth.can('subscription:write')" type="button" class="btn btn-sm" @click="openEdit(plan)">Edit</button>
          <button v-if="auth.can('subscription:read')" type="button" class="btn btn-sm" @click="validate(plan)">Validate</button>
          <button v-if="auth.can('subscription:write')" type="button" class="btn btn-sm" @click="duplicate(plan)">Duplicate</button>
          <button v-if="auth.can('subscription:write')" type="button" class="btn btn-sm btn-primary" @click="openApply(plan)">Apply to user</button>
          <button v-if="auth.can('subscription:write')" type="button" class="btn btn-sm btn-danger" @click="remove(plan)">Delete</button>
        </div>
      </div>
      <div v-if="plans.length === 0" class="card"><div class="empty-state"><div class="empty-title">No subscription plans</div><div>Create a reusable plan to apply access profile, formats, expiry defaults and quotas consistently.</div></div></div>
    </div>

    <AppModal :open="editOpen" :title="editing ? 'Edit subscription plan' : 'Create subscription plan'" size="lg" @close="editOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div class="form-grid">
        <div class="form-field"><label for="p-name">Name</label><input id="p-name" v-model="form.name" class="input" maxlength="100" /></div>
        <div class="form-field"><label for="p-profile">Access profile</label><select id="p-profile" v-model="form.access_profile_id" class="select"><option v-for="p in profiles" :key="p.id" :value="p.id">{{ p.name }}</option></select></div>
        <div class="form-field"><label for="p-exp">Default subscription expiry (days, optional)</label><input id="p-exp" v-model.number="form.expires_in_days" type="number" min="1" max="36500" class="input" /></div>
        <div class="form-field"><label>Formats</label><div class="row"><label v-for="f in allFormats" :key="f" class="checkbox-row"><input v-model="form.formats" type="checkbox" :value="f" />{{ f }}</label></div></div>
        <div class="form-field full"><label for="p-desc">Description</label><textarea id="p-desc" v-model="form.description" class="textarea" maxlength="500" /></div>
      </div>
      <div class="mt-3">
        <div class="row-between mb-2"><h3>Quota templates</h3><button type="button" class="btn btn-sm" @click="addQuota">Add quota</button></div>
        <div v-for="(q, idx) in form.quotas" :key="idx" class="card mb-2"><div class="card-body form-grid">
          <div class="form-field"><label>Period</label><select v-model="q.period" class="select"><option value="daily">Daily</option><option value="weekly">Weekly</option><option value="monthly">Monthly</option><option value="total">Total</option></select></div>
          <div class="form-field"><label>Limit bytes</label><input v-model.number="q.limit_bytes" type="number" min="0" class="input" /></div>
          <div class="form-field"><label>Action</label><select v-model="q.action" class="select"><option value="block_auth">Block auth</option><option value="disable">Disable</option><option value="notify_only">Notify only</option></select></div>
          <div class="form-field"><label>Reset anchor</label><input v-model="q.reset_anchor" class="input" /></div>
          <div class="form-field"><button type="button" class="btn btn-sm btn-danger" @click="form.quotas.splice(idx, 1)">Remove quota</button></div>
        </div></div>
        <div v-if="form.quotas.length === 0" class="small muted">Applying a plan with no quota templates will clear the user's user-scoped quotas. Plans define configuration templates only.</div>
      </div>
      <template #footer><button type="button" class="btn" @click="editOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="saving" @click="savePlan">{{ saving ? 'Saving…' : 'Save plan' }}</button></template>
    </AppModal>

    <AppModal :open="!!applyPlan" :title="`Apply plan${applyPlan ? ': ' + applyPlan.name : ''}`" size="md" @close="applyPlan = null">
      <div class="stack-sm">
        <div class="form-field"><label for="apply-user">User</label><select id="apply-user" v-model="applyUserId" class="select"><option value="">Select user…</option><option v-for="u in users" :key="u.id" :value="u.id">{{ u.username }} ({{ u.status }})</option></select></div>
        <div class="alert-banner warning">Applying this plan updates the user's access profile and replaces user quota definitions with the plan templates. An active subscription's formats are updated when the plan defines formats; independent expiry is only filled when absent. All changes are audited.</div>
        <div v-if="applyResult" class="alert-banner success">Applied to {{ applyUserName }}. Quotas replaced: {{ applyResult.quotas_replaced ? 'yes' : 'no' }}. Active subscription updated: {{ applyResult.subscription_updated ? 'yes' : 'no' }}.</div>
      </div>
      <template #footer><button type="button" class="btn" @click="applyPlan = null">Cancel</button><button type="button" class="btn btn-primary" :disabled="applyBusy || !applyUserId" @click="applyToUser">{{ applyBusy ? 'Applying…' : 'Apply plan' }}</button></template>
    </AppModal>
  </div>
</template>