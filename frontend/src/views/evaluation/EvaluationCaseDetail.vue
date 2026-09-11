<template>
  <div class="eval-page eval-case-detail">
    <header class="eval-page__header" style="--wails-draggable: drag">
      <div>
        <nav class="eval-breadcrumb">
          <button type="button" @click="router.push('/platform/evaluations')">{{ t('evalOps.runs.title') }}</button>
          <t-icon name="chevron-right" />
          <button type="button" @click="router.push(`/platform/evaluations/${encodeURIComponent(runId)}`)">{{ runId }}</button>
          <t-icon name="chevron-right" />
          <span>{{ caseId }}</span>
        </nav>
        <div class="eval-page__title-row">
          <h2>{{ t('evalOps.case.title') }} #{{ item?.index ?? item?.ordinal ?? caseId }}</h2>
          <t-tag v-if="item" size="small" variant="light" :theme="classificationTheme">{{ classificationLabel }}</t-tag>
        </div>
        <p>{{ t('evalOps.case.description') }}</p>
      </div>
      <div class="eval-page__actions" style="--wails-draggable: no-drag">
        <t-button shape="square" variant="text" :loading="loading" @click="load"><template #icon><t-icon name="refresh" /></template></t-button>
      </div>
    </header>

    <main class="eval-page__body">
      <t-alert v-if="error" theme="error" :message="error"><template #operation><t-button size="small" @click="load">{{ t('evalOps.common.retry') }}</t-button></template></t-alert>
      <div v-if="loading && !item" class="eval-loading"><t-loading />{{ t('evalOps.common.loading') }}</div>
      <template v-else-if="item">
        <section class="eval-case-answer-grid">
          <article class="eval-panel eval-case-question-card">
            <header><h3>{{ t('evalOps.case.question') }}</h3><span><code>{{ item.id }}</code></span></header>
            <p>{{ caseQuestion(item) }}</p>
          </article>
          <article class="eval-panel">
            <header><h3>{{ t('evalOps.case.referenceAnswer') }}</h3></header>
            <pre>{{ caseReferenceAnswer(item) || t('evalOps.common.notAvailable') }}</pre>
          </article>
          <article class="eval-panel">
            <header><h3>{{ t('evalOps.case.generatedAnswer') }}</h3></header>
            <pre>{{ caseAnswer(item) || t('evalOps.common.notAvailable') }}</pre>
          </article>
        </section>

        <t-alert v-if="item.error_message" theme="error" :message="item.error_message" class="eval-case-error" />

        <section class="eval-case-section eval-panel">
          <header><h3>{{ t('evalOps.case.retrievalEvidence') }}</h3></header>
          <details v-for="evidence in retrievedEvidence" :key="evidence.id">
            <summary>{{ evidence.id }} · {{ evidence.score }}</summary>
            <pre style="white-space: pre-wrap; overflow-wrap: anywhere">{{ evidence.content }}</pre>
          </details>
          <t-empty v-if="retrievedEvidence.length === 0" :description="t('evalOps.common.notAvailable')" />
        </section>

        <section class="eval-case-section">
          <header><div><h3>{{ t('evalOps.case.metricsTitle') }}</h3><p>{{ t('evalOps.case.metricsHint') }}</p></div></header>
          <EvaluationMetricGrid :metrics="displayMetrics" />
        </section>

        <section class="eval-case-section eval-panel">
          <header><div><h3>{{ t('evalOps.case.pipelineTitle') }}</h3><p>{{ t('evalOps.case.pipelineHint') }}</p></div></header>
          <EvaluationStageTimeline :stages="stages" />
        </section>

        <section class="eval-case-section eval-panel">
          <header><div><h3>{{ t('evalOps.case.callsTitle') }}</h3><p>{{ t('evalOps.case.callsHint') }}</p></div></header>
          <t-empty v-if="calls.length === 0" :description="t('evalOps.case.noCalls')" />
          <div v-else class="eval-table-shell">
            <t-table row-key="id" :data="calls" :columns="callColumns" size="medium" hover>
              <template #created_at="{ row }">{{ formatDateTime(row.created_at, locale) }}</template>
              <template #model="{ row }"><div class="eval-call-model"><strong>{{ row.model_name || row.model || row.model_id || '—' }}</strong><span>{{ row.provider || row.model_type || '—' }}</span></div></template>
              <template #purpose="{ row }">{{ purposeLabel(row.purpose) }}</template>
              <template #tokens="{ row }"><span class="eval-call-tokens">{{ number(modelCallTokenTotal(row)) }}</span></template>
              <template #cache_status="{ row }"><t-tag size="small" variant="light" :theme="cacheTheme(row.cache_status)">{{ cacheLabel(row.cache_status) }}</t-tag></template>
              <template #estimated_cost="{ row }">{{ formatMetricValue(row.estimated_cost, row.currency || 'USD', locale) }}</template>
              <template #latency_ms="{ row }">{{ formatDuration(row.latency_ms, locale) }}</template>
              <template #status="{ row }"><t-tag size="small" variant="light" :theme="callStatusTheme(row.status)">{{ row.status || row.error_type || '—' }}</t-tag></template>
            </t-table>
          </div>
        </section>
      </template>
    </main>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  getEvaluationCase,
  type EvaluationCase,
  type EvaluationMetrics,
  type EvaluationStage,
  type ModelCallLedgerRow,
} from '@/api/evaluation'
import EvaluationMetricGrid from './components/EvaluationMetricGrid.vue'
import EvaluationStageTimeline from './components/EvaluationStageTimeline.vue'
import { modelCallTokenTotal } from '../settings/model/modelUsageState'
import {
  canonicalCacheStatus,
  caseAnswer,
  caseQuestion,
  caseReferenceAnswer,
  formatDateTime,
  formatDuration,
  formatMetricValue,
} from './evaluationViewModel'

