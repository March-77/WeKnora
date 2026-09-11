import { get } from '../../utils/request'
import { buildEvaluationQuery, type EvaluationQueryValue } from './query'

export { buildEvaluationQuery } from './query'

export type EvaluationRunStatus =
  | 'pending'
  | 'queued'
  | 'running'
  | 'success'
  | 'succeeded'
  | 'completed'
  | 'failed'
  | 'cancelled'
  | 'canceled'
  | string

export type EvaluationGateStatus =
  | 'pass'
  | 'passed'
  | 'fail'
  | 'failed'
  | 'inconclusive'
  | 'not_evaluated'
  | 'unknown'
  | string

export type ModelCallCacheStatus =
  | 'hit'
  | 'miss'
  | 'partial'
  | 'unsupported'
  | 'unknown'
  | string

export interface EvaluationProgress {
  finished?: number
  completed?: number
  total?: number
  percent?: number
}

export interface EvaluationRun {
  id: string
  tenant_id?: number | string
  name?: string
  benchmark_name?: string
  benchmark_version?: string
  config_version?: number
  dataset_id?: string
  status?: EvaluationRunStatus
  gate_status?: EvaluationGateStatus
  progress?: EvaluationProgress | number
  finished?: number
  total?: number
  completed_cases?: number
  failed_cases?: number
  skipped_cases?: number
  total_cases?: number
  started_at?: string
  start_time?: string
  completed_at?: string
  finished_at?: string
  created_at?: string
  updated_at?: string
  commit_sha?: string
  code_commit?: string
  config_fingerprint?: string
  dataset_hash?: string
  fixture_hash?: string
  image_ref?: string
  image_digest?: string
  primary_metric?: string
  summary?: Record<string, unknown>
  summary_snapshot?: Record<string, unknown>
  config_snapshot?: Record<string, unknown>
  environment?: Record<string, unknown>
  environment_snapshot?: Record<string, unknown>
  error_message?: string
  err_msg?: string
  [key: string]: unknown
}

export interface EvaluationMetricValue {
  name?: string
  metric?: string
  key?: string
  category?: string
  value?: number | null
  unit?: string
  direction?: 'higher' | 'lower' | string
  baseline_value?: number | null
  candidate_value?: number | null
  delta?: number | null
  delta_percent?: number | null
  ci_low?: number | null
  ci_high?: number | null
  threshold?: number | null
  status?: EvaluationGateStatus
  version?: string
  metric_name?: string
  metric_version?: string
  comparator?: string
  [key: string]: unknown
}

export type EvaluationMetrics =
  | EvaluationMetricValue[]
  | Record<string, unknown>
  | null
  | undefined

export interface EvaluationGateRule extends EvaluationMetricValue {
  reason?: string
  absolute_min?: number | null
  max_regression?: number | null
}

export interface EvaluationGate {
  pairing?: {
    protocol: string
    sampling_unit: string
    candidate_originals: number
    candidate_expanded: number
    baseline_originals: number
    baseline_expanded: number
    metrics: Record<string, { paired_originals: number; paired_expanded: number; excluded?: Record<string, string> }>
  }
  status?: EvaluationGateStatus
  baseline_run_id?: string
  reason?: string
  reasons?: string[]
  rules?: EvaluationGateRule[]
  [key: string]: unknown
}

export interface EvaluationRunDetail {
  run: EvaluationRun
  metrics?: EvaluationMetrics
  gate?: EvaluationGate | null
}

export interface EvaluationCase {
  id: string
  run_id?: string
  index?: number
  ordinal?: number
  case_key?: string
  status?: string
  classification?: string
  question?: string
  query?: string
  expected_answer?: string
  reference_answer?: string
  generated_answer?: string
  answer?: string
  error_message?: string
  total_latency_ms?: number
  estimated_cost?: number
  metrics?: EvaluationMetrics
  created_at?: string
  updated_at?: string
  [key: string]: unknown
}

