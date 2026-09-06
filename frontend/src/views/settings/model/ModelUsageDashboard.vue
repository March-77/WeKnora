<template>
  <div class="model-usage-dashboard">
    <header class="model-usage-header">
      <div><h2>{{ t('evalOps.ledger.title') }}</h2><p>{{ t('evalOps.ledger.description') }}</p></div>
      <t-button shape="square" variant="text" :loading="loading" :title="t('evalOps.common.refresh')" @click="load(true)"><template #icon><t-icon name="refresh" /></template></t-button>
    </header>

    <t-alert theme="info" class="model-usage-notice" :message="t('evalOps.ledger.estimatedCostNotice')" />
    <t-alert v-if="runId" theme="info" class="model-usage-notice" :message="t('evalOps.ledger.filteredByRun', { id: runId })">
      <template #operation><t-button size="small" variant="text" @click="clearRunFilter">{{ t('evalOps.common.clear') }}</t-button></template>
    </t-alert>

    <div class="model-usage-filters">
      <t-radio-group v-model="preset" variant="default-filled" size="small">
        <t-radio-button value="24h">24h</t-radio-button><t-radio-button value="7d">7d</t-radio-button><t-radio-button value="30d">30d</t-radio-button>
      </t-radio-group>
      <label class="usage-date">{{ t('evalOps.ledger.startTime') }}<input v-model="customStart" type="datetime-local" /></label>
      <label class="usage-date">{{ t('evalOps.ledger.endTime') }}<input v-model="customEnd" type="datetime-local" /></label>
      <t-select v-model="modelFilter" clearable filterable :placeholder="t('evalOps.ledger.filters.model')">
        <t-option v-for="model in modelOptions" :key="model.value" :value="model.value" :label="model.label" />
      </t-select>
      <t-select v-model="purposeFilter" clearable :placeholder="t('evalOps.ledger.filters.purpose')">
        <t-option v-for="purpose in purposeOptions" :key="purpose" :value="purpose" :label="purposeLabel(purpose)" />
      </t-select>
      <t-select v-model="statusFilter" clearable :placeholder="t('evalOps.ledger.filters.status')">
        <t-option value="success" :label="t('evalOps.status.success')" /><t-option value="failed" :label="t('evalOps.status.failed')" />
      </t-select>
      <t-select v-model="cacheFilter" clearable :placeholder="t('evalOps.ledger.filters.cache')">
        <t-option v-for="status in cacheStatuses" :key="status" :value="status" :label="t(`evalOps.cache.${status}`)" />
      </t-select>
    </div>
    <t-alert v-if="Number(summary?.unpriced_calls) > 0" theme="warning" :message="t('evalOps.ledger.unpricedNotice', { count: summary?.unpriced_calls })" />

    <t-alert v-if="error" theme="error" :message="error"><template #operation><t-button size="small" @click="load(true)">{{ t('evalOps.common.retry') }}</t-button></template></t-alert>

    <div v-if="loading && !loadedOnce" class="model-usage-loading"><t-loading />{{ t('evalOps.common.loading') }}</div>
    <template v-else>
      <section class="model-usage-kpis">
        <article><span>{{ t('evalOps.ledger.kpis.calls') }}</span><strong>{{ compact(summary?.total_calls) }}</strong></article>
        <article><span>{{ t('evalOps.ledger.kpis.cost') }}</span><strong>{{ formatMetricValue(summary?.estimated_cost, summary?.currency || 'USD', locale) }}</strong></article>
        <article><span>{{ t('evalOps.ledger.kpis.tokens') }}</span><strong>{{ compact(summary?.total_tokens ?? tokenSummary) }}</strong></article>
        <article><span>{{ t('evalOps.ledger.kpis.cacheHit') }}</span><strong>{{ percent(cacheHitRate) }}</strong><small>{{ cacheSupportHint }}</small></article>
        <article :class="{ danger: (errorRate || 0) > 0.05 }"><span>{{ t('evalOps.ledger.kpis.errorRate') }}</span><strong>{{ percent(errorRate) }}</strong></article>
        <article><span>{{ t('evalOps.ledger.kpis.p95') }}</span><strong>{{ formatDuration(summary?.p95_latency_ms, locale) }}</strong></article>
      </section>

      <section class="model-usage-chart-grid">
        <article class="model-usage-panel"><LightLineChart :title="t('evalOps.ledger.charts.calls')" :series="callSeries" :empty-text="t('evalOps.metrics.noData')" :locale="locale" /></article>
        <article class="model-usage-panel"><LightLineChart :title="t('evalOps.ledger.charts.cost')" :series="costSeries" :unit="summary?.currency || ''" :empty-text="t('evalOps.metrics.noData')" :locale="locale" /></article>
        <article class="model-usage-panel"><LightLineChart :title="t('evalOps.ledger.charts.cacheAndErrors')" :series="rateSeries" unit="%" :empty-text="t('evalOps.metrics.noData')" :locale="locale" /></article>
        <article class="model-usage-panel"><LightLineChart :title="t('evalOps.ledger.charts.p95')" :series="latencySeries" unit="ms" :empty-text="t('evalOps.metrics.noData')" :locale="locale" /></article>
      </section>

      <section v-if="modelBreakdown.length" class="model-usage-panel model-usage-breakdown">
        <header><h3>{{ t('evalOps.ledger.modelBreakdown') }}</h3><span>{{ t('evalOps.ledger.modelBreakdownHint') }}</span></header>
        <div class="model-usage-bars">
          <div v-for="row in modelBreakdown" :key="String(row.model || row.model_name)">
            <div><strong>{{ row.model_name || row.model || '—' }}</strong><span>{{ formatMetricValue(row.estimated_cost as number | undefined, String(row.currency || ''), locale) }}</span></div>
            <i><b :style="{ width: `${breakdownWidth(row)}%` }" /></i>
          </div>
        </div>
      </section>

      <section class="model-usage-panel model-usage-table-panel">
        <header><div><h3>{{ t('evalOps.ledger.callsTitle') }}</h3><span>{{ t('evalOps.ledger.callsHint') }}</span></div><span>{{ total }} {{ t('evalOps.ledger.records') }}</span></header>
        <t-empty v-if="calls.length === 0" :description="t('evalOps.ledger.empty')" />
        <div v-else class="model-usage-table-shell">
          <t-table row-key="id" :data="calls" :columns="columns" hover size="medium" @row-click="openCall">
            <template #created_at="{ row }">{{ formatDateTime(row.created_at, locale) }}</template>
            <template #model="{ row }"><div class="usage-model-cell"><strong>{{ modelCallDisplayName(row) }}</strong><span>{{ row.provider || row.model_type || '—' }}</span></div></template>
            <template #purpose="{ row }">{{ purposeLabel(row.purpose) }}</template>
            <template #tokens="{ row }">{{ compact(modelCallTokenTotal(row)) }}</template>
            <template #cache_status="{ row }"><t-tag size="small" variant="light" :theme="cacheTheme(row.cache_status)">{{ t(`evalOps.cache.${canonicalCacheStatus(row.cache_status)}`) }}</t-tag></template>
            <template #estimated_cost="{ row }">{{ formatMetricValue(row.estimated_cost, row.currency || summary?.currency || 'USD', locale) }}</template>
            <template #latency_ms="{ row }">{{ formatDuration(row.latency_ms, locale) }}</template>
            <template #status="{ row }"><t-tag size="small" variant="light" :theme="statusTheme(row.status)">{{ row.status || row.error_type || '—' }}</t-tag></template>
          </t-table>
        </div>
        <t-pagination v-if="total > pageSize" v-model="page" :page-size="pageSize" :total="total" size="small" class="model-usage-pagination" @change="load(false)" />
      </section>
    </template>

    <ModelCallDrawer v-model:visible="drawerVisible" :call="selectedCall" @open-run="openRun" />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import type { ModelConfig } from '@/api/model'
