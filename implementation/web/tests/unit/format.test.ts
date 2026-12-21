import { describe, expect, it } from 'vitest'
import { formatBytes, formatDate, formatDateTime, formatNumber, formatPercent, formatRate, formatRelative, statusTone, titleCase } from '@/utils/format'

describe('format utilities', () => {
  it('formats bytes and rates with null handling', () => {
    expect(formatBytes(0)).toBe('0 B')
    expect(formatBytes(1024)).toBe('1.00 KiB')
    expect(formatBytes(10 * 1024 * 1024)).toBe('10.0 MiB')
    expect(formatBytes(-2048)).toBe('-2.00 KiB')
    expect(formatBytes(null)).toBe('—')
    expect(formatBytes(undefined)).toBe('—')
    expect(formatBytes(Number.NaN)).toBe('—')
    expect(formatRate(1536)).toBe('1.50 KiB/s')
    expect(formatRate(null)).toBe('—')
  })

  it('formats numbers and percentages', () => {
    expect(formatNumber(1234.567, 2)).toBe('1,234.57')
    expect(formatNumber(null)).toBe('—')
    expect(formatPercent(12.345)).toBe('12.3%')
    expect(formatPercent(undefined)).toBe('—')
  })

  it('formats dates and relative times', () => {
    expect(formatDateTime('2026-12-21T12:00:00Z')).not.toBe('—')
    expect(formatDateTime('not-a-date')).toBe('not-a-date')
    expect(formatDateTime(null)).toBe('—')
    expect(formatDate('2026-12-21T12:00:00Z')).not.toBe('—')
    expect(formatDate('')).toBe('—')
    expect(formatRelative(null)).toBe('never')
    expect(formatRelative(new Date(Date.now() - 5_000).toISOString())).toBe('just now')
    expect(formatRelative(new Date(Date.now() - 120_000).toISOString())).toBe('2m ago')
  })

  it('maps statuses to tones and title cases keys', () => {
    expect(statusTone('active')).toBe('success')
    expect(statusTone('succeeded')).toBe('success')
    expect(statusTone('firing')).toBe('warning')
    expect(statusTone('failed')).toBe('danger')
    expect(statusTone('queued')).toBe('info')
    expect(statusTone('something-else')).toBe('neutral')
    expect(statusTone(null)).toBe('neutral')
    expect(titleCase('quota_exceeded')).toBe('Quota Exceeded')
    expect(titleCase('user-group.name')).toBe('User Group Name')
    expect(titleCase(null)).toBe('—')
  })
})
