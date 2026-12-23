<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { Backup, RestoreOperation, RestorePreview, RestoreResult } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatBytes, formatDateTime, formatRelative } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const tab = ref<'backups' | 'restores'>('backups')
const backups = ref<Backup[]>([])
const restores = ref<RestoreOperation[]>([])
const loading = ref(true)
const error = ref('')
const createOpen = ref(false)
const createForm = ref({ scope: 'control_plane', recovery_key: '' })
const createError = ref('')
const creating = ref(false)
const verifyOpen = ref(false)
const verifyTarget = ref<Backup | null>(null)
const verifyKey = ref('')
const verifyResult = ref<any>(null)
const verifyBusy = ref(false)
const previewOpen = ref(false)
const previewTarget = ref<Backup | null>(null)
const previewKey = ref('')
const preview = ref<RestorePreview | null>(null)
const previewBusy = ref(false)
const restoreOpen = ref(false)
const restoreTarget = ref<Backup | null>(null)
const restoreKey = ref('')
const restoreConfirm = ref('')
const restoreBusy = ref(false)
const restoreResult = ref<RestoreResult | null>(null)
const restoreError = ref('')
const stepUpPassword = ref('')
const stepUpCode = ref('')

const currentBackups = computed(() => backups.value.filter((b) => b.status !== 'deleted'))

