import type {
  EvaluationCase,
  EvaluationGateStatus,
  EvaluationMetricValue,
  EvaluationMetrics,
  EvaluationRun,
  EvaluationStage,
  ModelCallCacheStatus,
  ModelCallTimeSeriesPoint,
} from '@/api/evaluation'

export type CanonicalRunStatus =
  | 'pending'
  | 'running'
  | 'success'
  | 'failed'
  | 'cancelled'
  | 'unknown'

export type CanonicalGateStatus = 'pass' | 'fail' | 'inconclusive' | 'unknown'
export type MetricCategory = 'retrieval' | 'answer' | 'cost' | 'latency' | 'other'

export interface MetricDisplayItem {
  name: string
  value: number | null
  unit?: string
  category: MetricCategory
  baselineValue?: number | null
  delta?: number | null
  ciLow?: number | null
  ciHigh?: number | null
  direction?: string
  status?: string
  version?: string
  raw?: unknown
}

export interface ChartPoint {
  timestamp: string
  label: string
  value: number
}

const SUCCESS_STATUSES = new Set(['success', 'succeeded', 'completed', 'complete', 'passed'])
const FAILED_STATUSES = new Set(['failed', 'error', 'errored'])
const RUNNING_STATUSES = new Set(['running', 'in_progress', 'processing'])
const PENDING_STATUSES = new Set(['pending', 'queued', 'waiting'])
const CANCELLED_STATUSES = new Set(['cancelled', 'canceled', 'aborted'])

const RETRIEVAL_METRICS = [
  'hit_rate', 'hitrate', 'precision', 'recall', 'recall_at_k', 'mrr', 'map',
  'ndcg', 'ndcg3', 'ndcg10', 'context_coverage', 'context_coverage_rate',
]
const ANSWER_METRICS = [
	'answer_em', 'answer_f1', 'rgb_answer_accuracy',
  'correctness', 'answer_correctness', 'relevance', 'answer_relevance',
  'faithfulness', 'bleu', 'bleu1', 'bleu2', 'bleu4', 'rouge', 'rouge1',
  'rouge2', 'rougel',
]
const COST_METRICS = [
  'cost', 'estimated_cost', 'total_cost', 'prompt_tokens', 'completion_tokens',
  'total_tokens', 'cache_read_tokens', 'cache_write_tokens', 'embedding_calls',
  'embedding_count', 'rerank_calls', 'rerank_count',
]
const LATENCY_METRICS = [
  'latency', 'latency_ms', 'total_latency', 'total_latency_ms', 'p50', 'p95',
  'p50_latency_ms', 'p95_latency_ms', 'retrieval_latency_ms',
  'rerank_latency_ms', 'generation_latency_ms', 'judge_latency_ms',
]

const CATEGORY_KEYS = new Set([
  'retrieval', 'retrieval_metrics', 'answer', 'answer_metrics', 'generation',
  'generation_metrics', 'quality', 'quality_metrics', 'answer_quality', 'cost', 'cost_metrics',
  'usage', 'latency', 'latency_metrics', 'metrics', 'summary',
])

export function canonicalRunStatus(status: unknown): CanonicalRunStatus {
  const normalized = String(status ?? '').trim().toLowerCase()
  if (SUCCESS_STATUSES.has(normalized)) return 'success'
  if (FAILED_STATUSES.has(normalized)) return 'failed'
  if (RUNNING_STATUSES.has(normalized)) return 'running'
  if (PENDING_STATUSES.has(normalized)) return 'pending'
  if (CANCELLED_STATUSES.has(normalized)) return 'cancelled'
  return 'unknown'
}

export function canonicalGateStatus(status: EvaluationGateStatus | unknown): CanonicalGateStatus {
  const normalized = String(status ?? '').trim().toLowerCase()
  if (normalized === 'pass' || normalized === 'passed' || normalized === 'success') return 'pass'
  if (normalized === 'fail' || normalized === 'failed' || normalized === 'failure') return 'fail'
  if (normalized === 'inconclusive' || normalized === 'review' || normalized === 'needs_review') {
    return 'inconclusive'
  }
  return 'unknown'
}

