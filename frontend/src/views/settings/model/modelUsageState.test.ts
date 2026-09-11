import assert from 'node:assert/strict'
import test from 'node:test'

test('unreported failed request tokens remain unknown instead of zero', () => {
  assert.equal(modelCallTokenTotal({id:'402', usage_source:'unknown', total_tokens:0, prompt_tokens:0, completion_tokens:0}), null)
  assert.equal(modelCallTokenTotal({id:'missing'}), null)
  assert.equal(modelCallTokenTotal({id:'reported-zero', usage_source:'provider', total_tokens:0}), 0)
})

import {
  cacheStatusCounts,
  groupTimeSeries,
  modelCallRunPath,
  modelCallTokenTotal,
  resolveUsageTimeRange,
  customUsageTimeRange,
  summaryCacheHitRate,
  summaryErrorRate,
  observedModelFilters,
} from './modelUsageState.ts'

test('model filters send the persisted ID even when provider names match', () => {
  assert.deepEqual(observedModelFilters([
    { id: 'call-1', model_id: 'model-primary', model_name: 'BAAI/bge-m3' },
    { id: 'call-2', model_id: 'model-primary', model_name: 'BAAI/bge-m3' },
    { id: 'call-3', model_id: 'model-variant', model_name: 'BAAI/bge-m3' },
    { id: 'call-4', model_name: 'no usable filter ID' },
  ]), [
    { value: 'model-primary', label: 'BAAI/bge-m3' },
    { value: 'model-variant', label: 'BAAI/bge-m3' },
  ])
})

test('embedding reported tokens are distinct from chat total_tokens', () => {
  assert.equal(modelCallTokenTotal({id:'real-shape',call_type:'embedding',total_tokens:0,embedding_tokens:9}),9)
})

test('same-time purposes produce one model bucket with weighted rates, not artificial trends', () => {
  const rows = [
    { timestamp:'2026-09-09T00:00:00Z', model:'flash', purpose:'qa', calls:100, errors:1, provider_cache_known:100, provider_cache_hits:90, estimated_cost:2, p95_latency_ms:1000 },
    { timestamp:'2026-09-09T00:00:00Z', model:'flash', purpose:'wiki', calls:10, errors:0, provider_cache_known:10, provider_cache_hits:5, estimated_cost:0.02, p95_latency_ms:1200 },
  ]
  const value = (key: keyof typeof rows[number]) => groupTimeSeries(rows, key, 'model')[0].points
  assert.deepEqual(value('calls'), [{timestamp:rows[0].timestamp,value:110}])
  assert.equal(value('estimated_cost')[0].value,2.02)
  assert.equal(groupTimeSeries(rows,'error_rate','model')[0].points[0].value,1/110)
  assert.equal(groupTimeSeries(rows,'cache_hit_rate','model')[0].points[0].value,95/110)
  assert.equal(value('p95_latency_ms')[0].value,1200)
  assert.deepEqual(groupTimeSeries([rows[0],{...rows[1],estimated_cost:undefined}],'estimated_cost','model'),[])
})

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
