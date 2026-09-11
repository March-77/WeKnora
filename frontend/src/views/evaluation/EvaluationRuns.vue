<template>
  <div class="eval-page eval-runs-page">
    <header class="eval-page__header" style="--wails-draggable: drag">
      <div>
        <div class="eval-page__title-row">
          <h2>{{ t('evalOps.runs.title') }}</h2>
          <span class="eval-page__live"><i :class="{ active: hasActiveRuns }" />{{ t(hasActiveRuns ? 'evalOps.runs.live' : 'evalOps.runs.synced') }}</span>
        </div>
        <p>{{ t('evalOps.runs.description') }}</p>
      </div>
      <div class="eval-page__actions" style="--wails-draggable: no-drag">
        <t-button variant="outline" :disabled="selectedRunIds.length !== 2" @click="openComparison">
          <template #icon><t-icon name="git-compare" /></template>
          {{ t('evalOps.runs.compareSelected') }}
        </t-button>
        <t-tooltip :content="t('evalOps.common.refresh')">
          <t-button shape="square" variant="text" :loading="loading" @click="loadRuns(true)">
            <template #icon><t-icon name="refresh" /></template>
          </t-button>
        </t-tooltip>
      </div>
    </header>

    <main class="eval-page__body">
      <section class="eval-summary-grid" :aria-label="t('evalOps.runs.summary')">
        <article><span>{{ t('evalOps.runs.totalRuns') }}</span><strong>{{ total }}</strong></article>
        <article><span>{{ t('evalOps.runs.activeRuns') }}</span><strong>{{ activeCount }}</strong></article>
        <article class="success"><span>{{ t('evalOps.runs.passedGates') }}</span><strong>{{ passedCount }}</strong></article>
        <article class="danger"><span>{{ t('evalOps.runs.failedGates') }}</span><strong>{{ failedGateCount }}</strong></article>
      </section>

      <t-alert v-if="error" theme="error" :message="error">
        <template #operation><t-button size="small" @click="loadRuns(true)">{{ t('evalOps.common.retry') }}</t-button></template>
      </t-alert>

      <section v-if="runs.length >= 2" class="eval-insight-grid">
        <div style="grid-column: 1 / -1">
          <label>{{ t('evalOps.runs.chartScope') }}</label>
          <t-select v-model="chartRunId" :options="runs.map(r => ({value:r.id, label:runTitle(r)}))" />
        </div>
        <article class="eval-panel">
          <header><h3>{{ t('evalOps.runs.qualityTrend') }}</h3><span>{{ primaryQualityLabel }}</span></header>
          <LightLineChart
            :series="qualitySeries"
            :aria-label="t('evalOps.runs.qualityTrend')"
            :empty-text="t('evalOps.metrics.noData')"
            :locale="locale"
          />
        </article>
        <article class="eval-panel">
          <header><h3>{{ t('evalOps.runs.qualityCostPareto') }}</h3><span>{{ t('evalOps.runs.frontierHint') }}</span></header>
          <QualityCostParetoChart
            :points="paretoPoints"
            :aria-label="t('evalOps.runs.qualityCostPareto')"
            :quality-label="t('evalOps.runs.quality')"
            :cost-label="t('evalOps.runs.cost')"
            :empty-text="t('evalOps.metrics.noData')"
            @select="openRun"
          />
        </article>
      </section>

      <section class="eval-panel eval-runs-table-panel">
        <div class="eval-toolbar">
          <t-input v-model="search" clearable :placeholder="t('evalOps.runs.searchPlaceholder')" class="eval-toolbar__search">
            <template #prefix-icon><t-icon name="search" /></template>
          </t-input>
          <t-select v-model="statusFilter" class="eval-toolbar__select">
            <t-option value="" :label="t('evalOps.runs.allStatuses')" />
            <t-option value="queued" :label="t('evalOps.status.pending')" />
            <t-option value="running" :label="t('evalOps.status.running')" />
            <t-option value="succeeded" :label="t('evalOps.status.finished')" />
            <t-option value="failed" :label="t('evalOps.status.failed')" />
            <t-option value="cancelled" :label="t('evalOps.status.cancelled')" />
          </t-select>
          <span class="eval-toolbar__selection">{{ t('evalOps.runs.selectedCount', { count: selectedRunIds.length }) }}</span>
        </div>

        <div v-if="loading && runs.length === 0" class="eval-loading"><t-loading size="medium" />{{ t('evalOps.common.loading') }}</div>
        <t-empty v-else-if="filteredRuns.length === 0" :description="t('evalOps.runs.empty')" />
        <div v-else class="eval-table-shell">
          <t-table row-key="id" :data="filteredRuns" :columns="columns" hover size="medium" @row-click="handleRowClick">
            <template #select="{ row }">
              <t-checkbox :checked="selectedRunIds.includes(row.id)" :disabled="!selectedRunIds.includes(row.id) && selectedRunIds.length >= 2"
                :aria-label="t('evalOps.runs.selectRun', { name: runTitle(row) })" @click.stop @change="toggleRun(row.id)" />
            </template>
            <template #run="{ row }">
              <div class="eval-run-cell">
                <strong>{{ runTitle(row) }}</strong>
                <span><code>{{ shortId(row.id) }}</code><template v-if="row.commit_sha"> · {{ shortId(String(row.commit_sha)) }}</template></span>
              </div>
            </template>
            <template #status="{ row }">
              <div class="eval-status-cell">
                <EvaluationStatusTag :value="String(row.status || '')" :run="row" />
                <t-progress v-if="isActiveRun(row)" :percentage="runProgress(row)" :label="false" size="small" />
              </div>
            </template>
            <template #gate="{ row }"><EvaluationStatusTag :value="gateStatus(row)" kind="gate" /></template>
            <template #quality="{ row }">{{ formatValue(qualityValue(row)) }}</template>
            <template #cost="{ row }"><span class="eval-cost-value">{{ formatRunCost(row) }}</span></template>
            <template #latency="{ row }">{{ formatLatency(latencyValue(row)) }}</template>
            <template #started_at="{ row }">{{ formatDateTime(runStartedAt(row), locale) }}</template>
          </t-table>
        </div>
      </section>
    </main>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { listEvaluationRuns, type EvaluationRun } from '@/api/evaluation'
