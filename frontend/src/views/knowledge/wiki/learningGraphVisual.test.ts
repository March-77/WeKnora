import assert from 'node:assert/strict'
import test from 'node:test'

import type { LearningProfile, LearningRecommendation } from '@/types/learning'
import {
  LEARNING_NODE_VISUALS,
  learningNodeVisual,
  learningPercent,
  learningStateMap,
  normalizeLearningStatus,
  plainEvidenceDetails,
  recommendationFactors,
  replaceLearningState,
	wikiSourceKnowledgeId,
} from './learningGraphVisual.ts'

test('all learning states have distinct color, texture and icon encodings', () => {
  const visuals = Object.values(LEARNING_NODE_VISUALS)
  assert.equal(new Set(visuals.map((item) => item.color)).size, 4)
  assert.equal(new Set(visuals.map((item) => item.pattern)).size, 4)
  assert.equal(new Set(visuals.map((item) => item.icon)).size, 4)
})

test('unknown and malformed statuses fail closed to unknown', () => {
  assert.equal(normalizeLearningStatus('mastered'), 'mastered')
  assert.equal(normalizeLearningStatus('made-up'), 'unknown')
  assert.equal(learningNodeVisual(undefined).status, 'unknown')
})

test('percentages and profile states are clamped without mutating server identity', () => {
  assert.equal(learningPercent(1.3), 100)
  assert.equal(learningPercent(-0.2), 0)
  assert.equal(learningPercent(0.555), 56)

  const profile = {
    states: [{ node_slug: 'concept/a', mastery: 2, confidence: -1, status: 'learning', evidence_count: -2 }],
  } as LearningProfile
  const state = learningStateMap(profile).get('concept/a')!
  assert.equal(state.mastery, 1)
  assert.equal(state.confidence, 0)
  assert.equal(state.evidence_count, 0)
})

test('a server-returned node state replaces the prior state and recomputes summary', () => {
  const profile: LearningProfile = {
    knowledge_base_id: 'kb-1',
    algorithm_version: 'v1',
    updated_at: '',
    summary: { unknown: 1, learning: 0, mastered: 0, blind_spot: 0, total: 1 },
    states: [{
      node_slug: 'concept/a', alpha: 1, beta: 1, mastery: 0.5, confidence: 0,
      status: 'unknown', evidence_count: 0, updated_at: '',
    }],
  }
  const next = replaceLearningState(profile, {
    node_slug: 'concept/a', alpha: 4, beta: 1, mastery: 0.8, confidence: 0.7,
    status: 'mastered', evidence_count: 3, updated_at: 'now',
  })!
  assert.equal(next.states[0].status, 'mastered')
	assert.deepEqual(next.summary, {
		unknown: 0,
		learning: 0,
		mastered: 1,
		blind_spot: 0,
		total: 1,
		mapped: 1,
		average_mastery: 0.8,
		average_confidence: 0.7,
	})
})

test('wiki source references expose only the permission-checked knowledge id', () => {
	assert.equal(wikiSourceKnowledgeId('doc-123|Private display title'), 'doc-123')
	assert.equal(wikiSourceKnowledgeId('  doc-456  '), 'doc-456')
	assert.equal(wikiSourceKnowledgeId(null), '')
	assert.equal(wikiSourceKnowledgeId('memory:private-item'), '', 'memory identities must not route to document preview')
})

test('recommendation factors support both interest contract spellings', () => {
  const recommendation = {
    prerequisite_readiness: 1,
    mastery_gap: 0.8,
    graph_importance: 0.7,
    interest_fit: 0.6,
    difficulty_fit: 0.5,
    novelty: 0.4,
  } as LearningRecommendation
  const factors = recommendationFactors(recommendation)
  assert.equal(factors.find((item) => item.key === 'interest_affinity')?.value, 0.6)
})

test('evidence details are rendered as plain lines rather than HTML', () => {
  assert.deepEqual(plainEvidenceDetails({ score: 0.9, note: '<img src=x onerror=alert(1)>' }), [
    'score: 0.9',
    'note: <img src=x onerror=alert(1)>',
  ])
})