const route = useRoute()
const router = useRouter()
const { t, te, locale } = useI18n()
const runId = String(route.params.runId || '')
const caseId = String(route.params.caseId || '')
const item = ref<EvaluationCase | null>(null)
const stages = ref<EvaluationStage[]>([])
const metrics = ref<EvaluationMetrics>()
const calls = ref<ModelCallLedgerRow[]>([])
const loading = ref(false)
const error = ref('')

const displayMetrics = computed(() => metrics.value || item.value?.metrics)
const retrievedEvidence = computed(() => {
  const generation = [...stages.value].filter(s => s.stage_name === 'generation' && s.status === 'succeeded')
    .sort((a,b) => Number(b.attempt || 0)-Number(a.attempt || 0))[0]
  const snapshot = generation?.output_snapshot as Record<string, unknown> | undefined
  const evidence = snapshot?.merge_result
  return Array.isArray(evidence) ? evidence.map((r: Record<string, unknown>) => ({
    id: String(r.id || ''), content: String(r.content || ''), score: r.score,
  })) : []
})
const classification = computed(() => String(item.value?.classification || item.value?.status || 'unknown').toLowerCase())
const classificationLabel = computed(() => {
  const key = `evalOps.case.classification.${classification.value}`
  return te(key) ? t(key) : classification.value
})
const classificationTheme = computed<'success' | 'danger' | 'warning' | 'default'>(() => {
  if (['passed', 'pass', 'success'].includes(classification.value)) return 'success'
  if (['failed', 'regressed'].includes(classification.value)) return 'danger'
  if (classification.value === 'inconclusive') return 'warning'
  return 'default'
})

const callColumns = computed(() => [
  { colKey: 'created_at', title: t('evalOps.ledger.columns.time'), width: 165 },
  { colKey: 'model', title: t('evalOps.ledger.columns.model'), minWidth: 180 },
  { colKey: 'purpose', title: t('evalOps.ledger.columns.purpose'), width: 120 },
  { colKey: 'tokens', title: t('evalOps.ledger.columns.tokens'), width: 90, align: 'right' as const },
  { colKey: 'cache_status', title: t('evalOps.ledger.columns.cache'), width: 110 },
  { colKey: 'estimated_cost', title: t('evalOps.ledger.columns.cost'), width: 100, align: 'right' as const },
  { colKey: 'latency_ms', title: t('evalOps.ledger.columns.latency'), width: 100, align: 'right' as const },
  { colKey: 'status', title: t('evalOps.ledger.columns.status'), width: 100 },
])

async function load() {
  loading.value = true
  error.value = ''
  try {
    const detail = await getEvaluationCase(runId, caseId)
    item.value = detail.case
    stages.value = detail.stages || []
    metrics.value = detail.metrics
    calls.value = detail.calls || []
  } catch (cause: any) {
    error.value = cause?.message || t('evalOps.errors.loadCase')
  } finally { loading.value = false }
}

function cacheLabel(value: unknown): string {
  const status = canonicalCacheStatus(value)
  return t(`evalOps.cache.${status}`)
}
function cacheTheme(value: unknown): 'success' | 'warning' | 'default' | 'primary' {
  const status = canonicalCacheStatus(value)
  if (status === 'hit') return 'success'
  if (status === 'partial') return 'primary'
  if (status === 'miss') return 'warning'
  return 'default'
}
function purposeLabel(value: unknown): string {
  const purpose = String(value || 'unknown').toLowerCase().replace(/[.@/\s-]+/g, '_')
  const key = `evalOps.purposes.${purpose}`
  return te(key) ? t(key) : purpose
}
function callStatusTheme(value: unknown): 'success' | 'danger' | 'default' {
  const status = String(value || '').toLowerCase()
  if (status === 'success' || status === 'ok' || status === 'completed') return 'success'
  if (status === 'failed' || status === 'error') return 'danger'
  return 'default'
}
function number(value: unknown): string {
  if (value === null || value === undefined) return '—'
  return new Intl.NumberFormat(locale.value, { notation: 'compact', maximumFractionDigits: 1 }).format(Number(value || 0))
}

onMounted(load)
</script>

<style scoped lang="less">
@import './eval-page.less';
.eval-case-answer-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px; }
.eval-case-question-card { grid-column: 1 / -1; }
.eval-case-answer-grid article > p { margin: 0; color: var(--td-text-color-primary); font-size: 15px; line-height: 1.65; }
.eval-case-answer-grid pre { margin: 0; max-height: 280px; overflow: auto; color: var(--td-text-color-primary); white-space: pre-wrap; word-break: break-word; font-family: inherit; font-size: 13px; line-height: 1.65; }
.eval-case-error { margin-top: 14px; }
.eval-case-section { margin-top: 18px; }
.eval-case-section > header { margin-bottom: 13px; }
.eval-case-section > header h3 { margin: 0; font-size: 16px; }
.eval-case-section > header p { margin: 4px 0 0; color: var(--td-text-color-secondary); font-size: 12px; }
.eval-call-model { display: grid; gap: 2px; }
.eval-call-model strong { color: var(--td-text-color-primary); }
.eval-call-model span { color: var(--td-text-color-placeholder); font-size: 10px; }
.eval-call-tokens { font-variant-numeric: tabular-nums; }
@media (max-width: 860px) { .eval-case-answer-grid { grid-template-columns: 1fr; } }
</style>