export function isActiveRun(run: EvaluationRun): boolean {
  const status = canonicalRunStatus(run.status)
  return status === 'pending' || status === 'running'
}

export function runProgress(run: EvaluationRun): number {
  if (typeof run.progress === 'number' && Number.isFinite(run.progress)) {
    return clampPercent(run.progress)
  }
  if (run.progress && typeof run.progress === 'object') {
    if (typeof run.progress.percent === 'number') return clampPercent(run.progress.percent)
    const completed = finiteNumber(run.progress.finished ?? run.progress.completed)
    const total = finiteNumber(run.progress.total)
    if (completed !== null && total !== null && total > 0) return clampPercent((completed / total) * 100)
  }
  const finished = finiteNumber(run.finished)
  const total = finiteNumber(run.total)
  if (finished !== null && total !== null && total > 0) return clampPercent((finished / total) * 100)
  const durableFinished = (finiteNumber(run.completed_cases) || 0)
    + (finiteNumber(run.failed_cases) || 0)
    + (finiteNumber(run.skipped_cases) || 0)
  const durableTotal = finiteNumber(run.total_cases)
  if (durableTotal !== null && durableTotal > 0) return clampPercent((durableFinished / durableTotal) * 100)
  return canonicalRunStatus(run.status) === 'success' ? 100 : 0
}

function clampPercent(value: number): number {
  return Math.max(0, Math.min(100, Math.round(value * 10) / 10))
}

export function runTitle(run: EvaluationRun): string {
  return String(run.name || run.benchmark_name || run.dataset_id || run.id)
}

export function runStartedAt(run: EvaluationRun): string {
  return String(run.started_at || run.start_time || run.created_at || '')
}

export function runCompletedAt(run: EvaluationRun): string {
  return String(run.completed_at || run.finished_at || run.updated_at || '')
}

export function metricCategory(name: string, hintedCategory?: string): MetricCategory {
  const normalized = normalizeMetricName(name)
  const hint = normalizeMetricName(hintedCategory || '')
  if (hint.includes('retriev')) return 'retrieval'
  if (hint.includes('answer') || hint.includes('generation') || hint.includes('quality')) return 'answer'
  if (hint.includes('cost') || hint.includes('usage') || hint.includes('token')) return 'cost'
  if (hint.includes('latency') || hint.includes('duration')) return 'latency'
  if (RETRIEVAL_METRICS.some((key) => normalized === key || normalized.startsWith(`${key}_`))) return 'retrieval'
  if (ANSWER_METRICS.some((key) => normalized === key || normalized.startsWith(`${key}_`))) return 'answer'
  if (COST_METRICS.some((key) => normalized === key || normalized.startsWith(`${key}_`))) return 'cost'
  if (LATENCY_METRICS.some((key) => normalized === key || normalized.startsWith(`${key}_`))) return 'latency'
  if (normalized.includes('token') || normalized.includes('cost')) return 'cost'
  if (normalized.includes('latency') || normalized.includes('duration')) return 'latency'
  return 'other'
}

export function normalizeMetricName(value: string): string {
  return value
    .trim()
    .replace(/([a-z0-9])([A-Z])/g, '$1_$2')
    .replace(/[.@/\s-]+/g, '_')
    .replace(/_+/g, '_')
    .replace(/^_|_$/g, '')
    .toLowerCase()
}

function finiteNumber(value: unknown): number | null {
  if (typeof value === 'number' && Number.isFinite(value)) return value
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value)
    if (Number.isFinite(parsed)) return parsed
  }
  return null
}

function isMetricObject(value: Record<string, unknown>): boolean {
	return typeof value.name === 'string'
		|| typeof value.metric === 'string'
		|| typeof value.metric_name === 'string'
    || typeof value.key === 'string'
    || 'value' in value
}

