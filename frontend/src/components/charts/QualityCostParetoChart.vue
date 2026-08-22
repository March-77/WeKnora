<template>
  <div class="pareto-chart">
    <div v-if="points.length === 0" class="pareto-chart__empty">{{ emptyText }}</div>
    <svg v-else viewBox="0 0 640 250" preserveAspectRatio="none" role="img" :aria-label="ariaLabel">
      <g class="pareto-chart__grid">
        <line v-for="tick in 5" :key="`h-${tick}`" x1="58" x2="620" :y1="18 + (tick - 1) * 48" :y2="18 + (tick - 1) * 48" />
        <line v-for="tick in 5" :key="`v-${tick}`" y1="18" y2="210" :x1="58 + (tick - 1) * 140.5" :x2="58 + (tick - 1) * 140.5" />
      </g>
      <text class="pareto-chart__axis-label" x="12" y="22">{{ qualityLabel }}</text>
      <text class="pareto-chart__axis-label" x="620" y="238" text-anchor="end">{{ costLabel }}</text>
      <g
        v-for="point in points"
        :key="point.id"
        class="pareto-chart__point"
        :class="{ 'pareto-chart__point--frontier': frontier.has(point.id) }"
        role="button"
        tabindex="0"
        @click="$emit('select', point.id)"
        @keydown.enter="$emit('select', point.id)"
      >
        <circle :cx="x(point.cost)" :cy="y(point.quality)" :r="frontier.has(point.id) ? 7 : 5" />
        <text :x="x(point.cost) + 9" :y="y(point.quality) - 7">{{ point.label }}</text>
        <title>{{ `${point.label} · ${costLabel}: ${point.cost} · ${qualityLabel}: ${point.quality}` }}</title>
      </g>
    </svg>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { paretoFrontierIds, type ParetoPoint } from '@/views/evaluation/evaluationViewModel'

export interface QualityCostPoint extends ParetoPoint {
  label: string
}

const props = withDefaults(defineProps<{
  points: QualityCostPoint[]
  ariaLabel?: string
  qualityLabel?: string
  costLabel?: string
  emptyText?: string
}>(), {
  ariaLabel: '',
  qualityLabel: 'Quality',
  costLabel: 'Cost',
  emptyText: '—',
})

defineEmits<{ select: [id: string] }>()

const frontier = computed(() => paretoFrontierIds(props.points))
const minCost = computed(() => Math.min(...props.points.map((point) => point.cost)))
const maxCost = computed(() => Math.max(...props.points.map((point) => point.cost)))
const minQuality = computed(() => Math.min(...props.points.map((point) => point.quality)))
const maxQuality = computed(() => Math.max(...props.points.map((point) => point.quality)))

function x(value: number): number {
  const range = maxCost.value - minCost.value || 1
  return 58 + ((value - minCost.value) / range) * 562
}

function y(value: number): number {
  const range = maxQuality.value - minQuality.value || 1
  return 18 + (1 - (value - minQuality.value) / range) * 192
}
</script>

<style scoped lang="less">
.pareto-chart { width: 100%; min-width: 0; }
.pareto-chart svg { display: block; width: 100%; height: 250px; overflow: visible; }
.pareto-chart__grid line { stroke: var(--td-component-stroke); stroke-width: 1; vector-effect: non-scaling-stroke; }
.pareto-chart__axis-label { fill: var(--td-text-color-placeholder); font-size: 11px; }
.pareto-chart__point { cursor: pointer; }
.pareto-chart__point circle { fill: var(--td-text-color-placeholder); opacity: .68; stroke: var(--td-bg-color-container); stroke-width: 2; vector-effect: non-scaling-stroke; }
.pareto-chart__point text { fill: var(--td-text-color-secondary); font-size: 10px; }
.pareto-chart__point--frontier circle { fill: var(--td-brand-color); opacity: 1; }
.pareto-chart__point:focus { outline: none; }
.pareto-chart__point:focus circle { stroke: var(--td-brand-color-focus); stroke-width: 4; }
.pareto-chart__empty { min-height: 200px; display: grid; place-items: center; color: var(--td-text-color-placeholder); }
</style>
