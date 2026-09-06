import { del, get, post } from '@/utils/request'
import type {
  LearningEvidenceDeleteResponse,
  LearningEvidencePage,
  LearningEvidenceRecordResponse,
  LearningExportPayload,
  LearningProfile,
  LearningProfileDeleteResponse,
  LearningRecommendationFeedback,
  LearningRecommendationFeedbackResponse,
  LearningRecommendationList,
  LearningSessionCompleteResponse,
  LearningSessionStartResponse,
  LearningSyncResponse,
} from '@/types/learning'

function learningBase(kbId: string): string {
  return `/api/v1/knowledgebase/${encodeURIComponent(kbId)}/learning`
}

export function getLearningProfile(kbId: string) {
  return get<LearningProfile>(`${learningBase(kbId)}/profile`)
}

export function listLearningEvidence(
  kbId: string,
  params: { node_slug?: string; limit?: number; offset?: number } = {},
) {
  const query = new URLSearchParams()
  if (params.node_slug) query.set('node_slug', params.node_slug)
  if (params.limit != null) query.set('limit', String(params.limit))
  if (params.offset != null) query.set('offset', String(params.offset))
  const suffix = query.toString() ? `?${query.toString()}` : ''
  return get<LearningEvidencePage>(`${learningBase(kbId)}/evidence${suffix}`)
}

export function deleteLearningEvidence(kbId: string, evidenceId: string) {
  return del<LearningEvidenceDeleteResponse>(
    `${learningBase(kbId)}/evidence/${encodeURIComponent(evidenceId)}`,
  )
}

export function recordLearningEvidence(
  kbId: string,
  input: {
    node_slug: string
    evidence_type: 'document_view' | 'recommendation_open'
    idempotency_key?: string
  },
) {
  return post<LearningEvidenceRecordResponse>(`${learningBase(kbId)}/evidence`, input)
}

export function syncLearningFromMemory(kbId: string) {
  return post<LearningSyncResponse>(`${learningBase(kbId)}/sync`, {})
}

export function recomputeLearningProfile(kbId: string) {
  return post<LearningProfile>(`${learningBase(kbId)}/recompute`, {})
}

export function listLearningRecommendations(kbId: string, limit = 5) {
  const query = new URLSearchParams({ limit: String(limit) })
  return get<LearningRecommendationList>(`${learningBase(kbId)}/recommendations?${query}`)
}

export function submitLearningRecommendationFeedback(
  kbId: string,
  recommendationId: string,
  action: LearningRecommendationFeedback,
) {
  return post<LearningRecommendationFeedbackResponse>(
    `${learningBase(kbId)}/recommendations/${encodeURIComponent(recommendationId)}/feedback`,
    { action },
  )
}

export function startLearningSession(kbId: string, nodeSlug: string) {
  return post<LearningSessionStartResponse>(`${learningBase(kbId)}/sessions`, {
    node_slug: nodeSlug,
  })
}

export function completeLearningSession(kbId: string, sessionId: string, explanation: string | Record<string, number>) {
  return post<LearningSessionCompleteResponse>(
    `${learningBase(kbId)}/sessions/${encodeURIComponent(sessionId)}/complete`,
    typeof explanation === 'string' ? { explanation } : { answers: explanation },
  )
}

export function exportLearningProfile(kbId: string) {
  return get<LearningExportPayload>(`${learningBase(kbId)}/export`)
}

export function clearLearningProfile(kbId: string) {
  return del<LearningProfileDeleteResponse>(`${learningBase(kbId)}/profile`)
}
