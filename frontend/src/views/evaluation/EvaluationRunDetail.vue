<template>
  <div class="eval-page eval-run-detail">
    <header class="eval-page__header" style="--wails-draggable: drag">
      <div>
        <nav class="eval-breadcrumb">
          <button type="button" @click="router.push('/platform/evaluations')">{{ t('evalOps.runs.title') }}</button>
          <t-icon name="chevron-right" />
          <span>{{ run ? runTitle(run) : route.params.runId }}</span>
        </nav>
        <div class="eval-page__title-row">
          <h2>{{ run ? runTitle(run) : t('evalOps.runDetail.title') }}</h2>
          <EvaluationStatusTag v-if="run" :value="String(run.status || '')" :run="run" />
          <EvaluationStatusTag v-if="gate" :value="String(gate.status || '')" kind="gate" />
        </div>
        <p v-if="run">{{ run.id }}<template v-if="run.commit_sha"> · {{ t('evalOps.runDetail.commit') }} {{ run.commit_sha }}</template></p>
      </div>
      <div class="eval-page__actions" style="--wails-draggable: no-drag">
        <t-button v-if="gate?.baseline_run_id" variant="outline" @click="compareWithBaseline">
          <template #icon><t-icon name="git-compare" /></template>{{ t('evalOps.runDetail.compareBaseline') }}
        </t-button>
        <t-tooltip :content="t('evalOps.common.refresh')">
          <t-button shape="square" variant="text" :loading="loading" @click="loadAll(true)">
            <template #icon><t-icon name="refresh" /></template>
          </t-button>
        </t-tooltip>
      </div>
    </header>

    <main class="eval-page__body">
      <t-alert v-if="error" theme="error" :message="error">
        <template #operation><t-button size="small" @click="loadAll(true)">{{ t('evalOps.common.retry') }}</t-button></template>
      </t-alert>
      <div v-if="loading && !run" class="eval-loading"><t-loading />{{ t('evalOps.common.loading') }}</div>
      <template v-else-if="run">
        <section class="eval-run-meta">
          <div><span>{{ t('evalOps.runDetail.benchmark') }}</span><strong>{{ run.benchmark_name || run.dataset_id || '—' }}</strong></div>
          <div><span>{{ t('evalOps.runDetail.startedAt') }}</span><strong>{{ formatDateTime(runStartedAt(run), locale) }}</strong></div>
          <div><span>{{ t('evalOps.runDetail.completedAt') }}</span><strong>{{ formatDateTime(runCompletedAt(run), locale) }}</strong></div>
          <div><span>{{ t('evalOps.runDetail.fingerprint') }}</span><strong><code>{{ run.config_fingerprint || '—' }}</code></strong></div>
        </section>
        <div v-if="isActiveRun(run)" class="eval-run-progress">
          <div><span>{{ t('evalOps.runDetail.progress') }}</span><strong>{{ runProgress(run) }}%</strong></div>
          <t-progress :percentage="runProgress(run)" :label="false" />
        </div>
        <t-alert v-if="run.error_message || run.err_msg" theme="error" :message="String(run.error_message || run.err_msg)" class="eval-run-error" />

        <t-tabs v-model="activeTab" class="eval-detail-tabs">
          <t-tab-panel value="overview" :label="t('evalOps.runDetail.tabs.overview')" />
          <t-tab-panel value="cases" :label="`${t('evalOps.runDetail.tabs.cases')} (${casesTotal})`" />
          <t-tab-panel value="fingerprint" :label="t('evalOps.runDetail.tabs.fingerprint')" />
          <t-tab-panel value="artifacts" :label="t('evalOps.runDetail.tabs.artifacts')" />
        </t-tabs>

        <div v-if="activeTab === 'overview'" class="eval-detail-tab-body">
          <EvaluationGatePanel :gate="gate" />
          <EvaluationMetricGrid :metrics="displayMetrics" />
        </div>

        <div v-else-if="activeTab === 'cases'" class="eval-panel eval-cases-panel">
          <div class="eval-toolbar">
            <t-input v-model="caseSearch" clearable :placeholder="t('evalOps.runDetail.searchCases')" class="eval-toolbar__search">
              <template #prefix-icon><t-icon name="search" /></template>
            </t-input>
            <t-select v-model="caseClassFilter" class="eval-toolbar__select">
              <t-option value="" :label="t('evalOps.runDetail.allCases')" />
              <t-option value="passed" :label="t('evalOps.case.classification.passed')" />
              <t-option value="regressed" :label="t('evalOps.case.classification.regressed')" />
              <t-option value="failed" :label="t('evalOps.case.classification.failed')" />
              <t-option value="inconclusive" :label="t('evalOps.case.classification.inconclusive')" />
            </t-select>
            <t-button variant="text" :loading="casesLoading" @click="loadCases(true)"><template #icon><t-icon name="refresh" /></template></t-button>
          </div>
          <div v-if="casesLoading && cases.length === 0" class="eval-loading"><t-loading />{{ t('evalOps.common.loading') }}</div>
          <t-empty v-else-if="filteredCases.length === 0" :description="t('evalOps.runDetail.noCases')" />
          <div v-else class="eval-table-shell">
            <t-table row-key="id" :data="filteredCases" :columns="caseColumns" hover size="medium" @row-click="openCaseFromRow">
              <template #index="{ row }"><span class="eval-case-index">#{{ row.index ?? row.ordinal ?? '—' }}</span></template>
              <template #question="{ row }"><div class="eval-case-question" :title="caseQuestion(row)">{{ caseQuestion(row) }}</div></template>
              <template #classification="{ row }"><t-tag size="small" variant="light" :theme="caseTheme(row)">{{ caseClassLabel(row) }}</t-tag></template>
              <template #quality="{ row }">{{ formatMetricValue(caseQuality(row), '', locale) }}</template>
              <template #cost="{ row }">{{ caseCost(row) }}</template>
              <template #latency="{ row }">{{ formatDuration(row.total_latency_ms, locale) }}</template>
            </t-table>
          </div>
          <t-pagination v-if="casesTotal > casePageSize" v-model="casePage" :page-size="casePageSize" :total="casesTotal" size="small" class="eval-case-pagination" @change="loadCases(true)" />
        </div>

        <div v-else-if="activeTab === 'fingerprint'" class="eval-fingerprint-grid">
          <section class="eval-panel"><header><h3>{{ t('evalOps.runDetail.executionEvidence') }}</h3></header><pre class="eval-code">{{ pretty({run_id: run.id, attempt: run.attempt, completed_cases: run.completed_cases, failed_cases: run.failed_cases, budget_usage: run.budget_usage, budget_currency: (run.config_snapshot?.budget as Record<string, unknown> | undefined)?.currency, environment: run.environment}) }}</pre></section>
          <section class="eval-panel"><header><h3>{{ t('evalOps.runDetail.configSnapshot') }}</h3></header><pre class="eval-code">{{ pretty(run.config_snapshot) }}</pre></section>
          <section class="eval-panel"><header><h3>{{ t('evalOps.runDetail.environment') }}</h3></header><pre class="eval-code">{{ pretty(run.environment) }}</pre></section>
          <section class="eval-panel eval-fingerprint-fields">
            <header><h3>{{ t('evalOps.runDetail.fingerprint') }}</h3></header>
            <dl>
              <div><dt>config</dt><dd>{{ run.config_fingerprint || '—' }}</dd></div>
              <div><dt>dataset</dt><dd>{{ run.dataset_hash || '—' }}</dd></div>
              <div><dt>fixture</dt><dd>{{ run.fixture_hash || '—' }}</dd></div>
              <div><dt>image</dt><dd>{{ run.image_ref || '—' }}</dd></div>
            </dl>
          </section>
        </div>

        <div v-else class="eval-panel">
          <t-empty v-if="artifacts.length === 0" :description="t('evalOps.runDetail.noArtifacts')" />
          <div v-else class="eval-artifact-list">
            <a v-for="artifact in artifacts" :key="artifact.url || artifact.name" :href="artifact.url" target="_blank" rel="noopener noreferrer">
              <t-icon name="file-download" /><span>{{ artifact.name || artifact.type || artifact.url }}</span><t-icon name="link" />
            </a>
          </div>
        </div>
      </template>
    </main>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  getEvaluationRun,
  listEvaluationCases,
  type EvaluationCase,
  type EvaluationGate,
  type EvaluationMetrics,
  type EvaluationRun,
} from '@/api/evaluation'
import EvaluationStatusTag from './components/EvaluationStatusTag.vue'
import EvaluationGatePanel from './components/EvaluationGatePanel.vue'
import EvaluationMetricGrid from './components/EvaluationMetricGrid.vue'
import {
  caseQuestion,
  flattenMetrics,
  monetaryMetrics,
  formatDateTime,
  formatDuration,
  formatMetricValue,
  isActiveRun,
  runCompletedAt,
  runProgress,
  runStartedAt,
  runTitle,
} from './evaluationViewModel'

