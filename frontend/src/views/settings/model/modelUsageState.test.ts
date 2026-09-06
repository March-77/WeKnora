import assert from 'node:assert/strict'
import test from 'node:test'

import {
  cacheStatusCounts,
  groupTimeSeries,
  modelCallRunPath,
  modelCallTokenTotal,
  resolveUsageTimeRange,
  customUsageTimeRange,
  summaryCacheHitRate,
  summaryErrorRate,
} from './modelUsageState.ts'

test('creates deterministic UTC windows and appropriate aggregation buckets', () => {
  const now = new Date('2026-08-22T12:00:00.000Z')
  assert.deepEqual(resolveUsageTimeRange('24h', now), {
    start_time: '2026-08-21T12:00:00.000Z',
    end_time: '2026-08-22T12:00:00.000Z',
    bucket: 'hour',
  })
  assert.equal(resolveUsageTimeRange('30d', now).bucket, 'day')
})

test('accepts explicit ranges and rejects incomplete or reversed windows', () => {
  assert.equal(customUsageTimeRange('', '2026-09-01'), null)
  assert.equal(customUsageTimeRange('2026-09-02', '2026-09-01'), null)
  assert.equal(customUsageTimeRange('bad', '2026-09-01'), null)
  assert.deepEqual(customUsageTimeRange('2026-09-01T10:00:00+08:00', '2026-09-01T11:00:00+08:00'), {
    start_time: '2026-09-01T02:00:00.000Z', end_time: '2026-09-01T03:00:00.000Z', bucket: 'hour',
  })
  assert.deepEqual(groupTimeSeries([{ timestamp: '2026-09-01', estimated_cost: undefined }], 'estimated_cost'), [])
})

test('normalizes server percentage forms and never counts unsupported cache as misses', () => {
  assert.equal(summaryCacheHitRate({ cache_hit_rate: 75 }), 0.75)
  assert.equal(summaryCacheHitRate(null, [
    { id: 'a', cache_status: 'hit' },
    { id: 'b', cache_status: 'miss' },
    { id: 'c', cache_status: 'unsupported' },
  ]), 0.5)
  assert.equal(summaryErrorRate({ total_calls: 10, failed_calls: 2 }), 0.2)
})

test('normalizes ledger token totals and cache states', () => {
  assert.equal(modelCallTokenTotal({ id: 'a', prompt_tokens: 10, completion_tokens: 5 }), 15)
  assert.deepEqual(cacheStatusCounts([
    { id: 'a', cache_status: 'hit' },
    { id: 'b', cache_status: 'partial' },
    { id: 'c', cache_status: 'not_supported' },
    { id: 'd' },
  ]), { hit: 1, miss: 0, partial: 1, unsupported: 1, unknown: 1 })
})

test('groups sparse server buckets without fabricating missing data', () => {
  const grouped = groupTimeSeries([
    { bucket_start: '2026-08-22T02:00:00Z', model: 'b', calls: 3 },
    { bucket_start: '2026-08-22T01:00:00Z', model: 'a', calls: 1 },
    { bucket_start: '2026-08-22T03:00:00Z', model: 'a', calls: 4 },
  ], 'calls', 'model')
  assert.deepEqual(grouped.find((item) => item.key === 'a')?.points.map((point) => point.value), [1, 4])
})

test('builds a safe run drilldown path only when linkage exists', () => {
  assert.equal(modelCallRunPath({ id: 'a', run_id: 'run/a b' }), '/platform/evaluations/run%2Fa%20b')
  assert.equal(modelCallRunPath({ id: 'b' }), null)
})