function metricFromObject(value: EvaluationMetricValue, fallbackName = ''): MetricDisplayItem | null {
  const name = String(value.name || value.metric || value.metric_name || value.key || fallbackName)
  if (!name) return null
  return {
    name: normalizeMetricName(name),
    value: finiteNumber(value.value),
    unit: typeof value.unit === 'string' ? value.unit : undefined,
    category: metricCategory(name, value.category),
    baselineValue: finiteNumber(value.baseline_value),
    delta: finiteNumber(value.delta),
    ciLow: finiteNumber(value.ci_low),
    ciHigh: finiteNumber(value.ci_high),
    direction: typeof (value.direction || value.comparator) === 'string'
      ? String(value.direction || value.comparator)
      : undefined,
    status: typeof value.status === 'string' ? value.status : undefined,
    version: typeof (value.version || value.metric_version) === 'string'
      ? String(value.version || value.metric_version)
      : undefined,
    raw: value,
  }
}

function flattenMetricObject(
  value: Record<string, unknown>,
  prefix = '',
  hintedCategory = '',
  out: MetricDisplayItem[] = [],
): MetricDisplayItem[] {
  if (isMetricObject(value)) {
    const item = metricFromObject(value as EvaluationMetricValue, prefix)
    if (item) out.push(item)
    return out
  }

  for (const [key, child] of Object.entries(value)) {
    const normalizedKey = normalizeMetricName(key)
    const nextHint = CATEGORY_KEYS.has(normalizedKey) ? normalizedKey : hintedCategory
    const nextPrefix = CATEGORY_KEYS.has(normalizedKey) ? '' : (prefix ? `${prefix}_${key}` : key)
    const scalar = finiteNumber(child)
    if (scalar !== null) {
      const metricName = nextPrefix || key
      out.push({
        name: normalizeMetricName(metricName),
        value: scalar,
        category: metricCategory(metricName, nextHint),
        raw: child,
      })
      continue
    }
    if (Array.isArray(child)) {
      for (const entry of child) {
        if (entry && typeof entry === 'object') {
          const item = metricFromObject(entry as EvaluationMetricValue, nextPrefix)
          if (item) {
            if (item.category === 'other' && nextHint) item.category = metricCategory(item.name, nextHint)
            out.push(item)
          }
        }
      }
      continue
    }
    if (child && typeof child === 'object') {
      flattenMetricObject(child as Record<string, unknown>, nextPrefix, nextHint, out)
    }
  }
  return out
}

export function flattenMetrics(metrics: EvaluationMetrics): MetricDisplayItem[] {
  if (!metrics) return []
  const raw = Array.isArray(metrics)
    ? metrics.map((item) => metricFromObject(item)).filter(Boolean) as MetricDisplayItem[]
    : flattenMetricObject(metrics)
  const seen = new Set<string>()
  return raw.filter((item) => {
    if (!item.name || seen.has(item.name)) return false
    seen.add(item.name)
    return true
  })
}

export function groupedMetrics(metrics: EvaluationMetrics): Record<MetricCategory, MetricDisplayItem[]> {
  const result: Record<MetricCategory, MetricDisplayItem[]> = {
    retrieval: [],
    answer: [],
    cost: [],
    latency: [],
    other: [],
  }
  for (const item of flattenMetrics(metrics)) result[item.category].push(item)
  return result
}

export function metricValueFromRun(run: EvaluationRun, candidates: string[]): number | null {
  const rawSummary = run.summary || run.summary_snapshot
  const summary = rawSummary && typeof rawSummary === 'object' ? rawSummary : {}
  const entries = flattenMetrics(summary)
  const normalizedCandidates = candidates.map(normalizeMetricName)
  const matched = entries.find((item) => normalizedCandidates.includes(item.name))
  if (matched?.value !== null && matched?.value !== undefined) return matched.value
  for (const candidate of candidates) {
    const direct = finiteNumber(run[candidate])
    if (direct !== null) return direct
  }
  return null
}

// A terminal worker status does not establish successful case completion.
export function runDisplayStatus(run: EvaluationRun): CanonicalRunStatus | 'incomplete' {
  const status = canonicalRunStatus(run.status)
  if (status !== 'success') return status
  const completed = finiteNumber(run.completed_cases)
  const total = finiteNumber(run.total_cases)
  if ((finiteNumber(run.failed_cases) || 0) > 0
    || (finiteNumber(run.skipped_cases) || 0) > 0
    || (completed !== null && total !== null && completed < total)) return 'incomplete'
  return status
}

