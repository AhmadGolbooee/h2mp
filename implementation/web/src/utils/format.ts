export function formatBytes(value: number | null | undefined): string {
  if (value === null || value === undefined || Number.isNaN(value)) return '—'
  const negative = value < 0
  let n = Math.abs(value)
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB']
  let idx = 0
  while (n >= 1024 && idx < units.length - 1) {
    n /= 1024
    idx++
  }
  const text = idx === 0 ? `${Math.round(n)} ${units[idx]}` : `${n.toFixed(n >= 100 ? 0 : n >= 10 ? 1 : 2)} ${units[idx]}`
  return negative ? `-${text}` : text
}

export function formatRate(value: number | null | undefined): string {
  if (value === null || value === undefined || Number.isNaN(value)) return '—'
  return `${formatBytes(value)}/s`
}

export function formatDateTime(value?: string | null): string {
  if (!value) return '—'
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return value
  return d.toLocaleString(undefined, { year: 'numeric', month: 'short', day: '2-digit', hour: '2-digit', minute: '2-digit' })
}

export function formatDate(value?: string | null): string {
  if (!value) return '—'
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return value
  return d.toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: '2-digit' })
}

export function formatRelative(value?: string | null): string {
  if (!value) return 'never'
  const d = new Date(value).getTime()
  if (Number.isNaN(d)) return value
  const diff = Date.now() - d
  const abs = Math.abs(diff)
  if (abs < 60_000) return diff >= 0 ? 'just now' : 'in <1m'
  if (abs < 3_600_000) return diff >= 0 ? `${Math.floor(abs / 60_000)}m ago` : `in ${Math.floor(abs / 60_000)}m`
  if (abs < 86_400_000) return diff >= 0 ? `${Math.floor(abs / 3_600_000)}h ago` : `in ${Math.floor(abs / 3_600_000)}h`
  return diff >= 0 ? `${Math.floor(abs / 86_400_000)}d ago` : `in ${Math.floor(abs / 86_400_000)}d`
}

export function formatNumber(value: number | null | undefined, digits = 1): string {
  if (value === null || value === undefined || Number.isNaN(value)) return '—'
  return value.toLocaleString(undefined, { maximumFractionDigits: digits, minimumFractionDigits: 0 })
}

export function formatPercent(value: number | null | undefined, digits = 1): string {
  if (value === null || value === undefined || Number.isNaN(value)) return '—'
  return `${value.toFixed(digits)}%`
}

export function statusTone(status?: string | null): 'success' | 'warning' | 'danger' | 'info' | 'neutral' {
  const s = (status || '').toLowerCase()
  if (['active', 'running', 'online', 'succeeded', 'verified', 'completed', 'ok', 'valid', 'resolved', 'acknowledged'].includes(s)) return 'success'
  if (['warning', 'expiring', 'degraded', 'pending', 'firing', 'silenced', 'planned', 'validating', 'paused'].includes(s)) return 'warning'
  if (['failed', 'error', 'critical', 'disabled', 'revoked', 'deleted', 'expired', 'quota_exceeded', 'offline', 'stopped', 'cancelled', 'decommissioned', 'reconciled'].includes(s)) return 'danger'
  if (['queued', 'leased', 'dispatched', 'info'].includes(s)) return 'info'
  return 'neutral'
}

export function titleCase(value?: string | null): string {
  if (!value) return '—'
  return value.replace(/[._-]+/g, ' ').replace(/\b\w/g, (c) => c.toUpperCase())
}
