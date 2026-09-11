<template>
  <div class="eval-page eval-compare-page">
    <header class="eval-page__header" style="--wails-draggable: drag">
      <div>
        <nav class="eval-breadcrumb"><button type="button" @click="router.push('/platform/evaluations')">{{ t('evalOps.runs.title') }}</button><t-icon name="chevron-right" /><span>{{ t('evalOps.compare.title') }}</span></nav>
        <h2>{{ t('evalOps.compare.title') }}</h2>
        <p>{{ t('evalOps.compare.description') }}</p>
      </div>
      <div class="eval-page__actions" style="--wails-draggable: no-drag">
        <t-button variant="outline" :disabled="!baselineId || !candidateId" @click="swapRuns"><template #icon><t-icon name="swap" /></template>{{ t('evalOps.compare.swap') }}</t-button>
        <t-button theme="primary" :disabled="!canCompare" :loading="loading" @click="runComparison">{{ t('evalOps.compare.compare') }}</t-button>
      </div>
    </header>

    <main class="eval-page__body">
      <section class="eval-compare-picker eval-panel">
        <label><span>{{ t('evalOps.compare.baseline') }}</span><t-select v-model="baselineId" filterable clearable :placeholder="t('evalOps.compare.selectBaseline')">
          <t-option v-for="run in runs" :key="run.id" :value="run.id" :label="`${runTitle(run)} · ${shortId(run.id)}`" />
        </t-select></label>
        <span class="eval-compare-picker__arrow"><t-icon name="arrow-right" /></span>
        <label><span>{{ t('evalOps.compare.candidate') }}</span><t-select v-model="candidateId" filterable clearable :placeholder="t('evalOps.compare.selectCandidate')">
          <t-option v-for="run in runs" :key="run.id" :value="run.id" :label="`${runTitle(run)} · ${shortId(run.id)}`" />
        </t-select></label>
      </section>

      <t-alert v-if="error" theme="error" :message="error"><template #operation><t-button size="small" @click="runComparison">{{ t('evalOps.common.retry') }}</t-button></template></t-alert>
      <div v-if="loading && !comparison" class="eval-loading"><t-loading />{{ t('evalOps.compare.comparing') }}</div>

      <template v-if="comparison">
        <section class="eval-compare-runs">
          <article class="eval-panel"><span>{{ t('evalOps.compare.baseline') }}</span><strong>{{ baselineRun ? runTitle(baselineRun) : baselineId }}</strong><code>{{ baselineRun?.commit_sha || shortId(baselineId) }}</code></article>
          <article class="eval-panel"><span>{{ t('evalOps.compare.candidate') }}</span><strong>{{ candidateRun ? runTitle(candidateRun) : candidateId }}</strong><code>{{ candidateRun?.commit_sha || shortId(candidateId) }}</code></article>
        </section>

        <EvaluationGatePanel :gate="comparisonGate" />

        <section class="eval-compare-section">
          <header><h3>{{ t('evalOps.compare.metricDeltas') }}</h3><p>{{ t('evalOps.compare.metricDeltasHint') }}</p></header>
          <EvaluationMetricGrid :metrics="comparison.metrics" />
        </section>

        <section v-if="fingerprintDifferences.length" class="eval-panel eval-compare-section eval-fingerprint-diff">
          <header><h3>{{ t('evalOps.compare.fingerprintDifferences') }}</h3><span>{{ t('evalOps.compare.fingerprintWarning') }}</span></header>
          <div class="eval-table-shell">
            <t-table row-key="key" :data="fingerprintDifferences" :columns="fingerprintColumns" size="medium">
              <template #baseline="{ row }"><code>{{ compact(row.baseline) }}</code></template>
              <template #candidate="{ row }"><code>{{ compact(row.candidate) }}</code></template>
            </t-table>
          </div>
        </section>

        <section class="eval-panel eval-compare-section">
          <header><h3>{{ t('evalOps.compare.worstCases') }}</h3><span>{{ t('evalOps.compare.worstCasesHint') }}</span></header>
          <t-select v-if="worstMetrics.length" v-model="selectedWorstMetric" :aria-label="t('evalOps.compare.columns.metric')" style="max-width: 320px; margin-bottom: 16px">
            <t-option v-for="metric in worstMetrics" :key="metric" :value="metric" :label="metric" />
          </t-select>
          <t-empty v-if="worstCases.length === 0" :description="t('evalOps.compare.noWorstCases')" />
          <div v-else class="eval-table-shell">
            <t-table row-key="comparisonKey" :data="worstCases" :columns="caseColumns" hover size="medium" @row-click="openCase">
              <template #question="{ row }"><div class="eval-case-question">{{ caseQuestion(row) }}</div></template>
              <template #metric_name="{ row }">{{ row.metric_name || '—' }}</template>
              <template #baseline_value="{ row }">{{ formatMetricValue(row.baseline_value, metricDisplayUnit({name: row.metric_name || ''}), locale) }}</template>
              <template #candidate_value="{ row }">{{ formatMetricValue(row.candidate_value, metricDisplayUnit({name: row.metric_name || ''}), locale) }}</template>
              <template #regression="{ row }">{{ formatMetricValue(row.regression, metricDisplayUnit({name: row.metric_name || ''}), locale) }}</template>
            </t-table>
          </div>
        </section>
      </template>
      <t-empty v-else-if="!loading" :description="t('evalOps.compare.empty')" />
    </main>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  compareEvaluationRuns,
  listEvaluationRuns,
  type EvaluationCase,
  type EvaluationComparison,
  type EvaluationGate,
  type EvaluationRun,
} from '@/api/evaluation'
import EvaluationGatePanel from './components/EvaluationGatePanel.vue'
import EvaluationMetricGrid from './components/EvaluationMetricGrid.vue'
import { caseQuestion, formatMetricValue, metricDisplayUnit, runTitle } from './evaluationViewModel'