export function monetaryMetrics(metrics: EvaluationMetrics): Array<{ value: number; currency: string }> {
  return flattenMetrics(metrics).flatMap((m) => {
    const match = /^estimated_cost_nanos_([a-z]{3})$/.exec(m.name)
    return match && m.value !== null ? [{ value: m.value / 1e9, currency: match[1]!.toUpperCase() }] : []
  })
}

export function runMonetaryMetrics(run: EvaluationRun) {
  return monetaryMetrics(run.summary || run.summary_snapshot)
}

export function comparableChartRuns(runs: EvaluationRun[], anchor?: EvaluationRun): EvaluationRun[] {
  if (!anchor?.dataset_hash || !anchor.fixture_hash || !anchor.config_fingerprint) return []
  return runs.filter((r) => r.dataset_hash === anchor.dataset_hash && r.fixture_hash === anchor.fixture_hash
    && r.config_fingerprint === anchor.config_fingerprint)
}

export function metricDisplayUnit(item: Pick<MetricDisplayItem, 'name' | 'unit'>): string {
  if (item.unit) return item.unit
  const cost = /^estimated_cost_nanos_([a-z]{3})$/.exec(item.name)
  if (cost) return `${cost[1]}_nanos`
  if (item.name.includes('latency') || item.name.endsWith('_ms') || ['p50', 'p95'].includes(item.name)) return 'ms'
  if (item.name.includes('token')) return 'tokens'
  if (item.name.includes('call') || item.name.includes('count')) return 'count'
  return '' // Currency cannot be inferred from the word "cost" alone.
}

export function formatMetricValue(
  value: number | null | undefined,
  unit = '',
  locale = 'en-US',
): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return '—'
  const normalizedUnit = unit.toLowerCase()
  const nanosCurrency = /^([a-z]{3})_nanos$/.exec(normalizedUnit)
  if (nanosCurrency) return formatMetricValue(value / 1e9, nanosCurrency[1]!.toUpperCase(), locale)
  if (normalizedUnit === '%' || normalizedUnit === 'percent' || normalizedUnit === 'percentage') {
    const percentage = Math.abs(value) <= 1 ? value * 100 : value
    return `${new Intl.NumberFormat(locale, { maximumFractionDigits: 2 }).format(percentage)}%`
  }
  if (['usd', 'cny', 'eur', 'gbp', 'jpy', 'krw', 'rub', '$'].includes(normalizedUnit)) {
    return new Intl.NumberFormat(locale, {
      style: 'currency',
      currency: normalizedUnit === '$' ? 'USD' : normalizedUnit.toUpperCase(),
      minimumFractionDigits: Math.abs(value) < 1 && value !== 0 ? 4 : 2,
      maximumFractionDigits: Math.abs(value) < 1 && value !== 0 ? 8 : 2,
    }).format(value)
  }
  if (normalizedUnit === 'ms' || normalizedUnit.includes('millisecond')) {
    if (value >= 1000) return `${new Intl.NumberFormat(locale, { maximumFractionDigits: 2 }).format(value / 1000)} s`
    return `${new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(value)} ms`
  }
  if (normalizedUnit.includes('token') || normalizedUnit.includes('call') || normalizedUnit === 'count') {
    return new Intl.NumberFormat(locale, { maximumFractionDigits: 0, notation: 'compact' }).format(value)
  }
  const formatted = new Intl.NumberFormat(locale, {
    maximumFractionDigits: Math.abs(value) < 0.01 && value !== 0 ? 6 : 4,
  }).format(value)
  return unit ? `${formatted} ${unit}` : formatted
}

export function formatDuration(value: unknown, locale = 'en-US'): string {
  const ms = finiteNumber(value)
  if (ms === null) return '—'
  return formatMetricValue(ms, 'ms', locale)
}

export function formatDateTime(value: unknown, locale = 'en-US'): string {
  if (!value) return '—'
  const date = new Date(String(value))
  if (Number.isNaN(date.getTime())) return String(value)
  return new Intl.DateTimeFormat(locale, {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  }).format(date)
}