export interface EvaluationStage {
  id?: string
  run_id?: string
  case_id?: string
  stage?: string
  name?: string
  stage_name?: string
  status?: string
  sequence?: number
  started_at?: string
  completed_at?: string
  duration_ms?: number
  input_summary?: unknown
  output_summary?: unknown
  output_snapshot?: unknown
  input?: unknown
  output?: unknown
  usage?: Record<string, unknown>
  usage_snapshot?: Record<string, unknown>
  error_message?: string
  model_call_id?: string
  [key: string]: unknown
}

export interface ModelCallLedgerRow {
  id: string
  tenant_id?: number | string
  run_id?: string
  request_id?: string
  session_id?: string
  case_id?: string
  purpose?: string
  provider?: string
  model?: string
  model_name?: string
  model_id?: string
  model_type?: string
  config_fingerprint?: string
  prompt_tokens?: number
  completion_tokens?: number
  total_tokens?: number
  cache_read_tokens?: number
  cache_write_tokens?: number
  input_count?: number
  cache_status?: ModelCallCacheStatus
  provider_cache_status?: ModelCallCacheStatus
  latency_ms?: number
  duration_ms?: number
  status?: string
  status_code?: number
  error_type?: string
  estimated_cost?: number
  estimated_cost_nanos?: number
  outcome?: string
  currency?: string
  price_version?: string
  created_at?: string
  [key: string]: unknown
}

export interface EvaluationCaseDetail {
  case: EvaluationCase
  stages?: EvaluationStage[]
  metrics?: EvaluationMetrics
  calls?: ModelCallLedgerRow[]
}

export interface EvaluationComparison {
  baseline_run?: EvaluationRun
  candidate_run?: EvaluationRun
  baseline_run_id?: string
  candidate_run_id?: string
  status?: EvaluationGateStatus
  gate?: EvaluationGate
  metrics?: EvaluationMetrics
  worst_cases?: EvaluationCase[]
  fingerprint_differences?: Array<{
    key: string
    baseline?: unknown
    candidate?: unknown
  }>
  [key: string]: unknown
}

export interface ModelCallSummary {
  total_calls?: number
  success_calls?: number
  failed_calls?: number
  error_rate?: number
  prompt_tokens?: number
  completion_tokens?: number
  total_tokens?: number
  cache_read_tokens?: number
  cache_write_tokens?: number
  cache_hit_rate?: number | null
  cache_supported_calls?: number
  estimated_cost?: number
  currency?: string
  p50_latency_ms?: number
  p95_latency_ms?: number
  window_start?: string
  window_end?: string
  generated_at?: string
  by_model?: Array<Record<string, unknown>>
  by_purpose?: Array<Record<string, unknown>>
  [key: string]: unknown
}

export interface ModelCallTimeSeriesPoint {
  timestamp?: string
  bucket_start?: string
  model?: string
  model_id?: string
  model_name?: string
  purpose?: string
  calls?: number
  estimated_cost?: number
  estimated_cost_nanos?: number
  cache_hit_rate?: number | null
  error_rate?: number | null
  p95_latency_ms?: number
  duration_p95_ms?: number
  errors?: number
  provider_cache_hits?: number
  provider_cache_known?: number
  [key: string]: unknown
}

export interface ModelCallTimeSeries {
  points?: ModelCallTimeSeriesPoint[]
  items?: ModelCallTimeSeriesPoint[]
  bucket?: string
  timezone?: string
  window_start?: string
  window_end?: string
  generated_at?: string
  [key: string]: unknown
}

export interface ListResult<T> {
  items: T[]
  total: number
}

function unwrapData<T>(response: unknown): T {
  if (response && typeof response === 'object' && 'data' in response) {
    return (response as { data: T }).data
  }
  return response as T
}

