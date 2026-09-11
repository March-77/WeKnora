import assert from 'node:assert/strict'
import test from 'node:test'

import {
  cacheHitRateFromCounts,
  canonicalCacheStatus,
  canonicalGateStatus,
  canonicalRunStatus,
  flattenMetrics,
  formatMetricValue,
  metricDisplayUnit,
  monetaryMetrics,
  comparableChartRuns,
  groupedMetrics,
  normalizeTimeSeries,
  paretoFrontierIds,
  polylinePoints,
  runProgress,
  runDisplayStatus,
  sortStages,
} from './evaluationViewModel.ts'

test('terminal runs with failed, skipped or missing cases do not display success', () => {
  const run = {id:'full-cmrc', status:'succeeded', total_cases:3219, completed_cases:3134, failed_cases:85}
  assert.equal(runDisplayStatus(run), 'incomplete')
  assert.equal(runDisplayStatus({...run, failed_cases:0, skipped_cases:85}), 'incomplete')
  assert.equal(runDisplayStatus({...run, failed_cases:0}), 'incomplete')
  assert.equal(runDisplayStatus({...run, completed_cases:3219, failed_cases:0}), 'success')
  assert.equal(runDisplayStatus({...run, status:'running'}), 'running')
  assert.equal(runDisplayStatus({...run, status:'failed'}), 'failed')
  assert.equal(runDisplayStatus({id:'legacy', status:'succeeded'}), 'success')
})

test('renders real CNY nanos and preserves separate currencies and unknown costs', () => {
  assert.deepEqual(monetaryMetrics({estimated_cost_nanos_cny: 10103600, estimated_cost_nanos_usd: 0}),
    [{value: 0.0101036, currency: 'CNY'}, {value: 0, currency: 'USD'}])
  assert.deepEqual(monetaryMetrics({model_calls: 24, unpriced_calls: 1}), [])
  assert.equal(formatMetricValue(10103600, 'CNY_nanos', 'en-US'), 'CN¥0.0101036')
  assert.equal(formatMetricValue(null, 'CNY', 'en-US'), '—')
})

test('comparison metrics without a unit retain the named currency and nanos for values and deltas', () => {
  const unit = metricDisplayUnit({name:'estimated_cost_nanos_cny'})
  assert.equal(formatMetricValue(17100200, unit, 'en-US'), 'CN¥0.0171002')
  assert.equal(formatMetricValue(-369476800, unit, 'en-US'), '-CN¥0.3694768')
  assert.equal(metricDisplayUnit({name:'estimated_cost'}), '')
  assert.equal(metricDisplayUnit({name:'total_latency_ms'}), 'ms')
})

test('does not draw quality trends across different datasets or configurations', () => {
  const anchor = {id:'a', dataset_hash:'d', fixture_hash:'f', config_fingerprint:'c'}
  const rows = [anchor, {...anchor,id:'b'}, {...anchor,id:'other-data',dataset_hash:'x'}, {...anchor,id:'other-config',config_fingerprint:'x'}]
  assert.deepEqual(comparableChartRuns(rows, anchor).map(r => r.id), ['a','b'])
  assert.deepEqual(comparableChartRuns(rows, {id:'legacy'}), [])
})

test('canonicalizes persisted run and gate status aliases', () => {
  assert.equal(canonicalRunStatus('queued'), 'pending')
  assert.equal(canonicalRunStatus('in_progress'), 'running')
  assert.equal(canonicalRunStatus('completed'), 'success')
  assert.equal(canonicalRunStatus('error'), 'failed')
  assert.equal(canonicalRunStatus('aborted'), 'cancelled')
  assert.equal(canonicalGateStatus('passed'), 'pass')
  assert.equal(canonicalGateStatus('needs_review'), 'inconclusive')
})

test('computes progress from supported persisted shapes and clamps invalid ranges', () => {
  assert.equal(runProgress({ id: 'a', progress: 42.25 }), 42.3)
  assert.equal(runProgress({ id: 'b', progress: { completed: 3, total: 4 } }), 75)
  assert.equal(runProgress({ id: 'c', finished: 11, total: 10 }), 100)
  assert.equal(runProgress({ id: 'd', status: 'completed' }), 100)
})

test('flattens nested metrics into the four EvalOps result classes', () => {
  const grouped = groupedMetrics({
    retrieval_metrics: { mrr: 0.82, ndcg10: 0.78 },
    answer_quality: { faithfulness: 0.91 },
    cost: { estimated_cost: 0.014, prompt_tokens: 1200 },
    latency: { total_latency_ms: 812, p95_latency_ms: 1100 },
  })
  assert.deepEqual(grouped.retrieval.map((item) => item.name), ['mrr', 'ndcg10'])
  assert.deepEqual(grouped.answer.map((item) => item.name), ['faithfulness'])
  assert.deepEqual(grouped.cost.map((item) => item.name), ['estimated_cost', 'prompt_tokens'])
  assert.deepEqual(grouped.latency.map((item) => item.name), ['total_latency_ms', 'p95_latency_ms'])
})

test('preserves server comparison metadata instead of recomputing a gate', () => {
  const metrics = flattenMetrics([
    {
      name: 'mrr',
      value: 0.7,
      baseline_value: 0.75,
      delta: -0.05,
      ci_low: -0.08,
      ci_high: -0.02,
      status: 'fail',
    },
  ])
  assert.equal(metrics[0].baselineValue, 0.75)
  assert.equal(metrics[0].delta, -0.05)
  assert.equal(metrics[0].ciLow, -0.08)
  assert.equal(metrics[0].status, 'fail')
})

test('cache hit rate excludes unsupported and unknown calls and supports partial hits', () => {
  const rate = cacheHitRateFromCounts([
    { cache_status: 'hit' },
    { cache_status: 'miss' },
    { cache_status: 'partial' },
    { cache_status: 'unsupported' },
    { cache_status: undefined },
  ])
  assert.equal(rate, 0.5)
  assert.equal(canonicalCacheStatus('not_supported'), 'unsupported')
  assert.equal(cacheHitRateFromCounts([{ cache_status: 'unknown' }]), null)
})

test('sorts stages by sequence then stable RAG lifecycle order', () => {
  assert.deepEqual(
    sortStages([{ stage: 'judge' }, { stage: 'retrieval' }, { stage: 'generation' }, { stage: 'rerank' }])
      .map((stage) => stage.stage),
    ['retrieval', 'rerank', 'generation', 'judge'],
  )
  assert.deepEqual(
    sortStages([{ stage: 'judge', sequence: 2 }, { stage: 'retrieval', sequence: 1 }])
      .map((stage) => stage.stage),
    ['retrieval', 'judge'],
  )
})

test('normalizes time series chronologically and builds bounded SVG coordinates', () => {
  const series = normalizeTimeSeries([
    { bucket_start: '2026-08-22T02:00:00Z', calls: 3 },
    { bucket_start: '2026-08-22T01:00:00Z', calls: 1 },
  ], 'calls')
  assert.deepEqual(series.map((point) => point.value), [1, 3])
  assert.equal(polylinePoints([1, 3], 100, 50, 10), '10,40 90,10')
})

test('finds quality/cost Pareto frontier without treating equal points as dominated', () => {
  const frontier = paretoFrontierIds([
    { id: 'cheap', cost: 1, quality: 0.7 },
    { id: 'balanced', cost: 2, quality: 0.9 },
    { id: 'dominated', cost: 3, quality: 0.8 },
    { id: 'best', cost: 4, quality: 0.95 },
  ])
  assert.deepEqual([...frontier], ['cheap', 'balanced', 'best'])
})