async function load() {
  loading.value = true; error.value = ''
  try {
    const [b, r] = await Promise.all([
      api.get<{ items: Backup[] }>('/backups', { query: { limit: 100 } }),
      api.get<{ items: RestoreOperation[] }>('/restore-operations', { query: { limit: 100 } }),
    ])
    backups.value = b.items || []; restores.value = r.items || []
  } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
function openCreate() { createError.value = ''; createForm.value = { scope: 'control_plane', recovery_key: '' }; createOpen.value = true }
async function createBackup() {
  createError.value = ''
  if (createForm.value.recovery_key.length < 12) { createError.value = 'Recovery key must be at least 12 characters'; return }
  creating.value = true
  try {
    await api.post('/backups', createForm.value)
    createOpen.value = false; createForm.value.recovery_key = ''
    ui.success('Backup created', 'Encrypted archive created with the recovery key you supplied. The key was not stored.')
    await load()
  } catch (err) { createError.value = errorMessage(err) } finally { creating.value = false }
}
function openVerify(backup: Backup) { verifyTarget.value = backup; verifyKey.value = ''; verifyResult.value = null; verifyOpen.value = true }
async function verifyBackup() {
  if (!verifyTarget.value) return
  verifyBusy.value = true; verifyResult.value = null
  try { verifyResult.value = await api.post(`/backups/${verifyTarget.value.id}/verify`, { recovery_key: verifyKey.value }); await load() } catch (err) { ui.error('Verification failed', errorMessage(err)) } finally { verifyBusy.value = false }
}
function openPreview(backup: Backup) { previewTarget.value = backup; previewKey.value = ''; preview.value = null; previewOpen.value = true }
async function previewRestore() {
  if (!previewTarget.value) return
  previewBusy.value = true; preview.value = null
  try { preview.value = await api.post<RestorePreview>(`/backups/${previewTarget.value.id}/restore/preview`, { recovery_key: previewKey.value }) } catch (err) { ui.error('Preview failed', errorMessage(err)) } finally { previewBusy.value = false }
}
function openRestore(backup: Backup) {
  restoreTarget.value = backup; restoreKey.value = ''; restoreConfirm.value = ''; restoreResult.value = null; restoreError.value = ''; stepUpPassword.value = ''; stepUpCode.value = ''; restoreOpen.value = true
}
async function executeRestore() {
  if (!restoreTarget.value) return
  restoreError.value = ''
  if (restoreConfirm.value.trim() !== `RESTORE ${restoreTarget.value.id}`) { restoreError.value = `Type RESTORE ${restoreTarget.value.id} to confirm`; return }
  if (!stepUpPassword.value) { restoreError.value = 'Enter your current password to confirm identity for this sensitive action'; return }
  restoreBusy.value = true
  try {
    await api.post('/auth/step-up', { current_password: stepUpPassword.value, code: stepUpCode.value })
    restoreResult.value = await api.post<RestoreResult>(`/backups/${restoreTarget.value.id}/restore`, { recovery_key: restoreKey.value, confirmation: restoreConfirm.value.trim() })
    stepUpPassword.value = ''; stepUpCode.value = ''
    ui.success('Restore completed in isolated workspace', 'The live database was not overwritten.')
    await load()
  } catch (err) { restoreError.value = errorMessage(err) } finally { restoreBusy.value = false }
}
async function deleteBackup(backup: Backup) {
  const ok = await ui.confirm({ title: 'Delete backup', message: `Delete backup ${backup.id.slice(0, 8)}?`, resource: backup.id, impact: 'The encrypted archive is removed and metadata marked deleted. This action is audited.', danger: true, confirmLabel: 'Delete backup' })
  if (!ok) return
  try { await api.delete(`/backups/${backup.id}`); ui.success('Backup deleted'); await load() } catch (err) { ui.error('Delete failed', errorMessage(err)) }
}
function copyKeyWarning() { ui.info('Recovery key custody', 'HMP does not store your recovery key. Store it separately from the backup archive; losing it makes manual backups unrecoverable.') }
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Backups & restore</h1><div class="page-subtitle">Encrypted control-plane SQLite backups with verify and isolated restore verification. PostgreSQL/live cutover DR remains M11/M12.</div></div>
      <div class="row"><router-link to="/settings" class="btn">Backup settings</router-link><button v-if="auth.can('backup:create')" type="button" class="btn btn-primary" @click="openCreate">Create backup</button></div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <div class="tabs"><button type="button" class="tab" :class="{ active: tab === 'backups' }" @click="tab = 'backups'">Backups</button><button type="button" class="tab" :class="{ active: tab === 'restores' }" @click="tab = 'restores'">Restore history</button></div>
    <AppSkeleton v-if="loading && backups.length === 0" :rows="4" />
    <div v-else-if="tab === 'backups'" class="card">
      <div class="table-wrap"><table class="table"><thead><tr><th>ID</th><th>Scope</th><th>Status</th><th>Size</th><th>Schema</th><th>Created</th><th>Expires</th><th>Verified</th><th>Actions</th></tr></thead><tbody>
        <tr v-for="b in currentBackups" :key="b.id">
          <td class="mono small">{{ b.id.slice(0, 8) }}</td>
          <td>{{ b.scope }}</td>
          <td><AppBadge :status="b.status" /></td>
          <td>{{ formatBytes(b.size_bytes) }}</td>
          <td>{{ b.schema_version }}</td>
          <td class="small">{{ formatDateTime(b.created_at) }}</td>
          <td class="small">{{ formatDateTime(b.expires_at) }}</td>
          <td class="small">{{ b.verified_at ? formatRelative(b.verified_at) : '—' }}</td>
          <td><div class="row gap-1">
            <button v-if="auth.can('backup:read')" type="button" class="btn btn-sm" @click="openVerify(b)">Verify</button>
            <button v-if="auth.can('backup:restore')" type="button" class="btn btn-sm" @click="openPreview(b)">Restore preview</button>
            <button v-if="auth.can('backup:restore')" type="button" class="btn btn-sm btn-primary" @click="openRestore(b)">Restore</button>
            <button v-if="auth.can('backup:delete')" type="button" class="btn btn-sm btn-danger" @click="deleteBackup(b)">Delete</button>
          </div></td>
        </tr>
        <tr v-if="currentBackups.length === 0"><td colspan="9" class="table-empty">No backups yet</td></tr>
      </tbody></table></div>
      <div class="card-body small muted">Manual backups use Argon2id + AES-256-GCM with an operator recovery key that is never stored or logged. Scheduled backups use a master-key-derived archive key and require the same master key for restore. Archives are server-controlled files under the configured backup directory.</div>
    </div>
    <div v-else class="card"><div class="table-wrap"><table class="table"><thead><tr><th>Restore ID</th><th>Backup</th><th>Status</th><th>Result</th><th>Started</th><th>Completed</th></tr></thead><tbody>
      <tr v-for="r in restores" :key="r.id"><td class="mono small">{{ r.id.slice(0, 8) }}</td><td class="mono small">{{ r.backup_id.slice(0, 8) }}</td><td><AppBadge :status="r.status" /></td><td class="small">{{ r.result?.note || r.result?.error || '—' }}<span v-if="r.result?.workspace_file"> · {{ r.result.workspace_file }}</span></td><td class="small">{{ formatDateTime(r.started_at) }}</td><td class="small">{{ formatDateTime(r.completed_at) }}</td></tr>
      <tr v-if="restores.length === 0"><td colspan="6" class="table-empty">No restore operations</td></tr>
    </tbody></table></div></div>

    <AppModal :open="createOpen" title="Create encrypted backup" size="md" @close="createOpen = false">
      <div v-if="createError" class="alert-banner danger mb-3">{{ createError }}</div>
      <div class="stack-sm">
        <div class="form-field"><label for="bk-scope">Scope</label><select id="bk-scope" v-model="createForm.scope" class="select"><option value="control_plane">Control plane (SQLite standalone)</option></select><span class="form-help">Node/Agent and PostgreSQL backups are deferred to M11/M12.</span></div>
        <div class="form-field"><label for="bk-key">Recovery key (12–1024 characters)</label><input id="bk-key" v-model="createForm.recovery_key" type="password" class="input" autocomplete="new-password" /><span class="form-help">Write-only. The key is not stored, logged or returned. Store it separately from the backup archive.</span></div>
        <button type="button" class="link-button small" @click="copyKeyWarning">Recovery-key custody guidance</button>
      </div>
      <template #footer><button type="button" class="btn" @click="createOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="creating" @click="createBackup">{{ creating ? 'Creating…' : 'Create backup' }}</button></template>
    </AppModal>

    <AppModal :open="verifyOpen" title="Verify backup" size="md" @close="verifyOpen = false">
      <div class="stack-sm">
        <p class="small muted">Structural verification checks archive manifest/hash without a key. Providing the recovery key additionally decrypts the archive, verifies plaintext SHA-256 and runs SQLite integrity/schema verification.</p>
        <div class="form-field"><label for="vb-key">Recovery key (required for manual backups to fully verify)</label><input id="vb-key" v-model="verifyKey" type="password" class="input" autocomplete="new-password" /></div>
        <button type="button" class="btn" :disabled="verifyBusy" @click="verifyBackup">{{ verifyBusy ? 'Verifying…' : 'Verify backup' }}</button>
        <div v-if="verifyResult" class="card"><div class="card-body"><dl class="kv-list">
          <dt>Verified</dt><dd><AppBadge :tone="verifyResult.verified ? 'success' : 'danger'" :label="verifyResult.verified ? 'Verified' : 'Not verified'" /></dd>
          <dt>Archive checksum</dt><dd>{{ verifyResult.archive_hash_ok ? 'OK' : 'Mismatch' }}</dd>
          <dt>Decrypted</dt><dd>{{ verifyResult.decrypted ? 'Yes' : 'No' }}</dd>
          <dt>SQLite integrity</dt><dd>{{ verifyResult.integrity_ok ? 'OK' : 'Not checked/failed' }}</dd>
          <dt>Key mode</dt><dd>{{ verifyResult.key_mode }}</dd>
          <dt>Message</dt><dd>{{ verifyResult.message }}</dd>
        </dl></div></div>
      </div>
      <template #footer><button type="button" class="btn" @click="verifyOpen = false">Close</button></template>
    </AppModal>

    <AppModal :open="previewOpen" title="Restore preview" size="md" @close="previewOpen = false">
      <div class="stack-sm">
        <div class="form-field"><label for="pr-key">Recovery key (required for manual backup key verification)</label><input id="pr-key" v-model="previewKey" type="password" class="input" autocomplete="new-password" /></div>
        <button type="button" class="btn" :disabled="previewBusy" @click="previewRestore">{{ previewBusy ? 'Checking…' : 'Preview restore impact' }}</button>
        <div v-if="preview" class="stack-sm">
          <div class="alert-banner warning">{{ preview.impact }}</div>
          <dl class="kv-list">
            <dt>Compatible schema</dt><dd>{{ preview.compatible ? 'Yes' : 'No' }}</dd>
            <dt>Backup / current schema</dt><dd>{{ preview.schema_version }} / {{ preview.current_schema_version }}</dd>
            <dt>Archive checksum</dt><dd>{{ preview.archive_hash_ok ? 'OK' : 'Mismatch' }}</dd>
            <dt>Recovery key required</dt><dd>{{ preview.requires_recovery_key ? 'Yes' : 'No (automated master-key backup)' }}</dd>
            <dt>Key verified</dt><dd>{{ preview.key_verified ? 'Yes' : 'No' }}</dd>
            <dt>Archive size</dt><dd>{{ formatBytes(preview.size_bytes) }}</dd>
          </dl>
        </div>
      </div>
      <template #footer><button type="button" class="btn" @click="previewOpen = false">Close</button></template>
    </AppModal>

    <AppModal :open="restoreOpen" title="Restore backup into isolated workspace" size="md" @close="restoreOpen = false">
      <div v-if="restoreError" class="alert-banner danger mb-3">{{ restoreError }}</div>
      <div class="stack-sm">
        <div class="alert-banner warning"><strong>Destructive impact:</strong> the backup is decrypted and restored to a server-managed isolated workspace with SQLite integrity/schema verification. The live database is not overwritten in-process; live cutover/restart is an operator/M11 DR procedure.</div>
        <div class="form-field"><label for="rs-key">Recovery key (if required)</label><input id="rs-key" v-model="restoreKey" type="password" class="input" autocomplete="new-password" /></div>
        <div class="form-field"><label for="rs-confirm">Type <span class="mono">RESTORE {{ restoreTarget?.id }}</span></label><input id="rs-confirm" v-model="restoreConfirm" class="input mono" autocomplete="off" /></div>
        <div class="form-field"><label for="rs-stepup">Confirm current password (step-up re-authentication)</label><input id="rs-stepup" v-model="stepUpPassword" type="password" class="input" autocomplete="current-password" /></div>
        <div v-if="auth.me?.totp_enabled" class="form-field"><label for="rs-stepup-code">TOTP code</label><input id="rs-stepup-code" v-model="stepUpCode" class="input mono" inputmode="numeric" autocomplete="one-time-code" /></div>
        <button type="button" class="btn btn-danger" :disabled="restoreBusy" @click="executeRestore">{{ restoreBusy ? 'Restoring…' : 'Execute restore' }}</button>
        <div v-if="restoreResult" class="alert-banner success">Restore {{ restoreResult.status }} · schema {{ restoreResult.schema_version }} · integrity {{ restoreResult.integrity_ok ? 'OK' : 'failed' }} · workspace {{ restoreResult.workspace_file || '—' }}. {{ restoreResult.note }}</div>
      </div>
      <template #footer><button type="button" class="btn" @click="restoreOpen = false">Close</button></template>
    </AppModal>
  </div>
</template>