export type LearningNodeStatus = 'unknown' | 'learning' | 'mastered' | 'blind_spot'

export type LearningEvidenceDirection = 'positive' | 'negative' | 'neutral' | string

export type LearningRecommendationFeedback =
  | 'mastered'
  | 'later'
  | 'not_interested'
  | 'start'

export interface LearningNodeState {
  node_slug: string
  alpha: number
  beta: number
  mastery: number
  confidence: number
  status: LearningNodeStatus
  evidence_count: number
  updated_at: string
}

export interface LearningProfileSummary {
  mapped?: number
  unknown: number
  learning: number
  mastered: number
  blind_spot: number
  total: number
  unmapped?: number
  average_mastery?: number
  average_confidence?: number
}

export interface LearningProfile {
  knowledge_base_id: string
  algorithm_version: string
  states: LearningNodeState[]
  summary: LearningProfileSummary
  updated_at: string
  profile?: Record<string, unknown>
}

/**
 * One auditable input to a node's posterior. The service deliberately owns
 * the interpretation of `details`; the UI only presents it as plain text or
 * compact key/value metadata and never derives mastery from it.
 */
export interface LearningEvidence {
  id: string
  knowledge_base_id?: string
  kb_id?: string
  node_slug?: string
  evidence_type: string
  direction: LearningEvidenceDirection
  weight: number
  effective_weight?: number
  mapping_method: string
  mapping_score: number
  mapping_version: string
  occurred_at: string
  created_at?: string
  updated_at?: string
  profile_generation?: number
  half_life_days?: number
  source_ref?: string
  source_title?: string
  fingerprint?: string
  details?: Record<string, unknown> | string | null
  status?: string
  removable?: boolean
}

export interface LearningEvidencePage {
  data: LearningEvidence[]
  total: number
  limit?: number
  offset?: number
}

export interface LearningRecommendation {
  id: string
  kb_id?: string
  node_slug: string
  title: string
  batch_id?: string
  rank?: number
  score: number
  prerequisite_readiness: number
  mastery_gap: number
  graph_importance: number
  interest_affinity?: number
  interest_fit?: number
  difficulty_fit: number
  novelty: number
  explanation: string
  reason_codes?: string[]
  status: string
  feedback?: string
  algorithm_version?: string
  state_revision?: number
  profile_generation?: number
  generated_at?: string
  expires_at?: string
  responded_at?: string
}

export interface LearningRecommendationList {
  data: LearningRecommendation[]
}

export interface LearningRecommendationFeedbackResponse {
  recommendation: LearningRecommendation
  state?: LearningNodeState
  recommendations?: LearningRecommendation[]
}

export interface LearningRubric {
  score?: number
  max_score?: number
  coverage: number
  matched_key_points: string[]
  missing_key_points: string[]
  feedback?: string
  reason_codes?: string[]
  version?: string
}

export type LearningAnswer = string | Record<string, number>

export interface LearningSession {
  quiz?: { version: string; questions: { id: string; prompt: string; options: string[]; source_ref: string; answer?: number; rationale?: string }[] } | null
  id: string
  knowledge_base_id?: string
  node_slug: string
  node_title?: string
  recommendation_id?: string
  material_excerpt?: string
  source_material?: string
  source_refs: string[]
  key_points: string[]
  prompt?: string
  response?: string
  rubric?: LearningRubric
  status: string
  profile_generation?: number
  completed_at?: string
  created_at?: string
  updated_at?: string
}

export interface LearningSessionStartResponse {
  data: LearningSession
}

export interface LearningSessionCompleteResult {
  session: LearningSession
  state: LearningNodeState
  evidence?: LearningEvidence
  rubric: LearningRubric
  recommendations: LearningRecommendation[]
}

export interface LearningSessionCompleteResponse {
  data: LearningSessionCompleteResult
}

export interface LearningEvidenceDeleteResponse {
  success: boolean
  state: LearningNodeState
}

export interface LearningEvidenceRecordResponse {
  evidence?: LearningEvidence
  state?: LearningNodeState
  created: boolean
}

export interface LearningSyncResponse {
  profile: LearningProfile
  [key: string]: unknown
}

export interface LearningProfileDeleteResponse {
  success: boolean
  removed: {
    knowledge_base_id: string
    generation: number
    cleared_at: string
    deleted_evidence: number
    deleted_states: number
    deleted_recommendations: number
    deleted_sessions: number
  }
}

export interface LearningExportPayload {
  exported_at: string
  profile?: Record<string, unknown>
  states: LearningNodeState[]
  evidence: LearningEvidence[]
  tombstones: Array<Record<string, unknown>>
  recommendations: LearningRecommendation[]
  sessions: LearningSession[]
}
