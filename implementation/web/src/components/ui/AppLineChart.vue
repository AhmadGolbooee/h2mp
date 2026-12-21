<script setup lang="ts">
import { computed } from 'vue'

interface LineSeries { name: string; tone?: 'primary' | 'secondary'; points: Array<{ label: string; value: number }> }
const props = withDefaults(defineProps<{
  series: LineSeries[]
  height?: number
  yLabel?: string
  formatValue?: (v: number) => string
  area?: boolean
}>(), { height: 220, yLabel: '', area: true, formatValue: (v: number) => String(Math.round(v)) })

const width = 720
const padLeft = 58
const padRight = 16
const padTop = 14
const padBottom = 30
const maxValue = computed(() => {
  let max = 0
  for (const s of props.series) for (const p of s.points) if (p.value > max) max = p.value
  return max > 0 ? max : 1
})
const plotW = computed(() => width - padLeft - padRight)
const plotH = computed(() => props.height - padTop - padBottom)
const maxPoints = computed(() => Math.max(2, ...props.series.map((s) => s.points.length)))
function x(index: number): number {
  const n = maxPoints.value
  return padLeft + (n <= 1 ? 0 : (index / (n - 1)) * plotW.value)
}
function y(value: number): number {
  return padTop + plotH.value - (value / maxValue.value) * plotH.value
}
function pathFor(series: LineSeries): string {
  return series.points.map((p, i) => `${i === 0 ? 'M' : 'L'}${x(i).toFixed(1)},${y(p.value).toFixed(1)}`).join(' ')
}
function areaFor(series: LineSeries): string {
  if (series.points.length === 0) return ''
  const line = pathFor(series)
  return `${line} L${x(series.points.length - 1).toFixed(1)},${(padTop + plotH.value).toFixed(1)} L${x(0).toFixed(1)},${(padTop + plotH.value).toFixed(1)} Z`
}
const gridLines = computed(() => [0, 0.25, 0.5, 0.75, 1].map((r) => ({ y: padTop + plotH.value - r * plotH.value, label: props.formatValue(maxValue.value * r) })))
const labels = computed(() => {
  if (props.series.length === 0 || props.series[0].points.length === 0) return []
  const pts = props.series[0].points
  const indices = [0, Math.floor((pts.length - 1) / 2), pts.length - 1].filter((v, i, a) => a.indexOf(v) === i)
  return indices.map((i) => ({ x: x(i), text: pts[i].label }))
})
</script>

<template>
  <div>
    <div v-if="series.length === 0" class="empty-state">No series data</div>
    <template v-else>
      <svg class="chart" :viewBox="`0 0 ${width} ${height}`" role="img" :aria-label="`Line chart ${yLabel}`">
        <g v-for="line in gridLines" :key="line.label + line.y">
          <line class="chart-grid" :x1="padLeft" :x2="width - padRight" :y1="line.y" :y2="line.y" />
          <text class="chart-label" :x="padLeft - 6" :y="line.y + 3" text-anchor="end">{{ line.label }}</text>
        </g>
        <line class="chart-axis" :x1="padLeft" :x2="width - padRight" :y1="padTop + plotH" :y2="padTop + plotH" />
        <template v-for="(s, idx) in series" :key="s.name">
          <path v-if="area && idx === 0" class="chart-area" :d="areaFor(s)" />
          <path :class="s.tone === 'secondary' ? 'chart-line-secondary' : 'chart-line'" :d="pathFor(s)" />
        </template>
        <text v-for="label in labels" :key="label.x + label.text" class="chart-label" :x="label.x" :y="height - 8" text-anchor="middle">{{ label.text }}</text>
      </svg>
      <div class="chart-legend mt-2">
        <span v-for="s in series" :key="s.name"><span class="legend-swatch" :class="{ secondary: s.tone === 'secondary' }" />{{ s.name }}</span>
      </div>
    </template>
  </div>
</template>
