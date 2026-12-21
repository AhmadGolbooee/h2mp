import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import AppBadge from '@/components/ui/AppBadge.vue'
import AppTable from '@/components/ui/AppTable.vue'
import AppPagination from '@/components/ui/AppPagination.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppLineChart from '@/components/ui/AppLineChart.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'

describe('design-system components', () => {
  it('AppBadge renders mapped tone and label', () => {
    const wrapper = mount(AppBadge, { props: { status: 'active' } })
    expect(wrapper.text()).toContain('Active')
    expect(wrapper.classes()).toContain('badge-success')
    const custom = mount(AppBadge, { props: { label: 'Alert', tone: 'danger' } })
    expect(custom.classes()).toContain('badge-danger')
    expect(custom.text()).toBe('Alert')
  })

  it('AppTable renders columns, rows, slots, loading and empty states', async () => {
    const columns = [{ key: 'username', label: 'Username' }, { key: 'actions', label: 'Actions' }]
    const rows = [{ id: '1', username: 'alice' }, { id: '2', username: '' }]
    const wrapper = mount(AppTable, {
      props: { columns, rows, selectable: true, selectedIds: ['1'] },
      slots: { 'cell-actions': '<template #cell-actions="{ row }"><button class="slot-btn">{{ row.id }}</button></template>' },
    })
    expect(wrapper.findAll('tbody tr')).toHaveLength(2)
    expect(wrapper.text()).toContain('alice')
    expect(wrapper.text()).toContain('—')
    expect((wrapper.find('input[type="checkbox"]').element as HTMLInputElement).checked).toBe(true)
    expect(wrapper.findAll('.slot-btn')).toHaveLength(2)
    await wrapper.find('input[type="checkbox"]').trigger('change')
    expect(wrapper.emitted('toggle')?.[0]).toEqual(['1'])
    const loading = mount(AppTable, { props: { columns, rows: [], loading: true } })
    expect(loading.findAll('.skeleton')).toHaveLength(5)
    const empty = mount(AppTable, { props: { columns, rows: [], emptyText: 'Nothing here' } })
    expect(empty.text()).toContain('Nothing here')
  })

  it('AppPagination disables at bounds and emits navigation', async () => {
    const wrapper = mount(AppPagination, { props: { hasPrev: false, hasNext: true, info: '1–25 of 30' } })
    const buttons = wrapper.findAll('button')
    expect(buttons[0].attributes('disabled')).toBeDefined()
    expect(buttons[1].attributes('disabled')).toBeUndefined()
    await buttons[1].trigger('click')
    expect(wrapper.emitted('next')).toHaveLength(1)
    await wrapper.setProps({ hasPrev: true, hasNext: false })
    await buttons[0].trigger('click')
    expect(wrapper.emitted('prev')).toHaveLength(1)
  })

  it('AppLineChart renders accessible svg with series and empty state', () => {
    const wrapper = mount(AppLineChart, {
      props: {
        yLabel: 'traffic',
        series: [
          { name: 'Download', points: [{ label: 'Mon', value: 10 }, { label: 'Tue', value: 20 }] },
          { name: 'Upload', tone: 'secondary', points: [{ label: 'Mon', value: 2 }, { label: 'Tue', value: 4 }] },
        ],
      },
    })
    expect(wrapper.find('svg').attributes('role')).toBe('img')
    expect(wrapper.find('svg').attributes('aria-label')).toContain('traffic')
    expect(wrapper.findAll('path.chart-line')).toHaveLength(1)
    expect(wrapper.findAll('path.chart-line-secondary')).toHaveLength(1)
    expect(wrapper.text()).toContain('Download')
    const empty = mount(AppLineChart, { props: { series: [] } })
    expect(empty.text()).toContain('No series data')
  })

  it('AppModal teleports a dialog, traps escape and restores focus', async () => {
    const trigger = document.createElement('button')
    trigger.textContent = 'open'
    document.body.appendChild(trigger)
    trigger.focus()
    const wrapper = mount(AppModal, {
      props: { open: false, title: 'Test dialog' },
      slots: { default: '<input aria-label="field" /><button>Save</button>' },
      attachTo: document.body,
    })
    await wrapper.setProps({ open: true })
    await nextTick()
    const dialog = document.body.querySelector('[role="dialog"]')
    expect(dialog).not.toBeNull()
    expect(dialog?.getAttribute('aria-modal')).toBe('true')
    expect(document.activeElement?.getAttribute('aria-label')).toBe('Close dialog')
    expect(dialog?.contains(document.activeElement)).toBe(true)
    const close = dialog!.querySelector('.icon-button') as HTMLButtonElement
    close.click()
    await nextTick()
    expect(wrapper.emitted('close')).toHaveLength(1)
    await wrapper.setProps({ open: false })
    await nextTick()
    expect(document.activeElement).toBe(trigger)
    wrapper.unmount()
    trigger.remove()
  })

  it('AppSkeleton renders configurable row count', () => {
    const wrapper = mount(AppSkeleton, { props: { rows: 3 } })
    expect(wrapper.findAll('.skeleton')).toHaveLength(3)
  })
})
