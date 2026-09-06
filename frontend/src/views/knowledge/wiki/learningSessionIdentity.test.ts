import assert from 'node:assert/strict'
import test from 'node:test'
import { nextTick, reactive } from 'vue'
import { watchLearningSessionIdentity } from './learningSessionIdentity.ts'

test('completion refresh preserves answers; a new session or reopening resets them', async () => {
  const props = reactive({ visible: true, session: { id: 'first', response: '' } })
  let answers = { q: 1 }
  let resets = 0
  const stop = watchLearningSessionIdentity(() => props.visible, () => props.session.id, () => {
    answers = { q: -1 }; resets++
  })
  props.session = { id: 'first', response: '{"q":1}' }
  await nextTick()
  assert.deepEqual(answers, { q: 1 })
  assert.equal(resets, 0)
  props.session = { id: 'second', response: '' }
  await nextTick()
  assert.equal(resets, 1)
  props.visible = false
  await nextTick()
  props.visible = true
  await nextTick()
  assert.equal(resets, 3)
  stop()
})
