<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { APIKey } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatDateTime, formatRelative } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const keys = ref<APIKey[]>([])
const loading = ref(true)
const error = ref('')
const createOpen = ref(false)
const form = ref({ name: '', scopesText: '', expires_at: '' })
const formError = ref('')
const creating = ref(false)
const secretOpen = ref(false)
const secretKey = ref('')
const secretName = ref('')

async function load() {
  loading.value = true; error.value = ''
  try { keys.value = (await api.get<{ items: APIKey[] }>('/api-keys')).items || [] } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
function openCreate() { form.value = { name: '', scopesText: '', expires_at: '' }; formError.value = ''; createOpen.value = true }
async function createKey() {
  formError.value = ''
  const scopes = form.value.scopesText.split(/[\s,]+/).map((s) => s.trim()).filter(Boolean)
  if (!form.value.name.trim() || scopes.length === 0) { formError.value = 'Name and at least one scope are required'; return }
  creating.value = true
  try {
    const body: any = { name: form.value.name.trim(), scopes }
    if (form.value.expires_at) body.expires_at = new Date(form.value.expires_at).toISOString()
    const result = await api.post<{ api_key: APIKey; key: string }>('/api-keys', body)
    createOpen.value = false
    secretKey.value = result.key; secretName.value = result.api_key.name; secretOpen.value = true
    await load()
  } catch (err) { formError.value = errorMessage(err) } finally { creating.value = false }
}
async function rotate(key: APIKey) {
  const ok = await ui.confirm({ title: 'Rotate API key', message: `Rotate API key “${key.name}”?`, resource: key.prefix, impact: 'The old key stops working immediately. The new key is shown once.', danger: true, confirmLabel: 'Rotate key' })
  if (!ok) return
  try {
    const result = await api.post<{ api_key: APIKey; key: string }>(`/api-keys/${key.id}/rotate`)
    secretKey.value = result.key; secretName.value = result.api_key.name; secretOpen.value = true
    await load()
  } catch (err) { ui.error('Rotate failed', errorMessage(err)) }
}
async function revoke(key: APIKey) {
  const ok = await ui.confirm({ title: 'Revoke API key', message: `Revoke API key “${key.name}”?`, resource: key.prefix, impact: 'The key stops authenticating immediately. Automation using it will fail with 401.', danger: true, confirmLabel: 'Revoke key' })
  if (!ok) return
  try { await api.delete(`/api-keys/${key.id}`); ui.success('API key revoked'); await load() } catch (err) { ui.error('Revoke failed', errorMessage(err)) }
}
function copyKey() { navigator.clipboard?.writeText(secretKey.value).then(() => ui.success('API key copied')).catch(() => ui.info('Copy unavailable')) }
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header"><div><h1>API keys</h1><div class="page-subtitle">Scoped Bearer keys for automation. Raw keys are shown once and stored only as prefix + keyed hash.</div></div><button v-if="auth.can('apikey:write')" type="button" class="btn btn-primary" @click="openCreate">New API key</button></div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <AppSkeleton v-if="loading && keys.length === 0" :rows="3" />
    <div v-else class="card"><div class="table-wrap"><table class="table"><thead><tr><th>Name</th><th>Prefix</th><th>Scopes</th><th>Expires</th><th>Last used</th><th>Status</th><th>Actions</th></tr></thead><tbody>
      <tr v-for="key in keys" :key="key.id">
        <td class="strong">{{ key.name }}</td><td class="mono">{{ key.prefix }}</td>
        <td><span v-for="s in key.scopes" :key="s" class="tag mono">{{ s }}</span></td>
        <td class="small">{{ formatDateTime(key.expires_at) }}</td><td class="small">{{ formatRelative(key.last_used_at) }}</td>
        <td><AppBadge :status="key.revoked_at ? 'revoked' : (key.expires_at && new Date(key.expires_at) <= new Date() ? 'expired' : 'active')" /></td>
        <td><div class="row gap-1"><button v-if="auth.can('apikey:write') && !key.revoked_at" type="button" class="btn btn-sm" @click="rotate(key)">Rotate</button><button v-if="auth.can('apikey:write') && !key.revoked_at" type="button" class="btn btn-sm btn-danger" @click="revoke(key)">Revoke</button></div></td>
      </tr>
      <tr v-if="keys.length === 0"><td colspan="7" class="table-empty">No API keys</td></tr>
    </tbody></table></div></div>

    <AppModal :open="createOpen" title="Create API key" size="md" @close="createOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div class="stack-sm">
        <div class="form-field"><label for="ak-name">Name</label><input id="ak-name" v-model="form.name" class="input" maxlength="100" /></div>
        <div class="form-field"><label for="ak-scopes">Scopes (whitespace/comma separated)</label><textarea id="ak-scopes" v-model="form.scopesText" class="textarea mono" rows="4" placeholder="subscription:read monitoring:read" /></div>
        <div class="form-field"><label for="ak-exp">Expires (optional)</label><input id="ak-exp" v-model="form.expires_at" type="datetime-local" class="input" /></div>
        <details><summary class="small muted">Available permissions (your current permissions)</summary><div class="row mt-2"><span v-for="p in auth.permissions" :key="p" class="tag mono">{{ p }}</span></div></details>
        <div class="alert-banner">An API key cannot exceed its owner's current permissions. Scope changes on the owner's role immediately shrink the key's effective authority.</div>
      </div>
      <template #footer><button type="button" class="btn" @click="createOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="creating" @click="createKey">{{ creating ? 'Creating…' : 'Create key' }}</button></template>
    </AppModal>

    <AppModal :open="secretOpen" title="API key created (shown once)" size="sm" @close="secretOpen = false">
      <div class="alert-banner warning mb-3">Store this key now. It is never retrievable again.</div>
      <dl class="kv-list"><dt>Name</dt><dd>{{ secretName }}</dd><dt>Key</dt><dd class="mono">{{ secretKey }}</dd></dl>
      <template #footer><button type="button" class="btn" @click="copyKey">Copy key</button><button type="button" class="btn btn-primary" @click="secretOpen = false; secretKey = ''">Done</button></template>
    </AppModal>
  </div>
</template>