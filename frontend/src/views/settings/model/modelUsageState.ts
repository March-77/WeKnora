import type {
  ModelCallLedgerRow,
  ModelCallSummary,
  ModelCallTimeSeriesPoint,
} from '@/api/evaluation'
import { cacheHitRateFromCounts, canonicalCacheStatus } from '../../evaluation/evaluationViewModel'

export type UsageTimePreset = '24h' | '7d' | '30d'

export interface UsageTimeRange {
  start_time: string
  end_time: string
  bucket: 'hour' | 'day'
}

export function customUsageTimeRange(start: string, end: string): UsageTimeRange | null {
  const left = new Date(start), right = new Date(end)
  const span = right.getTime() - left.getTime()
  if (!start || !end || !Number.isFinite(span) || span <= 0) return null
  return { start_time: left.toISOString(), end_time: right.toISOString(), bucket: span <= 86400000 ? 'hour' : 'day' }
}

export function resolveUsageTimeRange(
  preset: UsageTimePreset,
  now = new Date(),
): UsageTimeRange {
  const end = new Date(now)
  const start = new Date(end)
  if (preset === '24h') start.setTime(end.getTime() - 24 * 60 * 60 * 1000)
  else if (preset === '7d') start.setTime(end.getTime() - 7 * 24 * 60 * 60 * 1000)
  else start.setTime(end.getTime() - 30 * 24 * 60 * 60 * 1000)
  return {
    start_time: start.toISOString(),
    end_time: end.toISOString(),
    bucket: preset === '24h' ? 'hour' : 'day',
  }
}

export function summaryCacheHitRate(
  summary: ModelCallSummary | null | undefined,
  calls: ModelCallLedgerRow[] = [],
): number | null {
  if (typeof summary?.cache_hit_rate === 'number' && Number.isFinite(summary.cache_hit_rate)) {
    return summary.cache_hit_rate > 1 ? summary.cache_hit_rate / 100 : summary.cache_hit_rate
  }
  return cacheHitRateFromCounts(calls)
}

export function summaryErrorRate(summary: ModelCallSummary | null | undefined): number | null {
  if (typeof summary?.error_rate === 'number' && Number.isFinite(summary.error_rate)) {
    return summary.error_rate > 1 ? summary.error_rate / 100 : summary.error_rate
  }
  const total = Number(summary?.total_calls || 0)
  const failed = Number(summary?.failed_calls || 0)
  return total > 0 ? failed / total : null
}

export function modelCallTokenTotal(row: ModelCallLedgerRow): number | null {
  if (row.usage_source === 'unknown') return null
	if (row.call_type === 'embedding' && typeof row.embedding_tokens === 'number') return row.embedding_tokens
  if (typeof row.total_tokens === 'number') return row.total_tokens
  if (typeof row.prompt_tokens !== 'number' && typeof row.completion_tokens !== 'number') return null
  return Number(row.prompt_tokens || 0) + Number(row.completion_tokens || 0)
}

export function modelCallDisplayName(row: ModelCallLedgerRow): string {
  return String(row.model_name || row.model || row.model_id || '—')
}

export function observedModelFilters(rows: ModelCallLedgerRow[]): Array<{ value: string; label: string }> {
  // The HTTP model filter matches model_id, not the display name or provider alias.
  return [...new Map(rows.filter((row) => row.model_id).map((row) => [String(row.model_id), {
    value: String(row.model_id), label: modelCallDisplayName(row),
  }])).values()]
}

export function uniqueFilterValues<T extends Record<string, unknown>>(
  rows: T[],
  key: keyof T,
): string[] {
  return [...new Set(rows.map((row) => String(row[key] || '').trim()).filter(Boolean))]
    .sort((a, b) => a.localeCompare(b))
}

export function groupTimeSeries(
  points: ModelCallTimeSeriesPoint[],
  valueKey: keyof ModelCallTimeSeriesPoint,
  groupKey?: keyof ModelCallTimeSeriesPoint,
): Array<{ key: string; label: string; points: Array<{ timestamp: string; value: number }> }> {
  const groups = new Map<string, Map<string, ModelCallTimeSeriesPoint[]>>()
  for (const point of points) {
    const timestamp = String(point.timestamp || point.bucket_start || '')
    if (!timestamp) continue
    const key = groupKey ? String(point[groupKey] || 'all') : 'all'
    const buckets = groups.get(key) || new Map<string, ModelCallTimeSeriesPoint[]>()
    buckets.set(timestamp, [...(buckets.get(timestamp) || []), point])
    groups.set(key, buckets)
  }
  const aggregate = (rows: ModelCallTimeSeriesPoint[]): number | null => {
    const number = (row: ModelCallTimeSeriesPoint, field: keyof ModelCallTimeSeriesPoint): number | null => {
      const raw = row[field]
      return raw !== null && raw !== undefined && Number.isFinite(Number(raw)) ? Number(raw) : null
    }
    if (rows.length > 1 && (valueKey === 'cache_hit_rate' || valueKey === 'error_rate')) {
      const numerator = valueKey === 'cache_hit_rate' ? 'provider_cache_hits' : 'errors'
      const denominator = valueKey === 'cache_hit_rate' ? 'provider_cache_known' : 'calls'
      if (rows.some((row) => number(row, numerator) === null || number(row, denominator) === null)) return null
      const total = rows.reduce((sum, row) => sum + number(row, denominator)!, 0)
      return total > 0 ? rows.reduce((sum, row) => sum + number(row, numerator)!, 0) / total : null
    }
    const values = rows.map((row) => number(row, valueKey))
    // Never draw a partial bucket's known costs as the bucket's complete cost.
    if (values.some((value) => value === null)) return null
    const known = values as number[]
    if (valueKey === 'p95_latency_ms' || valueKey === 'duration_p95_ms') return Math.max(...known)
    return known.reduce((sum, value) => sum + value, 0)
  }
  return [...groups.entries()].map(([key, buckets]) => ({
    key,
    label: key,
    points: [...buckets.entries()].flatMap(([timestamp, rows]) => {
      const value = aggregate(rows)
      return value === null ? [] : [{ timestamp, value }]
    }).sort((a, b) => new Date(a.timestamp).getTime() - new Date(b.timestamp).getTime()),
  })).filter((group) => group.points.length > 0)
}

export function cacheStatusCounts(rows: ModelCallLedgerRow[]) {
  const counts = { hit: 0, miss: 0, partial: 0, unsupported: 0, unknown: 0 }
  for (const row of rows) counts[canonicalCacheStatus(row.cache_status || row.provider_cache_status) as keyof typeof counts] += 1
  return counts
}

export function modelCallRunPath(row: ModelCallLedgerRow): string | null {
  return row.run_id ? `/platform/evaluations/${encodeURIComponent(row.run_id)}` : null
}