function normalizeList<T>(payload: unknown): ListResult<T> {
  const value = unwrapData<unknown>(payload)
  if (Array.isArray(value)) return { items: value as T[], total: value.length }
  if (!value || typeof value !== 'object') return { items: [], total: 0 }
  const object = value as { items?: unknown; total?: unknown; data?: unknown }
  const items = Array.isArray(object.items)
    ? object.items as T[]
    : Array.isArray(object.data)
      ? object.data as T[]
      : []
  const total = typeof object.total === 'number' ? object.total : items.length
  return { items, total }
}

function normalizeRun(run: EvaluationRun): EvaluationRun {
  const envelope = run.summary_snapshot && typeof run.summary_snapshot === 'object'
    ? run.summary_snapshot
    : undefined
  const metrics = envelope?.metrics
  return {
    ...run,
    benchmark_version: run.benchmark_version || String(run.config_version || ''),
    commit_sha: run.commit_sha || run.code_commit,
    environment: run.environment || run.environment_snapshot,
    summary: run.summary || (metrics && typeof metrics === 'object'
      ? metrics as Record<string, unknown>
      : envelope),
  }
}

function normalizeModelCall(row: ModelCallLedgerRow): ModelCallLedgerRow {
  return {
    ...row,
    cache_status: row.cache_status || row.provider_cache_status,
    latency_ms: row.latency_ms ?? row.duration_ms,
    estimated_cost: row.cost_status && !['priced_reported', 'priced_estimated'].includes(String(row.cost_status)) ? undefined : row.estimated_cost ?? (typeof row.estimated_cost_nanos === 'number'
      ? row.estimated_cost_nanos / 1e9
      : undefined),
    status: row.status || row.outcome,
  }
}

export interface EvaluationRunListParams {
  limit?: number
  offset?: number
  status?: string
}

export async function listEvaluationRuns(
  params: EvaluationRunListParams = {},
): Promise<ListResult<EvaluationRun>> {
  const query = buildEvaluationQuery({
    limit: params.limit ?? 100,
    offset: params.offset,
    status: params.status,
  })
  const result = normalizeList<EvaluationRun>(await get(`/api/v1/evaluation/runs${query}`))
  return { ...result, items: result.items.map(normalizeRun) }
}

export async function getEvaluationRun(runId: string): Promise<EvaluationRunDetail> {
  const response = await get(`/api/v1/evaluation/runs/${encodeURIComponent(runId)}`)
  const data = unwrapData<EvaluationRunDetail | EvaluationRun>(response)
  if (data && typeof data === 'object' && 'run' in data) {
    const detail = data as EvaluationRunDetail
    return { ...detail, run: normalizeRun({...detail.run, budget_usage: (detail as unknown as Record<string, unknown>).budget_usage}) }
  }
  return { run: normalizeRun(data as EvaluationRun) }
}

export interface EvaluationCaseListParams {
  limit?: number
  offset?: number
  status?: string
  classification?: string
  q?: string
  sort?: string
}

export async function listEvaluationCases(
  runId: string,
  params: EvaluationCaseListParams = {},
): Promise<ListResult<EvaluationCase>> {
  const query = buildEvaluationQuery({
    limit: params.limit ?? 50,
    offset: params.offset,
    status: params.status,
    classification: params.classification,
    q: params.q,
    sort: params.sort,
  })
  const response = await get(
    `/api/v1/evaluation/runs/${encodeURIComponent(runId)}/cases${query}`,
  )
  return normalizeList<EvaluationCase>(response)
}

export async function getEvaluationCase(
  runId: string,
  caseId: string,
): Promise<EvaluationCaseDetail> {
  const response = await get(
    `/api/v1/evaluation/runs/${encodeURIComponent(runId)}/cases/${encodeURIComponent(caseId)}`,
  )
  const data = unwrapData<EvaluationCaseDetail | EvaluationCase>(response)
  if (data && typeof data === 'object' && 'case' in data) {
    const detail = data as EvaluationCaseDetail
    return { ...detail, calls: detail.calls?.map(normalizeModelCall) }
  }
  return { case: data as EvaluationCase }
}