const route = useRoute()
const router = useRouter()
const { t, te, locale } = useI18n()
const runId = computed(() => String(route.params.runId || ''))
const run = ref<EvaluationRun | null>(null)
const metrics = ref<EvaluationMetrics>()
const gate = ref<EvaluationGate | null>(null)
const loading = ref(false)
const error = ref('')
const activeTab = ref(typeof route.query.tab === 'string' ? route.query.tab : 'overview')
const cases = ref<EvaluationCase[]>([])
const casesTotal = ref(0)
const casesLoading = ref(false)
const caseSearch = ref('')
const caseClassFilter = ref('')
const casePage = ref(1)
const casePageSize = 50
let revision = 0
let pollTimer: ReturnType<typeof setInterval> | null = null

const displayMetrics = computed(() => metrics.value || run.value?.summary || run.value?.summary_snapshot as EvaluationMetrics)
const artifacts = computed(() => Array.isArray(run.value?.artifacts)
  ? run.value!.artifacts as Array<{ name?: string; type?: string; url: string }>
  : [])

const caseColumns = computed(() => [
  { colKey: 'index', title: '#', width: 58 },
  { colKey: 'question', title: t('evalOps.runDetail.caseColumns.question'), minWidth: 300 },
  { colKey: 'classification', title: t('evalOps.runDetail.caseColumns.classification'), width: 128 },
  { colKey: 'quality', title: t('evalOps.runDetail.caseColumns.quality'), width: 100, align: 'right' as const },
  { colKey: 'cost', title: t('evalOps.runDetail.caseColumns.cost'), width: 100, align: 'right' as const },
  { colKey: 'latency', title: t('evalOps.runDetail.caseColumns.latency'), width: 100, align: 'right' as const },
])

