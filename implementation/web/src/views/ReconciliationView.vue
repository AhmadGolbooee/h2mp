<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { AccountingGap, ReconciliationView } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatDateTime, formatRelative } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const data = ref<ReconciliationView | null>(null)
const loading = ref(true)
const error = ref('')
const resolveOpen = ref(false)
const target = ref<AccountingGap | null>(null)
const resolution = ref('')
const evidence = ref('')
const resolving = ref(false)
const resolveError = ref('')

async function load() {
  loading.value = true; error.value = ''
  try { data.value = await api.get<ReconciliationView>('/accounting/reconciliation', { query: { limit: 200 } }) } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
function openResolve(gap: AccountingGap) { target.value = gap; resolution.value = ''; evidence.value = ''; resolveError.value = ''; resolveOpen.value = true }
async function resolveGap() {
  if (!target.value) return
  resolveError.value = ''
  if (!resolution.value.trim()) { resolveError.value = 'Resolution description is required'; return }
  if (!/^[0-9a-fA-F]{64}$/.test(evidence.value.trim())) { resolveError.value = 'Evidence must be a 64-character SHA-256 hex digest'; return }
  const ok = await ui.confirm({ title: 'Resolve accounting gap', message: `Mark gap ${target.value.id.slice(0, 8)} as reconciled with evidence?`, resource: target.value.id, impact: 'Closes the gap using immutable evidence; no usage bytes are modified, zeroed or fabricated. This action is audited and cannot be undone.', danger: true, confirmLabel: 'Resolve gap' })
  if (!ok) return
  resolving.value = true
  try {
    await api.post(`/accounting/gaps/${target.value.id}/resolve`, { resolution: resolution.value.trim(), evidence_sha256: evidence.value.trim() })
    resolveOpen.value = false; ui.success('Gap reconciled'); await load()
  } catch (err) { resolveError.value = errorMessage(err) } finally { resolving.value = false }
}
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Accounting reconciliation</h1><div class="page-subtitle">Accounting gaps, offline conflicts and Agent checkpoints. Missing bytes are never shown as zero and there is no arbitrary usage-edit endpoint.</div></div>
      <button type="button" class="btn" :disabled="loading" @click="load">Refresh</button>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <AppSkeleton v-if="loading && !data" :rows="5" />
    <template v-else-if="data">
      <div class="grid grid-4 mb-4">
        <div class="card kpi-card"><div class="kpi-label">Open gaps</div><div class="kpi-value">{{ data.open_gaps }}</div><div class="kpi-meta">Fail closed for affected users/instances</div></div>
        <div class="card kpi-card"><div class="kpi-label">Reconciled gaps</div><div class="kpi-value">{{ data.reconciled_gaps }}</div><div class="kpi-meta">Evidence-based closure</div></div>
        <div class="card kpi-card"><div class="kpi-label">Offline conflicts</div><div class="kpi-value">{{ data.conflicts.length }}</div><div class="kpi-meta">Local maximum wins until reconciled</div></div>
        <div class="card kpi-card"><div class="kpi-label">Agent checkpoints</div><div class="kpi-value">{{ data.checkpoints.length }}</div><div class="kpi-meta">Highest accepted sequence per Agent</div></div>
      </div>
      <div class="alert-banner mb-4">{{ data.note }}</div>

      <div class="card mb-4">
        <div class="card-header"><h2>Accounting gaps</h2><span class="small muted">{{ data.gaps.length }} record(s)</span></div>
        <div class="table-wrap"><table class="table"><thead><tr><th>Kind</th><th>Attribution</th><th>Detail</th><th>Window</th><th>Status</th><th>Created</th><th>Resolution</th><th>Actions</th></tr></thead><tbody>
          <tr v-for="gap in data.gaps" :key="gap.id">
            <td>{{ gap.kind }}</td>
            <td class="small"><span v-if="gap.user_id">user <router-link :to="`/users/${gap.user_id}`" class="mono">{{ gap.user_id.slice(0, 8) }}</router-link></span><span v-if="gap.instance_id"> · instance <span class="mono">{{ gap.instance_id.slice(0, 8) }}</span></span><span v-if="!gap.user_id && !gap.instance_id">tenant-wide</span></td>
            <td class="small">{{ gap.detail || '—' }}</td>
            <td class="small">{{ formatDateTime(gap.start_at) }} — {{ formatDateTime(gap.end_at) }}</td>
            <td><AppBadge :status="gap.status" :tone="gap.status === 'open' ? 'danger' : 'success'" /></td>
            <td class="small">{{ formatRelative(gap.created_at) }}</td>
            <td class="small">{{ gap.resolution || '—' }}<span v-if="gap.evidence_sha256" class="mono"> · {{ gap.evidence_sha256.slice(0, 12) }}…</span></td>
            <td><button v-if="gap.status === 'open' && auth.can('quota:write')" type="button" class="btn btn-sm btn-primary" @click="openResolve(gap)">Reconcile with evidence</button></td>
          </tr>
          <tr v-if="data.gaps.length === 0"><td colspan="8" class="table-empty">No accounting gaps</td></tr>
        </tbody></table></div>
      </div>

      <div class="grid grid-2">
        <div class="card"><div class="card-header"><h2>Offline conflicts</h2></div><div class="table-wrap"><table class="table"><thead><tr><th>User</th><th>Snapshot bytes</th><th>Local bytes</th><th>Recorded</th></tr></thead><tbody>
          <tr v-for="c in data.conflicts" :key="c.id"><td class="mono small">{{ String(c.user_id || '').slice(0, 8) }}</td><td>{{ c.snapshot_bytes }}</td><td>{{ c.local_bytes }}</td><td class="small">{{ formatDateTime(c.recorded_at) }}</td></tr>
          <tr v-if="data.conflicts.length === 0"><td colspan="4" class="table-empty">No offline conflicts</td></tr>
        </tbody></table></div></div>
        <div class="card"><div class="card-header"><h2>Agent checkpoints</h2></div><div class="table-wrap"><table class="table"><thead><tr><th>Agent</th><th>Highest sequence</th><th>Last received</th></tr></thead><tbody>
          <tr v-for="cp in data.checkpoints" :key="cp.agent_id"><td class="mono small">{{ String(cp.agent_id || '').slice(0, 8) }}</td><td>{{ cp.highest_sequence }}</td><td class="small">{{ formatDateTime(cp.last_received_at) }}</td></tr>
          <tr v-if="data.checkpoints.length === 0"><td colspan="3" class="table-empty">No checkpoints</td></tr>
        </tbody></table></div></div>
      </div>
    </template>

    <AppModal :open="resolveOpen" title="Reconcile accounting gap with evidence" size="md" @close="resolveOpen = false">
      <div v-if="resolveError" class="alert-banner danger mb-3">{{ resolveError }}</div>
      <div v-if="target" class="stack-sm">
        <dl class="kv-list"><dt>Gap</dt><dd class="mono">{{ target.id }}</dd><dt>Kind</dt><dd>{{ target.kind }}</dd><dt>Detail</dt><dd>{{ target.detail || '—' }}</dd></dl>
        <div class="form-field"><label for="res-text">Resolution description</label><textarea id="res-text" v-model="resolution" class="textarea" maxlength="1024" placeholder="Explain the evidence and reconciliation decision" /></div>
        <div class="form-field"><label for="res-hash">Evidence SHA-256 (64 hex characters)</label><input id="res-hash" v-model="evidence" class="input mono" maxlength="64" placeholder="0123…cdef" /></div>
        <div class="alert-banner warning">This does not edit or fabricate usage bytes. It closes the gap by evidence reference and appends an immutable audit event.</div>
      </div>
      <template #footer><button type="button" class="btn" @click="resolveOpen = false">Cancel</button><button type="button" class="btn btn-danger" :disabled="resolving" @click="resolveGap">{{ resolving ? 'Resolving…' : 'Reconcile gap' }}</button></template>
    </AppModal>
  </div>
</template>