import LightLineChart from '@/components/charts/LightLineChart.vue'
import QualityCostParetoChart, { type QualityCostPoint } from '@/components/charts/QualityCostParetoChart.vue'
import EvaluationStatusTag from './components/EvaluationStatusTag.vue'
import {
  canonicalGateStatus,
  comparableChartRuns,
  runMonetaryMetrics,
  formatDateTime,
  formatDuration,
  formatMetricValue,
  isActiveRun,
  metricValueFromRun,
  runProgress,
  runStartedAt,
  runTitle,
} from './evaluationViewModel'

const { t, locale } = useI18n()
const router = useRouter()
const runs = ref<EvaluationRun[]>([])
const total = ref(0)
const loading = ref(false)
const error = ref('')
const search = ref('')
const statusFilter = ref('')
const selectedRunIds = ref<string[]>([])
const chartRunId = ref('')
const chartRuns = computed(() => comparableChartRuns(runs.value, runs.value.find(r => r.id === chartRunId.value)))
let pollTimer: ReturnType<typeof setInterval> | null = null
let requestRevision = 0

const columns = computed(() => [
  { colKey: 'select', title: '', width: 44, align: 'center' as const },
  { colKey: 'run', title: t('evalOps.runs.columns.run'), minWidth: 230 },
  { colKey: 'status', title: t('evalOps.runs.columns.status'), width: 150 },
  { colKey: 'gate', title: t('evalOps.runs.columns.gate'), width: 120 },
  { colKey: 'quality', title: t('evalOps.runs.columns.quality'), width: 100, align: 'right' as const },
  { colKey: 'cost', title: t('evalOps.runs.columns.cost'), width: 130, align: 'right' as const },
  { colKey: 'latency', title: t('evalOps.runs.columns.latency'), width: 100, align: 'right' as const },
  { colKey: 'started_at', title: t('evalOps.runs.columns.startedAt'), width: 175 },
])

const filteredRuns = computed(() => {
  const q = search.value.trim().toLowerCase()
  if (!q) return runs.value
  return runs.value.filter((run) => [run.id, runTitle(run), run.commit_sha, run.config_fingerprint]
    .some((value) => String(value || '').toLowerCase().includes(q)))
})

const hasActiveRuns = computed(() => runs.value.some(isActiveRun))
const activeCount = computed(() => runs.value.filter(isActiveRun).length)
const passedCount = computed(() => runs.value.filter((run) => canonicalGateStatus(gateStatus(run)) === 'pass').length)
const failedGateCount = computed(() => runs.value.filter((run) => canonicalGateStatus(gateStatus(run)) === 'fail').length)

const primaryQualityLabel = computed(() => t('evalOps.metrics.names.mrr'))
const qualityRuns = computed(() => [...chartRuns.value]
  .filter((run) => qualityValue(run) !== null && runStartedAt(run))
  .sort((a, b) => new Date(runStartedAt(a)).getTime() - new Date(runStartedAt(b)).getTime()))
