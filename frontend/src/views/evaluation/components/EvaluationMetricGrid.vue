<template>
  <div class="eval-metric-groups">
    <section v-for="category in visibleCategories" :key="category" class="eval-metric-group">
      <header class="eval-metric-group__header">
        <span class="eval-metric-group__icon"><t-icon :name="categoryIcon(category)" /></span>
        <div>
          <h3>{{ t(`evalOps.categories.${category}`) }}</h3>
          <p>{{ t(`evalOps.categories.${category}Hint`) }}</p>
        </div>
      </header>
      <div v-if="groups[category].length" class="eval-metric-grid">
        <article v-for="item in groups[category]" :key="item.name" class="eval-metric-card">
          <span class="eval-metric-card__label" :title="metricLabel(item.name)">{{ metricLabel(item.name) }}</span>
          <strong>{{ formatMetricValue(item.value, inferredUnit(item), locale) }}</strong>
          <div v-if="item.baselineValue !== null && item.baselineValue !== undefined" class="eval-metric-card__comparison">
            <span>{{ t('evalOps.metrics.baseline') }} {{ formatMetricValue(item.baselineValue, inferredUnit(item), locale) }}</span>
            <span v-if="item.delta !== null && item.delta !== undefined" :class="deltaClass(item)">
              {{ signed(item.delta) }}
            </span>
          </div>
          <div v-if="item.ciLow !== null && item.ciLow !== undefined && item.ciHigh !== null && item.ciHigh !== undefined"
            class="eval-metric-card__ci">
            95% CI [{{ formatMetricValue(item.ciLow, inferredUnit(item), locale) }}, {{ formatMetricValue(item.ciHigh, inferredUnit(item), locale) }}]
          </div>
          <span v-if="item.version" class="eval-metric-card__version">{{ item.version }}</span>
        </article>
      </div>
      <div v-else class="eval-metric-group__empty">{{ t('evalOps.metrics.noData') }}</div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { EvaluationMetrics } from '@/api/evaluation'
import {
  formatMetricValue,
  groupedMetrics,
  type MetricCategory,
  type MetricDisplayItem,
} from '../evaluationViewModel'

const props = withDefaults(defineProps<{
  metrics?: EvaluationMetrics
  categories?: MetricCategory[]
}>(), {
  metrics: undefined,
  categories: () => ['retrieval', 'answer', 'cost', 'latency'],
})

const { t, te, locale } = useI18n()
const groups = computed(() => groupedMetrics(props.metrics))
const visibleCategories = computed(() => props.categories.filter((category) => category !== 'other'))

function categoryIcon(category: MetricCategory): string {
  return ({
    retrieval: 'search',
    answer: 'chat-check',
    cost: 'chart-pie',
    latency: 'time',
    other: 'chart',
  } as Record<MetricCategory, string>)[category]
}

function metricLabel(name: string): string {
  const key = `evalOps.metrics.names.${name}`
  if (te(key)) return t(key)
  return name.replace(/_/g, ' ').replace(/\b\w/g, (value) => value.toUpperCase())
}

function inferredUnit(item: MetricDisplayItem): string {
  if (item.unit) return item.unit
  if (item.name.includes('cost')) return 'USD'
  if (item.name.includes('latency') || item.name.endsWith('_ms') || item.name === 'p50' || item.name === 'p95') return 'ms'
  if (item.name.includes('token')) return 'tokens'
  if (item.name.includes('call') || item.name.includes('count')) return 'count'
  return ''
}

function signed(value: number): string {
  return `${value > 0 ? '+' : ''}${formatMetricValue(value, '', locale.value)}`
}

function deltaClass(item: MetricDisplayItem): string {
  if (item.delta === null || item.delta === undefined || item.delta === 0) return ''
  const lowerIsBetter = item.direction === 'lower' || item.category === 'cost' || item.category === 'latency'
  const improved = lowerIsBetter ? item.delta < 0 : item.delta > 0
  return improved ? 'is-positive' : 'is-negative'
}
</script>

<style scoped lang="less">
.eval-metric-groups { display: grid; gap: 16px; grid-template-columns: repeat(2, minmax(0, 1fr)); }
.eval-metric-group { min-width: 0; padding: 18px; border: 1px solid var(--td-component-stroke); border-radius: 12px; background: var(--td-bg-color-container); }
.eval-metric-group__header { display: flex; gap: 10px; align-items: flex-start; margin-bottom: 14px; }
.eval-metric-group__icon { width: 30px; height: 30px; border-radius: 8px; display: grid; place-items: center; color: var(--td-brand-color); background: var(--td-brand-color-light); flex: none; }
.eval-metric-group h3 { margin: 0; color: var(--td-text-color-primary); font-size: 15px; }
.eval-metric-group p { margin: 3px 0 0; color: var(--td-text-color-placeholder); font-size: 12px; line-height: 1.4; }
.eval-metric-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
.eval-metric-card { position: relative; min-width: 0; padding: 11px 12px; border-radius: 8px; background: var(--td-bg-color-secondarycontainer); }
.eval-metric-card__label { display: block; color: var(--td-text-color-secondary); font-size: 11px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.eval-metric-card strong { display: block; margin-top: 4px; color: var(--td-text-color-primary); font-size: 18px; font-variant-numeric: tabular-nums; }
.eval-metric-card__comparison { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 4px 8px; margin-top: 5px; color: var(--td-text-color-placeholder); font-size: 10px; }
.eval-metric-card__ci, .eval-metric-card__version { display: block; margin-top: 4px; color: var(--td-text-color-placeholder); font-size: 10px; }
.is-positive { color: var(--td-success-color); }
.is-negative { color: var(--td-error-color); }
.eval-metric-group__empty { min-height: 74px; display: grid; place-items: center; color: var(--td-text-color-placeholder); font-size: 12px; }
@media (max-width: 1050px) { .eval-metric-groups { grid-template-columns: 1fr; } }
@media (max-width: 720px) { .eval-metric-grid { grid-template-columns: 1fr; } }
</style>