import {
  getModelCallSummary,
  getModelCallTimeSeries,
  listModelCalls,
  type ModelCallLedgerRow,
  type ModelCallSummary,
  type ModelCallTimeSeriesPoint,
} from '@/api/evaluation'
import LightLineChart from '@/components/charts/LightLineChart.vue'
import { canonicalCacheStatus, formatDateTime, formatDuration, formatMetricValue } from '@/views/evaluation/evaluationViewModel'
import ModelCallDrawer from './ModelCallDrawer.vue'
import {
  groupTimeSeries,
  customUsageTimeRange,
  modelCallDisplayName,
  modelCallRunPath,
  modelCallTokenTotal,
  resolveUsageTimeRange,
  summaryCacheHitRate,
  summaryErrorRate,
  uniqueFilterValues,
  type UsageTimePreset,
} from './modelUsageState'

const props = withDefaults(defineProps<{ models?: ModelConfig[] }>(), { models: () => [] })
const { t, te, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const preset = ref<UsageTimePreset>('7d')
const customStart = ref('')
const customEnd = ref('')
const modelFilter = ref('')
const purposeFilter = ref('')
const statusFilter = ref('')
const cacheFilter = ref('')
const runId = ref(typeof route.query.run_id === 'string' ? route.query.run_id : '')
const summary = ref<ModelCallSummary | null>(null)
const timeSeries = ref<ModelCallTimeSeriesPoint[]>([])
const calls = ref<ModelCallLedgerRow[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = 50
const loading = ref(false)
const loadedOnce = ref(false)
const error = ref('')
const selectedCall = ref<ModelCallLedgerRow | null>(null)
const drawerVisible = ref(false)
let revision = 0

const cacheStatuses = ['hit', 'miss', 'partial', 'unsupported', 'unknown'] as const
const modelOptions = computed(() => {
  const configured = props.models.map((model) => ({ value: model.name || model.id || '', label: model.display_name || model.name || model.id || '' }))
  const observed = uniqueFilterValues(calls.value, 'model').map((model) => ({ value: model, label: model }))
  return [...new Map([...configured, ...observed].filter((item) => item.value).map((item) => [item.value, item])).values()]
})
const purposeOptions = computed(() => uniqueFilterValues(calls.value, 'purpose'))
const cacheHitRate = computed(() => summaryCacheHitRate(summary.value, calls.value))
const errorRate = computed(() => summaryErrorRate(summary.value))
const tokenSummary = computed(() => Number(summary.value?.prompt_tokens || 0) + Number(summary.value?.completion_tokens || 0))
const cacheSupportHint = computed(() => summary.value?.cache_supported_calls !== undefined
  ? t('evalOps.ledger.cacheSupported', { count: summary.value.cache_supported_calls })
  : '')
const modelBreakdown = computed(() => Array.isArray(summary.value?.by_model) ? summary.value!.by_model! : [])
const maxBreakdownCost = computed(() => Math.max(...modelBreakdown.value.map((row) => numberValue(row.estimated_cost)), 0))

const callSeries = computed(() => groupTimeSeries(timeSeries.value, 'calls', 'model').slice(0, 5))
const costSeries = computed(() => summary.value?.currency ? groupTimeSeries(timeSeries.value.filter((point) => point.currency === summary.value?.currency), 'estimated_cost', 'model').slice(0, 5) : [])
const rateSeries = computed(() => [
  { key: 'cache', label: t('evalOps.ledger.kpis.cacheHit'), points: ratioPoints('cache_hit_rate'), color: 'var(--td-success-color)' },
  { key: 'errors', label: t('evalOps.ledger.kpis.errorRate'), points: ratioPoints('error_rate'), color: 'var(--td-error-color)' },
].filter((item) => item.points.length))
const latencySeries = computed(() => groupTimeSeries(timeSeries.value, 'p95_latency_ms'))

const columns = computed(() => [
  { colKey: 'created_at', title: t('evalOps.ledger.columns.time'), width: 160 },
  { colKey: 'model', title: t('evalOps.ledger.columns.model'), minWidth: 180 },
  { colKey: 'purpose', title: t('evalOps.ledger.columns.purpose'), width: 112 },
  { colKey: 'tokens', title: t('evalOps.ledger.columns.tokens'), width: 82, align: 'right' as const },
  { colKey: 'cache_status', title: t('evalOps.ledger.columns.cache'), width: 105 },
  { colKey: 'estimated_cost', title: t('evalOps.ledger.columns.cost'), width: 98, align: 'right' as const },
  { colKey: 'latency_ms', title: t('evalOps.ledger.columns.latency'), width: 95, align: 'right' as const },
  { colKey: 'status', title: t('evalOps.ledger.columns.status'), width: 90 },
])

function queryParams() {
  const range = customStart.value || customEnd.value ? customUsageTimeRange(customStart.value, customEnd.value) : resolveUsageTimeRange(preset.value)
  if (!range) throw new Error(t('evalOps.ledger.invalidTimeRange'))
  return {
    ...range,
    model: modelFilter.value || undefined,
    purpose: purposeFilter.value || undefined,
    status: statusFilter.value || undefined,
    cache_status: cacheFilter.value || undefined,
    run_id: runId.value || undefined,
  }
}

async function load(resetPage = false) {
  if (resetPage) page.value = 1
  const current = ++revision
  loading.value = true
  error.value = ''
  try {
    const params = queryParams()
    const [summaryResult, seriesResult, callsResult] = await Promise.all([
      getModelCallSummary(params),
      getModelCallTimeSeries(params),
      listModelCalls({ ...params, limit: pageSize, offset: (page.value - 1) * pageSize }),
    ])
    if (current !== revision) return
    summary.value = summaryResult
    timeSeries.value = seriesResult.points || seriesResult.items || []
    calls.value = callsResult.items
    total.value = callsResult.total
    loadedOnce.value = true
  } catch (cause: any) {
    if (current === revision) error.value = cause?.message || t('evalOps.errors.loadLedger')
  } finally { if (current === revision) loading.value = false }
}

function ratioPoints(key: 'cache_hit_rate' | 'error_rate') {
  return timeSeries.value.flatMap((point) => {
    const timestamp = String(point.timestamp || point.bucket_start || '')
    const raw = point[key]
    if (!timestamp || typeof raw !== 'number') return []
    return [{ timestamp, value: raw <= 1 ? raw * 100 : raw }]
  }).sort((a, b) => new Date(a.timestamp).getTime() - new Date(b.timestamp).getTime())
}
function compact(value: unknown): string {
  const number = Number(value)
  return Number.isFinite(number) ? new Intl.NumberFormat(locale.value, { notation: 'compact', maximumFractionDigits: 1 }).format(number) : '—'
}
function percent(value: number | null): string { return value === null ? '—' : `${new Intl.NumberFormat(locale.value, { maximumFractionDigits: 1 }).format(value * 100)}%` }
function purposeLabel(value: unknown): string {
  const purpose = String(value || 'unknown').toLowerCase().replace(/[.@/\s-]+/g, '_')
  const key = `evalOps.purposes.${purpose}`
  return te(key) ? t(key) : purpose
}
function cacheTheme(value: unknown): 'success' | 'warning' | 'primary' | 'default' {
  const status = canonicalCacheStatus(value)
  if (status === 'hit') return 'success'
  if (status === 'miss') return 'warning'
  if (status === 'partial') return 'primary'
  return 'default'
}
function statusTheme(value: unknown): 'success' | 'danger' | 'default' {
  const status = String(value || '').toLowerCase()
  if (status === 'success' || status === 'ok' || status === 'completed') return 'success'
  if (status === 'failed' || status === 'error') return 'danger'
  return 'default'
}
function numberValue(value: unknown): number { const number = Number(value); return Number.isFinite(number) ? number : 0 }
function breakdownWidth(row: Record<string, unknown>): number { return maxBreakdownCost.value > 0 ? Math.max(2, (numberValue(row.estimated_cost) / maxBreakdownCost.value) * 100) : 0 }
function openCall(context: any) { selectedCall.value = context?.row || context; drawerVisible.value = true }
function openRun(call: ModelCallLedgerRow) { const path = modelCallRunPath(call); if (path) { drawerVisible.value = false; void router.push(path) } }
function clearRunFilter() { runId.value = ''; const query = { ...route.query }; delete query.run_id; void router.replace({ path: route.path, query }); void load(true) }

watch(preset, () => { customStart.value = ''; customEnd.value = ''; void load(true) })
watch([customStart, customEnd, modelFilter, purposeFilter, statusFilter, cacheFilter], () => void load(true))
onMounted(() => void load(true))
</script>

<style scoped lang="less">
.model-usage-dashboard { min-width: 0; }
.usage-date { display: grid; gap: 4px; font-size: 12px; }
.usage-date input { min-width: 0; padding: 6px; border: 1px solid var(--td-component-stroke); border-radius: 4px; color: var(--td-text-color-primary); background: var(--td-bg-color-container); }
.model-usage-header { display: flex; align-items: flex-start; justify-content: space-between; gap: 16px; }
.model-usage-header h2 { margin: 0; color: var(--td-text-color-primary); font-size: 20px; }
.model-usage-header p { margin: 5px 0 0; color: var(--td-text-color-secondary); font-size: 13px; }
.model-usage-notice { margin-top: 12px; }
.model-usage-filters { display: grid; grid-template-columns: auto repeat(4, minmax(130px, 1fr)); gap: 8px; align-items: center; margin: 16px 0; }
.model-usage-kpis { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; }
.model-usage-kpis article { min-width: 0; padding: 14px 15px; border: 1px solid var(--td-component-stroke); border-radius: 9px; background: var(--td-bg-color-secondarycontainer); }
.model-usage-kpis span { display: block; color: var(--td-text-color-secondary); font-size: 11px; }
.model-usage-kpis strong { display: block; margin-top: 5px; overflow: hidden; text-overflow: ellipsis; color: var(--td-text-color-primary); font-size: 21px; font-variant-numeric: tabular-nums; }
.model-usage-kpis small { display: block; margin-top: 3px; color: var(--td-text-color-placeholder); }
.model-usage-kpis .danger strong { color: var(--td-error-color); }
.model-usage-chart-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; margin-top: 14px; }
.model-usage-panel { min-width: 0; margin-top: 14px; padding: 16px; border: 1px solid var(--td-component-stroke); border-radius: 10px; background: var(--td-bg-color-container); }
.model-usage-panel > header { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; margin-bottom: 12px; }
.model-usage-panel h3 { margin: 0; color: var(--td-text-color-primary); font-size: 14px; }
.model-usage-panel header span { color: var(--td-text-color-placeholder); font-size: 11px; }
.model-usage-bars { display: grid; gap: 11px; }
.model-usage-bars > div > div { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-bottom: 5px; font-size: 12px; }
.model-usage-bars i { display: block; height: 6px; overflow: hidden; border-radius: 999px; background: var(--td-bg-color-secondarycontainer); }
.model-usage-bars b { display: block; height: 100%; border-radius: inherit; background: var(--td-brand-color); }
.model-usage-table-shell { overflow: auto; border: 1px solid var(--td-component-stroke); border-radius: 8px; }
.model-usage-table-shell :deep(.t-table) { min-width: 980px; }
.usage-model-cell { display: grid; gap: 2px; }
.usage-model-cell strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.usage-model-cell span { color: var(--td-text-color-placeholder); font-size: 10px; }
.model-usage-pagination { margin-top: 12px; justify-content: flex-end; }
.model-usage-loading { min-height: 260px; display: flex; align-items: center; justify-content: center; gap: 10px; color: var(--td-text-color-secondary); }
@media (max-width: 1050px) { .model-usage-filters { grid-template-columns: repeat(2, minmax(0, 1fr)); } .model-usage-chart-grid { grid-template-columns: 1fr; } }
@media (max-width: 720px) { .model-usage-kpis { grid-template-columns: repeat(2, minmax(0, 1fr)); } .model-usage-filters { grid-template-columns: 1fr; } }
</style>