const qualitySeries = computed(() => [{
  key: 'quality',
  label: primaryQualityLabel.value,
  points: qualityRuns.value.map((run) => ({ timestamp: runStartedAt(run), value: qualityValue(run)! })),
}])
const paretoPoints = computed<QualityCostPoint[]>(() => chartRuns.value.flatMap((run) => {
  const quality = qualityValue(run)
  const amounts = runMonetaryMetrics(run)
  const anchor = runs.value.find(r => r.id === chartRunId.value)
  const currency = anchor ? runMonetaryMetrics(anchor) : []
  const cost = amounts.length === 1 && currency.length === 1 && amounts[0]!.currency === currency[0]!.currency ? amounts[0]!.value : null
  return quality === null || cost === null ? [] : [{ id: run.id, label: runTitle(run), quality, cost }]
}))

function gateStatus(run: EvaluationRun): string {
  const gate = run.gate
  if (gate && typeof gate === 'object' && 'status' in gate) return String((gate as { status?: unknown }).status || '')
  return String(run.gate_status || '')
}

function qualityValue(run: EvaluationRun) {
  return metricValueFromRun(run, ['mrr', 'faithfulness', 'ndcg10', 'recall'])
}
function formatRunCost(run: EvaluationRun) {
  return runMonetaryMetrics(run).map(m => formatMetricValue(m.value, m.currency, locale.value)).join(' + ') || '—'
}
function latencyValue(run: EvaluationRun) {
  return metricValueFromRun(run, ['p95_latency_ms', 'total_latency_ms', 'latency_ms'])
}
function formatValue(value: number | null) { return formatMetricValue(value, '', locale.value) }
function formatLatency(value: number | null) { return formatDuration(value, locale.value) }
function shortId(value: string) { return value.length > 12 ? value.slice(0, 12) : value }

function toggleRun(id: string) {
  selectedRunIds.value = selectedRunIds.value.includes(id)
    ? selectedRunIds.value.filter((value) => value !== id)
    : [...selectedRunIds.value, id].slice(-2)
}

function openRun(id: string) { void router.push(`/platform/evaluations/${encodeURIComponent(id)}`) }
function handleRowClick(context: any) { openRun(String(context?.row?.id || context?.id || '')) }
function openComparison() {
  if (selectedRunIds.value.length !== 2) return
  void router.push({ path: '/platform/evaluations/compare', query: { baseline: selectedRunIds.value[0], candidate: selectedRunIds.value[1] } })
}

async function loadRuns(force = false) {
  if (loading.value && !force) return
  const revision = ++requestRevision
  loading.value = true
  if (force || runs.value.length === 0) error.value = ''
  try {
    const result = await listEvaluationRuns({ limit: 100, status: statusFilter.value || undefined })
    if (revision !== requestRevision) return
    runs.value = result.items
    if (!runs.value.some(r => r.id === chartRunId.value)) chartRunId.value = runs.value[0]?.id || ''
    total.value = result.total
    selectedRunIds.value = selectedRunIds.value.filter((id) => result.items.some((run) => run.id === id))
  } catch (cause: any) {
    if (revision === requestRevision) error.value = cause?.message || t('evalOps.errors.loadRuns')
  } finally {
    if (revision === requestRevision) loading.value = false
  }
}

function startPolling() {
  stopPolling()
  pollTimer = setInterval(() => {
    if (document.visibilityState === 'visible' && hasActiveRuns.value) void loadRuns()
  }, 3000)
}
function stopPolling() { if (pollTimer) { clearInterval(pollTimer); pollTimer = null } }
function onVisibilityChange() { if (document.visibilityState === 'visible' && hasActiveRuns.value) void loadRuns() }

watch(statusFilter, () => void loadRuns(true))
onMounted(() => { void loadRuns(true); startPolling(); document.addEventListener('visibilitychange', onVisibilityChange) })
onUnmounted(() => { requestRevision += 1; stopPolling(); document.removeEventListener('visibilitychange', onVisibilityChange) })
</script>

<style scoped lang="less">
@import './eval-page.less';
.eval-runs-table-panel { overflow: hidden; }
.eval-cost-value { white-space: nowrap; font-variant-numeric: tabular-nums; }
.eval-run-cell { min-width: 0; display: grid; gap: 4px; }
.eval-run-cell strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--td-text-color-primary); }
.eval-run-cell span { color: var(--td-text-color-placeholder); font-size: 11px; }
.eval-status-cell { display: grid; gap: 7px; min-width: 110px; }
.eval-status-cell :deep(.t-progress) { width: 100px; }
</style>
