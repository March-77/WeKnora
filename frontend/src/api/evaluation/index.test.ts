import assert from 'node:assert/strict'
import test from 'node:test'

import { buildEvaluationQuery } from './query.ts'

test('serializes EvalOps filters with snake_case and omits empty values', () => {
  assert.equal(
    buildEvaluationQuery({
      baseline_run_id: 'run/a',
      candidate_run_id: 'run b',
      limit: 50,
      status: '',
      offset: undefined,
    }),
    '?baseline_run_id=run%2Fa&candidate_run_id=run+b&limit=50',
  )
})

test('does not append a question mark for an empty filter set', () => {
  assert.equal(buildEvaluationQuery({}), '')
})
