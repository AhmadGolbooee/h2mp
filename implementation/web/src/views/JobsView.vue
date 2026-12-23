<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, errorMessage } from '@/api/client'
import type { ScheduledJob } from '@/api/types'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { useAuthStore } from '@/stores/auth'
import { useUiStore } from '@/stores/ui'
import { formatDateTime, formatRelative } from '@/utils/format'

const auth = useAuthStore()
const ui = useUiStore()
const jobs = ref<ScheduledJob[]>([])
const loading = ref(true)
const error = ref('')
const modalOpen = ref(false)
const editing = ref<ScheduledJob | null>(null)
const form = ref<any>({ name: '', kind: 'alert_eval', schedule_cron: '*/5 * * * *', timezone: 'UTC', enabled: true, payload: '{}' })
const formError = ref('')
const saving = ref(false)

async function load() {
  loading.value = true; error.value = ''
  try { jobs.value = (await api.get<{ items: ScheduledJob[] }>('/scheduled-jobs')).items || [] } catch (err) { error.value = errorMessage(err) } finally { loading.value = false }
}
function openCreate() {
  editing.value = null; formError.value = ''
  form.value = { name: '', kind: 'alert_eval', schedule_cron: '*/5 * * * *', timezone: 'UTC', enabled: true, payload: '{}' }
  modalOpen.value = true
}
function openEdit(job: ScheduledJob) {
  editing.value = job; formError.value = ''
  form.value = { name: job.name, kind: job.kind, schedule_cron: job.schedule_cron, timezone: job.timezone, enabled: job.enabled, payload: JSON.stringify(job.payload || {}, null, 2) }
  modalOpen.value = true
}
async function saveJob() {
  formError.value = ''
  let payload: any
  try { payload = JSON.parse(form.value.payload || '{}') } catch { formError.value = 'Payload must be valid JSON'; return }
  if (!form.value.name.trim() || !form.value.schedule_cron.trim()) { formError.value = 'Name and cron schedule are required'; return }
  saving.value = true
  try {
    const body = { ...form.value, payload }
    if (editing.value) await api.patch(`/scheduled-jobs/${editing.value.id}`, body, { headers: { 'If-Match': `"${editing.value.version}"` } })
    else await api.post('/scheduled-jobs', body)
    modalOpen.value = false; ui.success(editing.value ? 'Scheduled job updated' : 'Scheduled job created'); await load()
  } catch (err) { formError.value = errorMessage(err) } finally { saving.value = false }
}
async function toggle(job: ScheduledJob) {
  try {
    await api.patch(`/scheduled-jobs/${job.id}`, { ...job, enabled: !job.enabled, payload: job.payload }, { headers: { 'If-Match': `"${job.version}"` } })
    ui.success(job.enabled ? 'Job disabled' : 'Job enabled'); await load()
  } catch (err) { ui.error('Unable to update job', errorMessage(err)) }
}
async function runNow(job: ScheduledJob, dryRun = false) {
  const ok = dryRun || await ui.confirm({ title: 'Run scheduled job now', message: `Run “${job.name}” (${job.kind}) now?`, resource: job.name, impact: 'The job executes bounded work immediately and records last status/next run. Maintenance kinds use existing approved services only.', confirmLabel: 'Run now' })
  if (!ok) return
  try {
    await api.post(`/scheduled-jobs/${job.id}/run`, {}, { query: dryRun ? { dry_run: 'true' } : {} })
    ui.success(dryRun ? 'Next occurrence calculated' : 'Job executed'); await load()
  } catch (err) { ui.error('Run failed', errorMessage(err)) }
}
async function remove(job: ScheduledJob) {
  const ok = await ui.confirm({ title: 'Delete scheduled job', message: `Delete “${job.name}”?`, resource: job.name, impact: 'Stops future runs; existing audit/operation records remain. No arbitrary code jobs exist.', danger: true, confirmLabel: 'Delete job' })
  if (!ok) return
  try { await api.delete(`/scheduled-jobs/${job.id}`); ui.success('Job deleted'); await load() } catch (err) { ui.error('Delete failed', errorMessage(err)) }
}
onMounted(load)
</script>

