<script setup lang="ts">
export interface TableColumn {
  key: string
  label: string
  align?: 'left' | 'right' | 'center'
  nowrap?: boolean
}

const props = withDefaults(defineProps<{
  columns: TableColumn[]
  rows: any[]
  rowKey?: string
  loading?: boolean
  emptyText?: string
  selectedIds?: string[]
  selectable?: boolean
}>(), {
  rowKey: 'id',
  loading: false,
  emptyText: 'No items yet',
  selectable: false,
})

const emit = defineEmits<{ (e: 'toggle', id: string): void; (e: 'row-click', row: Record<string, any>): void }>()

function keyOf(row: Record<string, any>): string {
  return String(row[props.rowKey] ?? '')
}
function isSelected(row: Record<string, any>): boolean {
  return (props.selectedIds || []).includes(keyOf(row))
}
</script>

<template>
  <div class="table-wrap">
    <table class="table">
      <thead>
        <tr>
          <th v-if="selectable" class="center" scope="col">Select</th>
          <th v-for="col in columns" :key="col.key" scope="col" :class="{ right: col.align === 'right', center: col.align === 'center', nowrap: col.nowrap }">{{ col.label }}</th>
        </tr>
      </thead>
      <tbody v-if="loading">
        <tr v-for="n in 5" :key="`sk-${n}`">
          <td :colspan="columns.length + (selectable ? 1 : 0)"><div class="skeleton" /></td>
        </tr>
      </tbody>
      <tbody v-else-if="rows.length">
        <tr v-for="row in rows" :key="keyOf(row)" :class="{ selected: isSelected(row) }">
          <td v-if="selectable" class="center">
            <input type="checkbox" :checked="isSelected(row)" :aria-label="`Select ${keyOf(row)}`" @change="emit('toggle', keyOf(row))" />
          </td>
          <td v-for="col in columns" :key="col.key" :class="{ right: col.align === 'right', center: col.align === 'center', nowrap: col.nowrap, 'actions-cell': col.key === 'actions' }">
            <slot :name="`cell-${col.key}`" :row="row" :value="row[col.key]">
              <span v-if="row[col.key] === null || row[col.key] === undefined || row[col.key] === ''">—</span>
              <span v-else>{{ row[col.key] }}</span>
            </slot>
          </td>
        </tr>
      </tbody>
      <tbody v-else>
        <tr><td :colspan="columns.length + (selectable ? 1 : 0)" class="table-empty">{{ emptyText }}</td></tr>
      </tbody>
    </table>
  </div>
</template>
