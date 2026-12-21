<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{ cells: Array<{ weekday: number; hour: number; total_bytes: number }> }>()
const days = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']
const cellSize = 22
const gap = 2
const left = 34
const top = 18
const width = left + 24 * (cellSize + gap) + 4
const height = top + 7 * (cellSize + gap) + 4
const map = computed(() => {
  const out: Record<string, number> = {}
  for (const cell of props.cells) out[`${cell.weekday}-${cell.hour}`] = cell.total_bytes
  return out
})
const max = computed(() => Math.max(0, ...props.cells.map((c) => c.total_bytes)))
function level(value: number): number {
  if (!value || max.value <= 0) return 0
  const ratio = value / max.value
  if (ratio > 0.8) return 4
  if (ratio > 0.55) return 3
  if (ratio > 0.3) return 2
  return 1
}
</script>

<template>
  <div>
    <div v-if="cells.length === 0" class="empty-state">No hourly usage data for heatmap</div>
    <svg v-else class="chart" :viewBox="`0 0 ${width} ${height}`" role="img" aria-label="Traffic heatmap by weekday and hour">
      <text v-for="(day, di) in days" :key="day" class="chart-label" :x="left - 4" :y="top + di * (cellSize + gap) + cellSize * 0.68" text-anchor="end">{{ day }}</text>
      <template v-for="h in 24" :key="h">
        <text v-if="(h - 1) % 3 === 0" class="chart-label" :x="left + (h - 1) * (cellSize + gap) + cellSize / 2" :y="top - 5" text-anchor="middle">{{ h - 1 }}</text>
        <rect v-for="d in 7" :key="`${d}-${h}`" class="heatmap-cell" :class="`heatmap-${level(map[`${d - 1}-${h - 1}`] || 0)}`" :x="left + (h - 1) * (cellSize + gap)" :y="top + (d - 1) * (cellSize + gap)" :width="cellSize" :height="cellSize" rx="3">
          <title>{{ days[d - 1] }} {{ h - 1 }}:00 UTC</title>
        </rect>
      </template>
    </svg>
  </div>
</template>