<template>
  <div>
    <div class="page-header">
      <div><h1>Scheduled jobs</h1><div class="page-subtitle">Bounded, timezone-safe maintenance schedules using the existing DB-backed job/lease model. Allowlisted kinds only; no arbitrary commands.</div></div>
      <div class="row"><router-link to="/operations" class="btn">Operations</router-link><button v-if="auth.can('job:write')" type="button" class="btn btn-primary" @click="openCreate">New job</button></div>
    </div>
    <div v-if="error" class="alert-banner danger mb-3">{{ error }}</div>
    <AppSkeleton v-if="loading && jobs.length === 0" :rows="4" />
    <div v-else class="card">
      <div class="table-wrap"><table class="table"><thead><tr><th>Name</th><th>Kind</th><th>Schedule</th><th>Next run</th><th>Last run</th><th>Lease</th><th>Enabled</th><th>Actions</th></tr></thead><tbody>
        <tr v-for="job in jobs" :key="job.id">
          <td class="strong">{{ job.name }}</td>
          <td><span class="mono small">{{ job.kind }}</span></td>
          <td class="small"><span class="mono">{{ job.schedule_cron }}</span> · {{ job.timezone }}</td>
          <td class="small">{{ formatDateTime(job.next_run_at) }}</td>
          <td class="small">{{ job.last_run_at ? formatRelative(job.last_run_at) : 'never' }} <AppBadge v-if="job.last_status" :status="job.last_status" /></td>
          <td class="small">{{ job.lease_owner ? `${job.lease_owner} until ${formatDateTime(job.lease_expires_at)}` : '—' }}</td>
          <td><AppBadge :tone="job.enabled ? 'success' : 'neutral'" :label="job.enabled ? 'Enabled' : 'Disabled'" /></td>
          <td><div class="row gap-1">
            <button v-if="auth.can('job:write')" type="button" class="btn btn-sm" @click="openEdit(job)">Edit</button>
            <button v-if="auth.can('job:write')" type="button" class="btn btn-sm" @click="toggle(job)">{{ job.enabled ? 'Disable' : 'Enable' }}</button>
            <button v-if="auth.can('job:write')" type="button" class="btn btn-sm" @click="runNow(job, true)">Dry-run</button>
            <button v-if="auth.can('job:write')" type="button" class="btn btn-sm btn-primary" @click="runNow(job)">Run now</button>
            <button v-if="auth.can('job:write')" type="button" class="btn btn-sm btn-danger" @click="remove(job)">Delete</button>
          </div></td>
        </tr>
        <tr v-if="jobs.length === 0"><td colspan="8" class="table-empty">No scheduled jobs. Server startup seeds safe defaults for active tenants.</td></tr>
      </tbody></table></div>
    </div>

    <AppModal :open="modalOpen" :title="editing ? 'Edit scheduled job' : 'Create scheduled job'" size="md" @close="modalOpen = false">
      <div v-if="formError" class="alert-banner danger mb-3">{{ formError }}</div>
      <div class="form-grid">
        <div class="form-field"><label for="job-name">Name</label><input id="job-name" v-model="form.name" class="input" maxlength="100" /></div>
        <div class="form-field"><label for="job-kind">Kind</label><select id="job-kind" v-model="form.kind" class="select"><option value="alert_eval">Alert evaluation</option><option value="quota_sweep">Quota sweep</option><option value="expiry_sweep">Expiry sweep</option><option value="health_check">Health check / metrics collection</option><option value="backup">Automated backup</option><option value="cert_renew">Certificate renewal due</option><option value="retention">Retention cleanup</option></select></div>
        <div class="form-field"><label for="job-cron">Cron (5-field)</label><input id="job-cron" v-model="form.schedule_cron" class="input mono" placeholder="*/5 * * * *" /></div>
        <div class="form-field"><label for="job-tz">Timezone</label><input id="job-tz" v-model="form.timezone" class="input" placeholder="UTC" /></div>
        <div class="form-field"><label class="checkbox-row"><input v-model="form.enabled" type="checkbox" /> Enabled</label></div>
        <div class="form-field full"><label for="job-payload">Payload JSON</label><textarea id="job-payload" v-model="form.payload" class="textarea mono" rows="4" /></div>
        <div class="form-field full"><div class="alert-banner">Supported kinds execute existing approved services only: alert evaluator, accounting sweep, local metrics collection, automated encrypted backup, and retention cleanup. No arbitrary code, shell or URLs.</div></div>
      </div>
      <template #footer><button type="button" class="btn" @click="modalOpen = false">Cancel</button><button type="button" class="btn btn-primary" :disabled="saving" @click="saveJob">{{ saving ? 'Saving…' : 'Save job' }}</button></template>
    </AppModal>
  </div>
</template>