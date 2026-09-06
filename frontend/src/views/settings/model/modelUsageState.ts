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

export function modelCallTokenTotal(row: ModelCallLedgerRow): number {
  if (typeof row.total_tokens === 'number') return row.total_tokens
  return Number(row.prompt_tokens || 0) + Number(row.completion_tokens || 0)
}

export function modelCallDisplayName(row: ModelCallLedgerRow): string {
  return String(row.model_name || row.model || row.model_id || '—')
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
  const groups = new Map<string, Array<{ timestamp: string; value: number }>>()
  for (const point of points) {
    const timestamp = String(point.timestamp || point.bucket_start || '')
    const raw = point[valueKey]
    if (raw === null || raw === undefined) continue
    const value = typeof raw === 'number' ? raw : Number(raw)
    if (!timestamp || !Number.isFinite(value)) continue
    const key = groupKey ? String(point[groupKey] || 'all') : 'all'
    const bucket = groups.get(key) || []
    bucket.push({ timestamp, value })
    groups.set(key, bucket)
  }
  return [...groups.entries()].map(([key, values]) => ({
    key,
    label: key,
    points: values.sort((a, b) => new Date(a.timestamp).getTime() - new Date(b.timestamp).getTime()),
  }))
}

export function cacheStatusCounts(rows: ModelCallLedgerRow[]) {
  const counts = { hit: 0, miss: 0, partial: 0, unsupported: 0, unknown: 0 }
  for (const row of rows) counts[canonicalCacheStatus(row.cache_status || row.provider_cache_status) as keyof typeof counts] += 1
  return counts
}

export function modelCallRunPath(row: ModelCallLedgerRow): string | null {
  return row.run_id ? `/platform/evaluations/${encodeURIComponent(row.run_id)}` : null
}
