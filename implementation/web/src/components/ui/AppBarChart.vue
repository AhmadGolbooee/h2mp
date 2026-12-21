<script setup lang="ts">
import { computed } from 'vue'

interface BarItem { label: string; value: number; secondary?: number; tone?: 'primary' | 'warning' | 'danger' }
const props = withDefaults(defineProps<{ items: BarItem[]; height?: number; formatValue?: (v: number) => string }>(), { height: 220, formatValue: (v: number) => String(v) })
const width = 720
const padLeft = 10
const padRight = 10
const padTop = 12
const padBottom = 28
const maxValue = computed(() => {
  let max = 0
  for (const item of props.items) max = Math.max(max, item.value, item.secondary || 0)
  return max > 0 ? max : 1
})
const slot = computed(() => (props.items.length > 0 ? (width - padLeft - padRight) / props.items.length : 1))
const barWidth = computed(() => Math.max(4, Math.min(36, slot.value * 0.55)))
function y(value: number): number { return padTop + (props.height - padTop - padBottom) * (1 - value / maxValue.value) }
</script>

<template>
  <div>
    <div v-if="items.length === 0" class="empty-state">No chart data</div>
    <svg v-else class="chart" :viewBox="`0 0 ${width} ${height}`" role="img" aria-label="Bar chart">
      <line class="chart-axis" :x1="padLeft" :x2="width - padRight" :y1="height - padBottom" :y2="height - padBottom" />
      <g v-for="(item, idx) in items" :key="item.label + idx">
        <rect :class="`chart-bar${item.tone ? '-' + item.tone : ''}`" :x="padLeft + idx * slot + (slot - barWidth) / 2" :y="y(item.value)" :width="barWidth" :height="Math.max(1, height - padBottom - y(item.value))" rx="3" />
        <rect v-if="item.secondary" class="chart-bar-secondary" :x="padLeft + idx * slot + (slot - barWidth) / 2" :y="y(item.secondary)" :width="barWidth" :height="Math.max(1, height - padBottom - y(item.secondary))" rx="3" />
        <text class="chart-label" :x="padLeft + idx * slot + slot / 2" :y="height - 8" text-anchor="middle">{{ item.label }}</text>
        <title>{{ item.label }}: {{ formatValue(item.value) }}</title>
      </g>
    </svg>
  </div>
</template>
