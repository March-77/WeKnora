import assert from 'node:assert/strict'
import { test } from 'node:test'
import { LearningRequestScope } from './learningRequestScope.ts'

test('a delayed response cannot update a cleared or different knowledge base', async () => {
  const scope = new LearningRequestScope()
  const current = scope.capture()
  const response = Promise.resolve({ privateNode: 'old-kb-node' })
  scope.invalidate()
  const received = await response
  const visible = current() ? received : null
  assert.equal(visible, null)
  assert.equal(scope.capture()(), true)
})