const filteredCases = computed(() => {
  const q = caseSearch.value.trim().toLowerCase()
  return cases.value.filter((item) => {
    if (caseClassFilter.value && String(item.classification || item.status || '').toLowerCase() !== caseClassFilter.value) return false
    return !q || caseQuestion(item).toLowerCase().includes(q) || item.id.toLowerCase().includes(q)
  })
})

async function loadRun(silent = false) {
  const current = ++revision
  if (!silent) loading.value = true
  error.value = ''
  try {
    const detail = await getEvaluationRun(runId.value)
    if (current !== revision) return
    run.value = detail.run
    metrics.value = detail.metrics
    gate.value = detail.gate || null
  } catch (cause: any) {
    if (current === revision) error.value = cause?.message || t('evalOps.errors.loadRun')
  } finally {
    if (current === revision) loading.value = false
  }
}

async function loadCases(reset = false) {
  if (casesLoading.value && !reset) return
  casesLoading.value = true
  try {
    const result = await listEvaluationCases(runId.value, { limit: casePageSize, offset: (casePage.value - 1) * casePageSize })
    cases.value = result.items
    casesTotal.value = result.total
  } catch (cause: any) {
    error.value = cause?.message || t('evalOps.errors.loadCases')
  } finally { casesLoading.value = false }
}

async function loadAll(force = false) {
  await Promise.all([loadRun(!force), loadCases(force)])
}

function compareWithBaseline() {
  if (!gate.value?.baseline_run_id) return
  void router.push({ path: '/platform/evaluations/compare', query: { baseline: gate.value.baseline_run_id, candidate: runId.value } })
}

function openCaseFromRow(context: any) {
  const id = String(context?.row?.id || context?.id || '')
  if (id) void router.push(`/platform/evaluations/${encodeURIComponent(runId.value)}/cases/${encodeURIComponent(id)}`)
}

