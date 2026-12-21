import { describe, expect, it, vi } from 'vitest'
import { csvObjects, downloadBlob, parseCsv } from '@/utils/csv'

describe('CSV utilities', () => {
  it('parses quoted cells, escaped quotes, CRLF and skips blank rows', () => {
    const rows = parseCsv('a,b,c\r\n"hello, world","say ""hi""",plain\n\n,,\nlast,row,"multi\nline"')
    expect(rows).toEqual([
      ['a', 'b', 'c'],
      ['hello, world', 'say "hi"', 'plain'],
      ['last', 'row', 'multi\nline'],
    ])
  })

  it('returns objects by header and empty when no data rows', () => {
    expect(csvObjects('username,status\nalice,active\nbob,disabled')).toEqual([
      { username: 'alice', status: 'active' },
      { username: 'bob', status: 'disabled' },
    ])
    expect(csvObjects('username,status')).toEqual([])
    expect(csvObjects('')).toEqual([])
  })

  it('creates object url and triggers a temporary link download', () => {
    const createObjectURL = vi.fn(() => 'blob:test')
    const revokeObjectURL = vi.fn()
    Object.assign(URL, { createObjectURL, revokeObjectURL })
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    downloadBlob(new Blob(['x']), 'export.csv')
    expect(createObjectURL).toHaveBeenCalled()
    expect(click).toHaveBeenCalled()
    expect(document.querySelectorAll('a[download="export.csv"]').length).toBe(0)
    click.mockRestore()
  })
})
