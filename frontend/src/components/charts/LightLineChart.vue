<template>
  <div class="light-line-chart">
    <div v-if="title || normalizedSeries.length > 1" class="light-line-chart__header">
      <strong v-if="title">{{ title }}</strong>
      <div v-if="normalizedSeries.length > 1" class="light-line-chart__legend">
        <span v-for="item in normalizedSeries" :key="item.key">
          <i :style="{ backgroundColor: item.color }" />{{ item.label }}
        </span>
      </div>
    </div>
    <div v-if="normalizedSeries.length === 0" class="light-line-chart__empty">
      {{ emptyText }}
    </div>
    <svg
      v-else
      class="light-line-chart__svg"
      viewBox="0 0 720 230"
      preserveAspectRatio="none"
      role="img"
      :aria-label="ariaLabel || title"
    >
      <g class="light-line-chart__grid">
        <line v-for="tick in 5" :key="tick" x1="48" x2="704" :y1="gridY(tick - 1)" :y2="gridY(tick - 1)" />
        <line x1="48" x2="48" y1="14" y2="196" />
        <line x1="48" x2="704" y1="196" y2="196" />
      </g>
      <g class="light-line-chart__axis-labels">
        <text v-for="tick in 5" :key="tick" x="42" :y="gridY(tick - 1) + 4" text-anchor="end">
          {{ formatAxisValue(axisValue(tick - 1)) }}
        </text>
        <text x="48" y="218" text-anchor="start">{{ firstLabel }}</text>
        <text x="704" y="218" text-anchor="end">{{ lastLabel }}</text>
      </g>
      <g v-for="item in normalizedSeries" :key="item.key" class="light-line-chart__series">
        <polyline
          :points="coordinates(item.points)"
          fill="none"
          :stroke="item.color"
          stroke-width="2.5"
          stroke-linecap="round"
          stroke-linejoin="round"
          vector-effect="non-scaling-stroke"
        />
        <circle
          v-for="point in item.points"
          :key="`${item.key}-${point.timestamp}`"
          :cx="pointCoordinate(point, item.points).x"
          :cy="pointCoordinate(point, item.points).y"
          r="3.5"
          :fill="item.color"
          vector-effect="non-scaling-stroke"
        >
          <title>{{ `${item.label} · ${formatTimestamp(point.timestamp)} · ${formatValue(point.value)}` }}</title>
        </circle>
      </g>
    </svg>
    <div v-if="normalizedSeries.length" class="light-line-chart__table-wrap">
      <table class="light-line-chart__sr-table">
        <caption>{{ ariaLabel || title }}</caption>
        <thead><tr><th scope="col">Time</th><th scope="col">Series</th><th scope="col">Value</th></tr></thead>
        <tbody>
          <template v-for="item in normalizedSeries" :key="`row-${item.key}`">
            <tr v-for="point in item.points" :key="`row-${item.key}-${point.timestamp}`">
              <td>{{ formatTimestamp(point.timestamp) }}</td><td>{{ item.label }}</td><td>{{ formatValue(point.value) }}</td>
            </tr>
          </template>
        </tbody>
      </table>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'

export interface LightChartPoint {
  timestamp: string
  value: number
}

export interface LightChartSeries {
  key: string
  label: string
  color?: string
  points: LightChartPoint[]
}

const props = withDefaults(defineProps<{
  title?: string
  ariaLabel?: string
  emptyText?: string
  unit?: string
  locale?: string
  series: LightChartSeries[]
}>(), {
  title: '',
  ariaLabel: '',
  emptyText: '—',
  unit: '',
  locale: 'en-US',
})

const PALETTE = [
  'var(--td-brand-color)',
  'var(--td-success-color)',
  'var(--td-warning-color)',
  'var(--td-error-color)',
  '#8b5cf6',
]

const normalizedSeries = computed(() => props.series
  .map((item, index) => ({
    ...item,
    color: item.color || PALETTE[index % PALETTE.length],
    points: item.points.filter((point) => Number.isFinite(point.value) && Boolean(point.timestamp)),
  }))
  .filter((item) => item.points.length > 0))

const allPoints = computed(() => normalizedSeries.value.flatMap((item) => item.points))
const minValue = computed(() => Math.min(...allPoints.value.map((point) => point.value)))
const maxValue = computed(() => Math.max(...allPoints.value.map((point) => point.value)))
const range = computed(() => maxValue.value - minValue.value || Math.max(Math.abs(maxValue.value), 1))

const allTimestamps = computed(() => allPoints.value
  .map((point) => point.timestamp)
  .sort((a, b) => new Date(a).getTime() - new Date(b).getTime()))

const firstLabel = computed(() => formatTimestamp(allTimestamps.value[0] || ''))
const lastLabel = computed(() => formatTimestamp(allTimestamps.value.at(-1) || ''))

function xForIndex(index: number, total: number): number {
  if (total <= 1) return 376
  return 48 + (index / (total - 1)) * 656
}

function yForValue(value: number): number {
  return 14 + (1 - (value - minValue.value) / range.value) * 182
}

function coordinates(points: LightChartPoint[]): string {
  return points.map((point, index) => `${xForIndex(index, points.length)},${yForValue(point.value)}`).join(' ')
}

function pointCoordinate(point: LightChartPoint, points: LightChartPoint[]) {
  const index = points.indexOf(point)
  return { x: xForIndex(index, points.length), y: yForValue(point.value) }
}

function gridY(index: number): number {
  return 14 + (index / 4) * 182
}

function axisValue(index: number): number {
  return maxValue.value - (index / 4) * (maxValue.value - minValue.value)
}

function formatAxisValue(value: number): string {
  return new Intl.NumberFormat(props.locale, { notation: 'compact', maximumFractionDigits: 1 }).format(value)
}

function formatValue(value: number): string {
  const formatted = new Intl.NumberFormat(props.locale, { maximumFractionDigits: 4 }).format(value)
  return props.unit ? `${formatted} ${props.unit}` : formatted
}

function formatTimestamp(value: string): string {
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return new Intl.DateTimeFormat(props.locale, {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  }).format(date)
}
</script>

<style scoped lang="less">
.light-line-chart {
  width: 100%;
  min-width: 0;
}

.light-line-chart__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 10px;
  color: var(--td-text-color-primary);
  font-size: 14px;
}

.light-line-chart__legend {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 10px;
  color: var(--td-text-color-secondary);
  font-size: 12px;

  span { display: inline-flex; align-items: center; gap: 5px; }
  i { width: 8px; height: 8px; border-radius: 50%; }
}

.light-line-chart__svg {
  display: block;
  width: 100%;
  height: 230px;
  overflow: visible;
}

.light-line-chart__grid line {
  stroke: var(--td-component-stroke);
  stroke-width: 1;
  vector-effect: non-scaling-stroke;
}

.light-line-chart__axis-labels text {
  fill: var(--td-text-color-placeholder);
  font-size: 10px;
}

.light-line-chart__empty {
  min-height: 180px;
  display: grid;
  place-items: center;
  color: var(--td-text-color-placeholder);
}

.light-line-chart__table-wrap {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip: rect(0 0 0 0);
  clip-path: inset(50%);
  white-space: nowrap;
}
</style>