function caseClass(item: EvaluationCase): string { return String(item.classification || item.status || 'unknown').toLowerCase() }
function caseClassLabel(item: EvaluationCase): string {
  const value = caseClass(item)
  const key = `evalOps.case.classification.${value}`
  return te(key) ? t(key) : value
}
function caseTheme(item: EvaluationCase): 'success' | 'danger' | 'warning' | 'default' {
  const value = caseClass(item)
  if (value === 'passed' || value === 'pass' || value === 'success') return 'success'
  if (value === 'failed' || value === 'regressed') return 'danger'
  if (value === 'inconclusive') return 'warning'
  return 'default'
}

function caseQuality(item: EvaluationCase): number | null {
  return flattenMetrics(item.metrics).find((metric) => ['faithfulness', 'correctness', 'mrr'].includes(metric.name))?.value ?? null
}
function caseCost(item: EvaluationCase): string {
  return monetaryMetrics(item.metrics).map(m => formatMetricValue(m.value, m.currency, locale.value)).join(' + ') || '—'
}
function pretty(value: unknown): string {
  if (value === undefined || value === null) return t('evalOps.common.notAvailable')
  try { return JSON.stringify(value, null, 2) } catch { return String(value) }
}

function startPolling() {
  pollTimer = setInterval(() => {
    if (document.visibilityState === 'visible' && run.value && isActiveRun(run.value)) void loadRun(true)
  }, 2500)
}

watch(activeTab, (tab) => {
  const query = { ...route.query, tab }
  void router.replace({ path: route.path, query })
  if (tab === 'cases' && cases.value.length === 0) void loadCases()
})

onMounted(() => { void loadAll(); startPolling() })
onUnmounted(() => { revision += 1; if (pollTimer) clearInterval(pollTimer) })
</script>

<style scoped lang="less">
@import './eval-page.less';
.eval-run-meta { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 1px; overflow: hidden; margin-bottom: 14px; border: 1px solid var(--td-component-stroke); border-radius: 10px; background: var(--td-component-stroke); }
.eval-run-meta > div { min-width: 0; padding: 13px 15px; background: var(--td-bg-color-container); }
.eval-run-meta span { display: block; color: var(--td-text-color-placeholder); font-size: 11px; }
.eval-run-meta strong { display: block; margin-top: 5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--td-text-color-primary); font-size: 13px; }
.eval-run-progress { display: grid; grid-template-columns: 180px 1fr; align-items: center; gap: 18px; margin-bottom: 14px; padding: 12px 15px; border-radius: 9px; background: var(--td-brand-color-light); }
.eval-run-progress > div { display: flex; justify-content: space-between; gap: 10px; color: var(--td-brand-color); font-size: 12px; }
.eval-run-error { margin-bottom: 14px; }
.eval-detail-tabs { margin-top: 14px; }
.eval-detail-tab-body { display: grid; gap: 16px; padding-top: 16px; }
.eval-cases-panel { margin-top: 16px; }
.eval-case-question { max-width: 560px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.eval-case-index { color: var(--td-text-color-placeholder); font-variant-numeric: tabular-nums; }
.eval-case-pagination { margin-top: 14px; justify-content: flex-end; }
.eval-fingerprint-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 16px; padding-top: 16px; }
.eval-fingerprint-fields { grid-column: 1 / -1; }
.eval-fingerprint-fields dl { display: grid; gap: 8px; margin: 0; }
.eval-fingerprint-fields dl > div { display: grid; grid-template-columns: 120px minmax(0, 1fr); gap: 12px; padding: 8px 0; border-bottom: 1px solid var(--td-component-stroke); }
.eval-fingerprint-fields dt { color: var(--td-text-color-placeholder); }
.eval-fingerprint-fields dd { margin: 0; overflow-wrap: anywhere; color: var(--td-text-color-primary); font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
.eval-artifact-list { display: grid; gap: 8px; }
.eval-artifact-list a { display: grid; grid-template-columns: auto 1fr auto; gap: 9px; align-items: center; padding: 11px 12px; border: 1px solid var(--td-component-stroke); border-radius: 8px; color: var(--td-text-color-primary); text-decoration: none; }
.eval-artifact-list a:hover { border-color: var(--td-brand-color); color: var(--td-brand-color); }
@media (max-width: 1050px) { .eval-run-meta { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (max-width: 720px) { .eval-run-meta, .eval-fingerprint-grid { grid-template-columns: 1fr; } .eval-run-progress { grid-template-columns: 1fr; } }
</style>