export function canonicalCacheStatus(status: ModelCallCacheStatus | unknown): ModelCallCacheStatus {
  const normalized = String(status ?? '').trim().toLowerCase()
  if (normalized === 'hit' || normalized === 'miss' || normalized === 'partial') return normalized
  if (normalized === 'unsupported' || normalized === 'not_supported') return 'unsupported'
  return 'unknown'
}

export function cacheHitRateFromCounts(rows: Array<{ cache_status?: unknown }>): number | null {
  let supported = 0
  let hits = 0
  for (const row of rows) {
    const status = canonicalCacheStatus(row.cache_status)
    if (status === 'hit') {
      hits += 1
      supported += 1
    } else if (status === 'partial') {
      hits += 0.5
      supported += 1
    } else if (status === 'miss') {
      supported += 1
    }
  }
  return supported > 0 ? hits / supported : null
}

export function caseQuestion(item: EvaluationCase): string {
  return String(item.question || item.query || item.id)
}

export function caseAnswer(item: EvaluationCase): string {
  return String(item.generated_answer || item.answer || '')
}

export function caseReferenceAnswer(item: EvaluationCase): string {
  return String(item.expected_answer || item.reference_answer || '')
}

const STAGE_ORDER = ['parse', 'chunk', 'embedding', 'retrieval', 'rerank', 'generation', 'judge']

export function stageName(stage: EvaluationStage): string {
  return normalizeMetricName(String(stage.stage || stage.name || stage.stage_name || 'unknown'))
}

export function sortStages(stages: EvaluationStage[]): EvaluationStage[] {
  return [...stages].sort((a, b) => {
    const aSequence = finiteNumber(a.sequence)
    const bSequence = finiteNumber(b.sequence)
    if (aSequence !== null && bSequence !== null && aSequence !== bSequence) return aSequence - bSequence
    const aIndex = STAGE_ORDER.indexOf(stageName(a))
    const bIndex = STAGE_ORDER.indexOf(stageName(b))
    const aRank = aIndex >= 0 ? aIndex : STAGE_ORDER.length
    const bRank = bIndex >= 0 ? bIndex : STAGE_ORDER.length
    return aRank - bRank
  })
}

export function normalizeTimeSeries(
  points: ModelCallTimeSeriesPoint[],
  valueKey: keyof ModelCallTimeSeriesPoint,
): ChartPoint[] {
  return points
    .map((point) => {
      const timestamp = String(point.timestamp || point.bucket_start || '')
      const value = finiteNumber(point[valueKey])
      if (!timestamp || value === null) return null
      return { timestamp, label: timestamp, value }
    })
    .filter(Boolean)
    .sort((a, b) => new Date(a!.timestamp).getTime() - new Date(b!.timestamp).getTime()) as ChartPoint[]
}

export function polylinePoints(
  values: number[],
  width: number,
  height: number,
  padding = 12,
): string {
  if (values.length === 0) return ''
  const finite = values.map((value) => Number.isFinite(value) ? value : 0)
  const min = Math.min(...finite)
  const max = Math.max(...finite)
  const range = max - min || 1
  const usableWidth = Math.max(0, width - padding * 2)
  const usableHeight = Math.max(0, height - padding * 2)
  return finite.map((value, index) => {
    const x = padding + (finite.length === 1 ? usableWidth / 2 : (index / (finite.length - 1)) * usableWidth)
    const y = padding + (1 - (value - min) / range) * usableHeight
    return `${round2(x)},${round2(y)}`
  }).join(' ')
}

function round2(value: number): number {
  return Math.round(value * 100) / 100
}

export interface ParetoPoint {
  id: string
  cost: number
  quality: number
}

/** Returns the non-dominated frontier: lower cost and higher quality are better. */
export function paretoFrontierIds(points: ParetoPoint[]): Set<string> {
  const frontier = new Set<string>()
  for (const candidate of points) {
    const dominated = points.some((other) =>
      other.id !== candidate.id
      && other.cost <= candidate.cost
      && other.quality >= candidate.quality
      && (other.cost < candidate.cost || other.quality > candidate.quality),
    )
    if (!dominated) frontier.add(candidate.id)
  }
  return frontier
}