const route = useRoute()
const router = useRouter()
const { t, locale } = useI18n()
const runs = ref<EvaluationRun[]>([])
const baselineId = ref(typeof route.query.baseline === 'string' ? route.query.baseline : '')
const candidateId = ref(typeof route.query.candidate === 'string' ? route.query.candidate : '')
const comparison = ref<EvaluationComparison | null>(null)
const loading = ref(false)
const error = ref('')
const selectedWorstMetric = ref('')

const canCompare = computed(() => Boolean(baselineId.value && candidateId.value && baselineId.value !== candidateId.value))
const baselineRun = computed(() => comparison.value?.baseline_run || runs.value.find((run) => run.id === baselineId.value))
const candidateRun = computed(() => comparison.value?.candidate_run || runs.value.find((run) => run.id === candidateId.value))
const comparisonGate = computed<EvaluationGate>(() => comparison.value?.gate || { status: comparison.value?.status || 'unknown' })
const fingerprintDifferences = computed(() => comparison.value?.fingerprint_differences || [])
const worstMetrics = computed(() => [...new Set((comparison.value?.worst_cases || []).map(row => row.metric_name).filter((name): name is string => Boolean(name)))])
const worstCases = computed(() => (comparison.value?.worst_cases || []).filter(row => row.metric_name === selectedWorstMetric.value).map(row => ({...row, comparisonKey: `${row.id}:${row.metric_name}`})))

const fingerprintColumns = computed(() => [
  { colKey: 'key', title: t('evalOps.compare.columns.field'), width: 180 },
  { colKey: 'baseline', title: t('evalOps.compare.baseline'), minWidth: 240 },
  { colKey: 'candidate', title: t('evalOps.compare.candidate'), minWidth: 240 },
])
const caseColumns = computed(() => [
  { colKey: 'question', title: t('evalOps.runDetail.caseColumns.question'), minWidth: 360 },
  { colKey: 'metric_name', title: t('evalOps.compare.columns.metric'), width: 170 },
  { colKey: 'baseline_value', title: t('evalOps.compare.baseline'), width: 100, align: 'right' as const },
  { colKey: 'candidate_value', title: t('evalOps.compare.candidate'), width: 100, align: 'right' as const },
  { colKey: 'regression', title: t('evalOps.compare.columns.regression'), width: 100, align: 'right' as const },
])

async function loadRuns() {
  try { runs.value = (await listEvaluationRuns({ limit: 200 })).items } catch { /* selectors can still use URL ids */ }
}

async function runComparison() {
  if (!canCompare.value) return
  loading.value = true
  error.value = ''
  comparison.value = null
  try {
    comparison.value = await compareEvaluationRuns(baselineId.value, candidateId.value)
    selectedWorstMetric.value = ['answer_f1', 'rgb_answer_accuracy', 'recall'].find(metric => worstMetrics.value.includes(metric)) || worstMetrics.value[0] || ''
    await router.replace({ path: route.path, query: { baseline: baselineId.value, candidate: candidateId.value } })
  } catch (cause: any) {
    error.value = cause?.message || t('evalOps.errors.compare')
  } finally { loading.value = false }
}

function swapRuns() {
  const previous = baselineId.value
  baselineId.value = candidateId.value
  candidateId.value = previous
  if (canCompare.value) void runComparison()
}

function shortId(value: string) { return value.length > 12 ? value.slice(0, 12) : value }
function compact(value: unknown): string {
  if (typeof value === 'string') return value
  try { return JSON.stringify(value) } catch { return String(value ?? '—') }
}
function openCase(context: { row?: EvaluationCase }) {
  const item = context?.row
  if (!item?.id || !candidateId.value) return
  void router.push(`/platform/evaluations/${encodeURIComponent(candidateId.value)}/cases/${encodeURIComponent(item.id)}`)
}

onMounted(async () => {
  await loadRuns()
  if (canCompare.value) await runComparison()
})
</script>

<style scoped lang="less">
@import './eval-page.less';
.eval-compare-picker { display: grid; grid-template-columns: minmax(0, 1fr) 36px minmax(0, 1fr); gap: 14px; align-items: end; margin-bottom: 16px; }
.eval-compare-picker label { display: grid; gap: 7px; color: var(--td-text-color-secondary); font-size: 12px; }
.eval-compare-picker__arrow { display: grid; place-items: center; height: 32px; color: var(--td-text-color-placeholder); }
.eval-compare-runs { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px; margin-bottom: 16px; }
.eval-compare-runs article { display: grid; gap: 5px; }
.eval-compare-runs span { color: var(--td-text-color-placeholder); font-size: 11px; }
.eval-compare-runs strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 16px; }
.eval-compare-runs code { color: var(--td-text-color-secondary); }
.eval-compare-section { margin-top: 18px; }
.eval-compare-section > header { margin-bottom: 12px; }
.eval-compare-section > header h3 { margin: 0; font-size: 16px; }
.eval-compare-section > header p { margin: 4px 0 0; color: var(--td-text-color-secondary); font-size: 12px; }
.eval-fingerprint-diff > header span { color: var(--td-warning-color); }
.eval-fingerprint-diff code { white-space: normal; overflow-wrap: anywhere; }
.eval-case-question { max-width: 660px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
@media (max-width: 760px) { .eval-compare-picker { grid-template-columns: 1fr; } .eval-compare-picker__arrow { transform: rotate(90deg); } .eval-compare-runs { grid-template-columns: 1fr; } }
</style>