export async function compareEvaluationRuns(
  baselineRunId: string,
  candidateRunId: string,
): Promise<EvaluationComparison> {
  const query = buildEvaluationQuery({
    baseline_run_id: baselineRunId,
    candidate_run_id: candidateRunId,
  })
  const comparison = unwrapData<EvaluationComparison>(
    await get(`/api/v1/evaluation/compare${query}`),
  )
  const metrics = Array.isArray(comparison.metrics)
    ? comparison.metrics.map((raw) => {
      const metric = raw as EvaluationMetricValue
      return {
        ...metric,
        name: metric.name || metric.metric_name,
        value: metric.value ?? metric.candidate_value,
        status: metric.status || (metric.gate_status as EvaluationGateStatus | undefined),
      }
    })
    : comparison.metrics
  return { ...comparison, metrics }
}

export interface ModelCallQueryParams {
  start_time?: string
  end_time?: string
  model?: string
  provider?: string
  purpose?: string
  status?: string
  cache_status?: string
  run_id?: string
  request_id?: string
  limit?: number
  offset?: number
  bucket?: string
}

function modelCallQuery(params: ModelCallQueryParams): string {
  return buildEvaluationQuery(params as Record<string, EvaluationQueryValue>)
}

export async function getModelCallSummary(
  params: ModelCallQueryParams = {},
): Promise<ModelCallSummary> {
  const summary = unwrapData<ModelCallSummary>(
    await get(`/api/v1/evaluation/model-calls/summary${modelCallQuery(params)}`),
  )
  return {
    ...summary,
    by_model: summary.by_model?.map((row) => ({
      ...row,
      model: row.model || row.model_name || row.model_id,
      estimated_cost: Number(row.unpriced_calls) > 0 || !row.currency ? undefined : row.estimated_cost ?? (typeof row.estimated_cost_nanos === 'number'
        ? row.estimated_cost_nanos / 1e9
        : undefined),
      latency_ms: row.latency_ms ?? row.duration_p95_ms,
    })),
  }
}

function normalizeTimeSeriesPoint(point: ModelCallTimeSeriesPoint): ModelCallTimeSeriesPoint {
  const calls = Number(point.calls || 0)
  const known = Number(point.provider_cache_known || 0)
  return {
    ...point,
    model: point.model || point.model_name || point.model_id,
    estimated_cost: Number(point.unpriced_calls) > 0 || !point.currency ? undefined : point.estimated_cost ?? (typeof point.estimated_cost_nanos === 'number'
      ? point.estimated_cost_nanos / 1e9
      : undefined),
    p95_latency_ms: point.p95_latency_ms ?? point.duration_p95_ms,
    error_rate: point.error_rate ?? (calls > 0 ? Number(point.errors || 0) / calls : null),
    cache_hit_rate: point.cache_hit_rate ?? (known > 0
      ? Number(point.provider_cache_hits || 0) / known
      : null),
  }
}

export async function getModelCallTimeSeries(
  params: ModelCallQueryParams = {},
): Promise<ModelCallTimeSeries> {
  const data = unwrapData<ModelCallTimeSeries | ModelCallTimeSeriesPoint[]>(
    await get(`/api/v1/evaluation/model-calls/timeseries${modelCallQuery(params)}`),
  )
  if (Array.isArray(data)) return { points: data.map(normalizeTimeSeriesPoint) }
  return {
    ...data,
    points: data.points?.map(normalizeTimeSeriesPoint),
    items: data.items?.map(normalizeTimeSeriesPoint),
  }
}

export async function listModelCalls(
  params: ModelCallQueryParams = {},
): Promise<ListResult<ModelCallLedgerRow>> {
  const result = normalizeList<ModelCallLedgerRow>(
    await get(`/api/v1/evaluation/model-calls${modelCallQuery({ limit: 50, ...params })}`),
  )
  return { ...result, items: result.items.map(normalizeModelCall) }
}
