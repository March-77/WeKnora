import type {
  LearningNodeState,
  LearningNodeStatus,
  LearningProfile,
  LearningRecommendation,
} from '@/types/learning'

export interface LearningNodeVisual {
  status: LearningNodeStatus
  color: string
  softColor: string
  pattern: 'dots' | 'diagonal' | 'solid' | 'crosshatch'
  icon: string
  strokeColor: string
  strokeDasharray: string
}

const UNKNOWN_VISUAL: LearningNodeVisual = {
  status: 'unknown',
  color: '#8c8c8c',
  softColor: '#e7e7e7',
  pattern: 'dots',
  icon: '?',
  strokeColor: '#8c8c8c',
  strokeDasharray: '2 2',
}

export const LEARNING_NODE_VISUALS: Record<LearningNodeStatus, LearningNodeVisual> = {
  unknown: UNKNOWN_VISUAL,
  learning: {
    status: 'learning',
    color: '#0052d9',
    softColor: '#d9e7ff',
    pattern: 'diagonal',
    icon: '↗',
    strokeColor: '#0052d9',
    strokeDasharray: '',
  },
  mastered: {
    status: 'mastered',
    color: '#2ba471',
    softColor: '#d8f3e6',
    pattern: 'solid',
    icon: '✓',
    strokeColor: '#2ba471',
    strokeDasharray: '',
  },
  blind_spot: {
    status: 'blind_spot',
    color: '#d54941',
    softColor: '#fde2e0',
    pattern: 'crosshatch',
    icon: '!',
    strokeColor: '#d54941',
    strokeDasharray: '4 2',
  },
}

export function normalizeLearningStatus(value: unknown): LearningNodeStatus {
  if (value === 'learning' || value === 'mastered' || value === 'blind_spot') return value
  return 'unknown'
}

export function learningNodeVisual(status: unknown): LearningNodeVisual {
  return LEARNING_NODE_VISUALS[normalizeLearningStatus(status)]
}

export function learningPatternId(status: unknown): string {
  return `learning-node-${normalizeLearningStatus(status)}`
}

export function clampUnit(value: unknown): number {
  const numeric = Number(value)
  if (!Number.isFinite(numeric)) return 0
  return Math.min(1, Math.max(0, numeric))
}

export function learningPercent(value: unknown): number {
  return Math.round(clampUnit(value) * 100)
}

export function learningStateMap(profile?: LearningProfile | null): Map<string, LearningNodeState> {
  const result = new Map<string, LearningNodeState>()
  for (const state of profile?.states || []) {
    if (!state?.node_slug) continue
    result.set(state.node_slug, {
      ...state,
      status: normalizeLearningStatus(state.status),
      mastery: clampUnit(state.mastery),
      confidence: clampUnit(state.confidence),
      evidence_count: Math.max(0, Number(state.evidence_count) || 0),
    })
  }
  return result
}

export function replaceLearningState(
  profile: LearningProfile | null,
  incoming?: LearningNodeState | null,
): LearningProfile | null {
  if (!profile || !incoming?.node_slug) return profile
  const states = profile.states.filter((state) => state.node_slug !== incoming.node_slug)
  states.push({
    ...incoming,
    status: normalizeLearningStatus(incoming.status),
    mastery: clampUnit(incoming.mastery),
    confidence: clampUnit(incoming.confidence),
  })
  const summary = {
    ...profile.summary,
    unknown: 0,
    learning: 0,
    mastered: 0,
    blind_spot: 0,
    total: states.length,
    mapped: states.filter((state) => state.evidence_count > 0).length,
    average_mastery: states.length
      ? states.reduce((total, state) => total + clampUnit(state.mastery), 0) / states.length
      : 0,
    average_confidence: states.length
      ? states.reduce((total, state) => total + clampUnit(state.confidence), 0) / states.length
      : 0,
  }
  for (const state of states) summary[normalizeLearningStatus(state.status)] += 1
  return { ...profile, states, summary }
}

export function wikiSourceKnowledgeId(sourceRef: unknown): string {
  if (typeof sourceRef !== 'string') return ''
  if (sourceRef.trim().startsWith('memory:')) return ''
  return sourceRef.split('|', 1)[0].trim()
}

export interface RecommendationFactor {
  key:
    | 'prerequisite_readiness'
    | 'mastery_gap'
    | 'graph_importance'
    | 'interest_affinity'
    | 'difficulty_fit'
    | 'novelty'
  value: number
}

export function recommendationFactors(
  recommendation: LearningRecommendation,
): RecommendationFactor[] {
  const factors: RecommendationFactor[] = [
    { key: 'prerequisite_readiness', value: recommendation.prerequisite_readiness },
    { key: 'mastery_gap', value: recommendation.mastery_gap },
    { key: 'graph_importance', value: recommendation.graph_importance },
    {
      key: 'interest_affinity',
      value: recommendation.interest_affinity ?? recommendation.interest_fit ?? 0,
    },
    { key: 'difficulty_fit', value: recommendation.difficulty_fit },
    { key: 'novelty', value: recommendation.novelty },
  ]
  return factors.map((factor) => ({ ...factor, value: clampUnit(factor.value) }))
}

export function plainEvidenceDetails(details: unknown): string[] {
  if (typeof details === 'string') return details.trim() ? [details.trim()] : []
  if (!details || typeof details !== 'object' || Array.isArray(details)) return []
  return Object.entries(details as Record<string, unknown>)
    .filter(([, value]) => value != null && value !== '')
    .map(([key, value]) => `${key}: ${typeof value === 'string' ? value : JSON.stringify(value)}`)
}
