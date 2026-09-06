<template>
  <aside class="learning-panel" :class="{ collapsed }" :aria-label="t('learningGraph.title')">
    <header class="learning-panel-header">
      <div class="panel-title-wrap">
        <span class="panel-logo" aria-hidden="true"><t-icon name="chart-bubble" /></span>
        <div v-if="!collapsed">
          <div class="panel-title">{{ t('learningGraph.title') }}</div>
          <div class="panel-subtitle">{{ t('learningGraph.subtitle') }}</div>
        </div>
      </div>
      <button
        type="button"
        class="collapse-button"
        :aria-label="collapsed ? t('learningGraph.expandPanel') : t('learningGraph.collapsePanel')"
        :aria-expanded="!collapsed"
        @click="collapsed = !collapsed"
      >
        <t-icon :name="collapsed ? 'chevron-right' : 'chevron-left'" />
      </button>
    </header>

    <div v-if="!collapsed" class="learning-panel-body">
      <t-loading :loading="profileLoading" size="small">
        <div v-if="profileError && !profile" class="learning-unavailable" role="status">
          <t-icon name="info-circle" />
          <span>{{ t('learningGraph.unavailable') }}</span>
          <t-button size="small" variant="text" @click="refresh">{{ t('common.retry') }}</t-button>
        </div>

        <template v-else>
          <section class="profile-summary" :aria-label="t('learningGraph.profileSummary')">
            <div
              v-for="status in statusOrder"
              :key="status"
              class="summary-item"
              :title="t(`learningGraph.status.${status}`)"
            >
              <span class="status-symbol" :class="`status-${status}`" aria-hidden="true">
                {{ learningNodeVisual(status).icon }}
              </span>
              <strong>{{ summaryValue(status) }}</strong>
              <span>{{ t(`learningGraph.status.${status}`) }}</span>
            </div>
          </section>

          <div class="profile-actions">
            <t-tooltip :content="t('learningGraph.actions.syncHint')">
              <t-button
                size="small"
                variant="text"
                :loading="mutationAction === 'sync'"
                :disabled="Boolean(mutationAction)"
                @click="handleSync"
              >
                <template #icon><t-icon name="sync" /></template>
                {{ t('learningGraph.actions.sync') }}
              </t-button>
            </t-tooltip>
            <t-tooltip :content="t('learningGraph.actions.recomputeHint')">
              <t-button
                size="small"
                variant="text"
                :loading="mutationAction === 'recompute'"
                :disabled="Boolean(mutationAction)"
                @click="handleRecompute"
              >
                <template #icon><t-icon name="refresh" /></template>
                {{ t('learningGraph.actions.recompute') }}
              </t-button>
            </t-tooltip>
            <t-button
              size="small"
              variant="text"
              :loading="mutationAction === 'export'"
              :disabled="Boolean(mutationAction)"
              @click="handleExport"
            >
              <template #icon><t-icon name="download" /></template>
              {{ t('learningGraph.actions.export') }}
            </t-button>
            <t-popconfirm
              theme="danger"
              :content="t('learningGraph.actions.clearConfirm')"
              :confirm-btn="{ content: t('learningGraph.actions.clear'), theme: 'danger' }"
              :cancel-btn="t('common.cancel')"
              @confirm="handleClear"
            >
              <t-button
                size="small"
                variant="text"
                theme="danger"
                :loading="mutationAction === 'clear'"
                :disabled="Boolean(mutationAction) || !profile?.summary?.total"
              >
                <template #icon><t-icon name="delete" /></template>
                {{ t('learningGraph.actions.clear') }}
              </t-button>
            </t-popconfirm>
          </div>

          <section v-if="selectedState" class="panel-section selected-node-section">
            <div class="section-heading">
              <div>
                <span class="section-kicker">{{ t('learningGraph.nodeDetail.kicker') }}</span>
                <h3 :title="selectedTitle || selectedSlug">{{ selectedTitle || selectedSlug }}</h3>
              </div>
              <span
                class="status-pill"
                :class="`status-${selectedStatus}`"
                :aria-label="t('learningGraph.nodeAria', nodeAriaValues)"
              >
                <span aria-hidden="true">{{ selectedVisual.icon }}</span>
                {{ t(`learningGraph.status.${selectedStatus}`) }}
              </span>
            </div>

            <div class="mastery-grid">
              <div class="metric-card">
                <span>{{ t('learningGraph.nodeDetail.mastery') }}</span>
                <strong>{{ selectedState ? `${learningPercent(selectedState.mastery)}%` : '—' }}</strong>
                <t-progress
                  :percentage="selectedState ? learningPercent(selectedState.mastery) : 0"
                  :label="false"
                  size="small"
                  :color="selectedVisual.color"
                />
              </div>
              <div class="metric-card">
                <span>{{ t('learningGraph.nodeDetail.confidence') }}</span>
                <strong>{{ selectedState ? `${learningPercent(selectedState.confidence)}%` : '—' }}</strong>
                <t-progress
                  :percentage="selectedState ? learningPercent(selectedState.confidence) : 0"
                  :label="false"
                  size="small"
                  color="var(--td-text-color-placeholder)"
                />
              </div>
            </div>

            <div class="posterior-row">
              <span>{{ t('learningGraph.nodeDetail.posterior') }}</span>
              <code v-if="selectedState">α {{ compactNumber(selectedState.alpha) }} · β {{ compactNumber(selectedState.beta) }}</code>
              <span v-else>—</span>
              <span class="evidence-count">
                {{ t('learningGraph.nodeDetail.evidenceCount', { count: selectedState?.evidence_count || 0 }) }}
              </span>
            </div>

            <t-button
              block
              theme="primary"
              variant="outline"
              :loading="sessionLoading"
              @click="openLearningSession(selectedState.node_slug)"
            >
              <template #icon><t-icon name="play-circle" /></template>
              {{ t('learningGraph.check.start') }}
            </t-button>

          </section>
          <section class="panel-section">
            <t-checkbox v-model="showAllEvidence" @change="loadEvidence(true)">{{ t('learningGraph.evidence.all') }}</t-checkbox>
            <div class="evidence-heading">
              <h4>{{ t('learningGraph.evidence.title') }}</h4>
              <t-button size="small" variant="text" :loading="evidenceLoading" @click="loadEvidence(true)">
                <template #icon><t-icon name="refresh" /></template>
              </t-button>
            </div>

            <div v-if="evidenceError" class="inline-error">{{ t('learningGraph.evidence.loadFailed') }}</div>
            <div v-else-if="!evidenceLoading && evidence.length === 0" class="section-empty">
              {{ t('learningGraph.evidence.empty') }}
            </div>
            <div v-else class="evidence-timeline" aria-live="polite">
              <article v-for="item in evidence" :key="item.id" class="evidence-item">
                <div class="evidence-rail">
                  <span class="evidence-dot" :class="directionClass(item.direction)"></span>
                </div>
                <div class="evidence-content">
                  <div class="evidence-title-row">
                    <strong>{{ evidenceTypeLabel(item.evidence_type) }}</strong>
                    <span class="evidence-weight" :class="directionClass(item.direction)">
                      {{ signedWeight(item.direction, item.effective_weight ?? item.weight) }}
                    </span>
                    <t-popconfirm
                      v-if="item.removable !== false"
                      theme="danger"
                      :content="t('learningGraph.evidence.deleteConfirm')"
                      :confirm-btn="{ content: t('common.delete'), theme: 'danger' }"
                      :cancel-btn="t('common.cancel')"
                      @confirm="handleDeleteEvidence(item.id)"
                    >
                      <button
                        type="button"
                        class="evidence-delete"
                        :aria-label="t('learningGraph.evidence.delete')"
                        :disabled="deletingEvidenceId === item.id"
                      >
                        <t-icon name="delete" />
                      </button>
                    </t-popconfirm>
                  </div>
                  <div class="evidence-meta">
                    <span>{{ formatTime(item.occurred_at || item.created_at || '') }}</span>
                    <span>{{ directionLabel(item.direction) }}</span>
                  </div>
                  <div class="mapping-line">
                    <strong>{{ item.node_slug || t('learningGraph.evidence.unmapped') }}</strong>
                    {{ t('learningGraph.evidence.mapping', {
                      method: item.mapping_method || t('learningGraph.evidence.unknownMapping'),
                      score: learningPercent(item.mapping_score),
                      version: item.mapping_version || '—',
                    }) }}
                  </div>
                  <button
                    v-if="wikiSourceKnowledgeId(item.source_ref)"
                    type="button"
                    class="source-ref"
                    @click="emit('open-source', wikiSourceKnowledgeId(item.source_ref))"
                  >
                    <t-icon name="file" />{{ item.source_title || item.source_ref }}
                  </button>
                  <span v-else-if="item.source_ref" class="source-ref">{{ item.source_ref }}</span>
                  <p v-for="line in plainEvidenceDetails(item.details)" :key="line" class="evidence-detail-line">
                    {{ line }}
                  </p>
                </div>
              </article>
              <t-button
                v-if="evidence.length < evidenceTotal"
                block
                size="small"
                variant="text"
                :loading="evidenceLoading"
                @click="loadEvidence(false)"
              >
                {{ t('learningGraph.evidence.loadMore', { remaining: evidenceTotal - evidence.length }) }}
              </t-button>
            </div>
          </section>

          <section class="panel-section recommendations-section">
            <div class="section-heading recommendations-heading">
              <div>
                <span class="section-kicker">{{ t('learningGraph.recommendations.kicker') }}</span>
                <h3>{{ t('learningGraph.recommendations.title') }}</h3>
              </div>
              <t-button size="small" variant="text" :loading="recommendationsLoading" @click="loadRecommendations">
                <template #icon><t-icon name="refresh" /></template>
              </t-button>
            </div>

            <div v-if="recommendationsError" class="inline-error">
              {{ t('learningGraph.recommendations.loadFailed') }}
            </div>
            <div v-else-if="!recommendationsLoading && recommendations.length === 0" class="section-empty">
              {{ t('learningGraph.recommendations.empty') }}
            </div>
            <article v-for="recommendation in recommendations" :key="recommendation.id" class="recommendation-card">
              <button type="button" class="recommendation-main" @click="focusRecommendation(recommendation)">
                <span class="recommendation-rank">{{ recommendation.rank || recommendations.indexOf(recommendation) + 1 }}</span>
                <span class="recommendation-copy">
                  <strong>{{ recommendation.title || recommendation.node_slug }}</strong>
                  <span>{{ recommendation.explanation || t('learningGraph.recommendations.defaultExplanation') }}</span>
                </span>
                <span class="recommendation-score">{{ learningPercent(recommendation.score) }}</span>
              </button>

              <details class="factor-details">
                <summary>{{ t('learningGraph.recommendations.why') }}</summary>
                <div class="factor-list">
                  <div v-for="factor in recommendationFactors(recommendation)" :key="factor.key" class="factor-row">
                    <span>{{ t(`learningGraph.factors.${factor.key}`) }}</span>
                    <t-progress :percentage="learningPercent(factor.value)" :label="false" size="small" />
                    <strong>{{ learningPercent(factor.value) }}</strong>
                  </div>
                </div>
              </details>

              <div class="recommendation-actions">
                <t-button
                  size="small"
                  variant="text"
                  :loading="feedbackLoading === `${recommendation.id}:mastered`"
                  @click="handleFeedback(recommendation, 'mastered')"
                >
                  {{ t('learningGraph.feedback.mastered') }}
                </t-button>
                <t-button
                  size="small"
                  variant="text"
                  :loading="feedbackLoading === `${recommendation.id}:later`"
                  @click="handleFeedback(recommendation, 'later')"
                >
                  {{ t('learningGraph.feedback.later') }}
                </t-button>
                <t-button
                  size="small"
                  variant="text"
                  :loading="feedbackLoading === `${recommendation.id}:not_interested`"
                  @click="handleFeedback(recommendation, 'not_interested')"
                >
                  {{ t('learningGraph.feedback.notInterested') }}
                </t-button>
                <t-button
                  size="small"
                  theme="primary"
                  :loading="feedbackLoading === `${recommendation.id}:start`"
                  @click="handleFeedback(recommendation, 'start')"
                >
                  {{ t('learningGraph.feedback.start') }}
                </t-button>
              </div>
            </article>
          </section>
        </template>
      </t-loading>
    </div>

    <LearningCheckDialog
      v-model:visible="checkVisible"
      :session="activeSession"
      :result="checkResult"
      :loading="sessionLoading"
      :submitting="sessionSubmitting"
      @submit="completeSession"
    />
  </aside>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'

import {
  clearLearningProfile,
  completeLearningSession,
  deleteLearningEvidence,
  exportLearningProfile,
  getLearningProfile,
  listLearningEvidence,
  listLearningRecommendations,
  recomputeLearningProfile,
  recordLearningEvidence,
  startLearningSession,
  submitLearningRecommendationFeedback,
  syncLearningFromMemory,
} from '@/api/learning'
import type {
  LearningEvidence,
  LearningNodeState,
  LearningNodeStatus,
  LearningProfile,
  LearningRecommendation,
  LearningRecommendationFeedback,
  LearningSession,
  LearningSessionCompleteResult,
} from '@/types/learning'
import LearningCheckDialog from './LearningCheckDialog.vue'
import { LearningRequestScope } from './learningRequestScope'
import {
  learningNodeVisual,
  learningPercent,
  learningStateMap,
  normalizeLearningStatus,
  plainEvidenceDetails,
  recommendationFactors,
  replaceLearningState,
  wikiSourceKnowledgeId,
} from './learningGraphVisual'

const props = defineProps<{
  knowledgeBaseId: string
  selectedSlug?: string
  selectedTitle?: string
}>()

const emit = defineEmits<{
  (event: 'focus-node', slug: string): void
  (event: 'open-source', knowledgeId: string): void
  (event: 'profile-update', profile: LearningProfile): void
  (event: 'profile-cleared'): void
  (event: 'availability-change', available: boolean): void
  (event: 'state-update', state: LearningNodeState): void
}>()

const { t, te } = useI18n()
const showAllEvidence = ref(true)
const collapsed = ref(false)
const profile = ref<LearningProfile | null>(null)
const profileLoading = ref(false)
const profileError = ref('')
const recommendations = ref<LearningRecommendation[]>([])
const recommendationsLoading = ref(false)
const recommendationsError = ref('')
const evidence = ref<LearningEvidence[]>([])
const evidenceTotal = ref(0)
const evidenceLoading = ref(false)
const evidenceError = ref('')
const deletingEvidenceId = ref('')
const mutationAction = ref('')
const feedbackLoading = ref('')
const checkVisible = ref(false)
const activeSession = ref<LearningSession | null>(null)
const checkResult = ref<LearningSessionCompleteResult | null>(null)
const sessionLoading = ref(false)
const sessionSubmitting = ref(false)
const requestScope = new LearningRequestScope()
let profileRequest = 0
let evidenceRequest = 0
let recommendationRequest = 0

const statusOrder: LearningNodeStatus[] = ['unknown', 'learning', 'mastered', 'blind_spot']
const stateBySlug = computed(() => learningStateMap(profile.value))
const selectedState = computed(() => props.selectedSlug ? stateBySlug.value.get(props.selectedSlug) || null : null)
const selectedStatus = computed(() => normalizeLearningStatus(selectedState.value?.status))
const selectedVisual = computed(() => learningNodeVisual(selectedStatus.value))
const nodeAriaValues = computed(() => ({
  title: props.selectedTitle || props.selectedSlug || '',
  status: t(`learningGraph.status.${selectedStatus.value}`),
  mastery: selectedState.value ? learningPercent(selectedState.value.mastery) : 0,
  confidence: selectedState.value ? learningPercent(selectedState.value.confidence) : 0,
}))

function unwrapPayload<T>(response: unknown): T {
  const raw = response as any
  if (raw && raw.success !== undefined && raw.data !== undefined) return raw.data as T
  return raw as T
}

function normalizeEvidencePage(response: unknown): { data: LearningEvidence[]; total: number } {
  const raw = response as any
  const payload = raw?.success !== undefined && raw?.data && !Array.isArray(raw.data)
    ? raw.data
    : raw
  if (Array.isArray(payload?.data)) return { data: payload.data, total: Number(payload.total) || payload.data.length }
  if (Array.isArray(payload)) return { data: payload, total: payload.length }
  return { data: [], total: 0 }
}

function normalizeRecommendations(response: unknown): LearningRecommendation[] {
  const raw = response as any
  const payload = raw?.success !== undefined ? raw.data : raw
  if (Array.isArray(payload)) return payload
  if (Array.isArray(payload?.data)) return payload.data
  return []
}

function summaryValue(status: LearningNodeStatus): number {
  return Number(profile.value?.summary?.[status]) || 0
}

function compactNumber(value: number): string {
  if (!Number.isFinite(Number(value))) return '0'
  return Number(value).toFixed(2).replace(/\.00$/, '')
}

function formatTime(value: string): string {
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return new Intl.DateTimeFormat(undefined, {
    year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
  }).format(date)
}

function directionClass(direction: string): string {
  if (direction === 'negative') return 'negative'
  if (direction === 'positive') return 'positive'
  return 'neutral'
}

function signedWeight(direction: string, weight: number): string {
  const value = Number(weight) || 0
  const sign = direction === 'negative' ? '−' : direction === 'positive' ? '+' : ''
  return `${sign}${Math.abs(value).toFixed(2)}`
}

function directionLabel(direction: string): string {
  const key = `learningGraph.evidence.direction.${directionClass(direction)}`
  return t(key)
}

function evidenceTypeLabel(type: string): string {
  const key = `learningGraph.evidence.types.${type || 'unknown'}`
  return te(key) ? t(key) : (type || t('learningGraph.evidence.types.unknown'))
}

function applyProfile(next: LearningProfile) {
  if (!next || !Array.isArray(next.states)) return
  profile.value = next
  profileError.value = ''
  emit('availability-change', true)
  emit('profile-update', next)
}

function applyServerState(state?: LearningNodeState | null) {
  if (!state?.node_slug) return
  profile.value = replaceLearningState(profile.value, state)
  emit('state-update', state)
  if (profile.value) emit('profile-update', profile.value)
}

async function loadProfile() {
  const request = ++profileRequest
  profileLoading.value = true
  const current = requestScope.capture()
  try {
    const response = await getLearningProfile(props.knowledgeBaseId)
    if (!current() || request !== profileRequest) return
    const next = unwrapPayload<LearningProfile>(response)
    if (!next || !Array.isArray(next.states)) throw new Error('invalid learning profile')
    applyProfile(next)
  } catch (error: any) {
    if (!current()) return
    if (!current() || request !== profileRequest) return
    profileError.value = error?.message || 'load failed'
    emit('availability-change', false)
  } finally {
    if (!current()) return
    if (request === profileRequest) profileLoading.value = false
  }
}

async function loadRecommendations() {
  const request = ++recommendationRequest
  recommendationsLoading.value = true
  recommendationsError.value = ''
  const current = requestScope.capture()
  try {
    const response = await listLearningRecommendations(props.knowledgeBaseId, 5)
    if (!current()) return
    if (request !== recommendationRequest) return
    recommendations.value = normalizeRecommendations(response)
  } catch (error: any) {
    if (!current()) return
    recommendationsError.value = error?.message || 'load failed'
  } finally {
    if (!current()) return
    recommendationsLoading.value = false
  }
}

async function loadEvidence(reset = true) {
  const request = ++evidenceRequest
  evidenceLoading.value = true
  evidenceError.value = ''
  const offset = reset ? 0 : evidence.value.length
  const current = requestScope.capture()
  try {
    const page = normalizeEvidencePage(await listLearningEvidence(props.knowledgeBaseId, {
      node_slug: showAllEvidence.value ? undefined : props.selectedSlug || undefined,
      limit: 20,
      offset,
    }))
    if (!current() || request !== evidenceRequest) return
    evidence.value = reset ? page.data : [...evidence.value, ...page.data]
    evidenceTotal.value = page.total
  } catch (error: any) {
    if (!current()) return
    if (!current() || request !== evidenceRequest) return
    evidenceError.value = error?.message || 'load failed'
    if (reset) {
      evidence.value = []
      evidenceTotal.value = 0
    }
  } finally {
    if (!current()) return
    if (request === evidenceRequest) evidenceLoading.value = false
  }
}

async function refresh() {
  await Promise.allSettled([loadProfile(), loadRecommendations()])
  await loadEvidence(true)
}

async function handleSync() {
  mutationAction.value = 'sync'
  const current = requestScope.capture()
  try {
    const raw = unwrapPayload<any>(await syncLearningFromMemory(props.knowledgeBaseId))
    if (!current()) return
    const next = raw?.profile || raw
    if (!current()) return
    if (next?.states) applyProfile(next)
    else await loadProfile()
    await Promise.allSettled([loadRecommendations(), loadEvidence(true)])
    MessagePlugin.success(t('learningGraph.messages.synced'))
  } catch (error: any) {
    if (!current()) return
    MessagePlugin.error(error?.message || t('learningGraph.messages.syncFailed'))
  } finally {
    if (!current()) return
    mutationAction.value = ''
  }
}

async function handleRecompute() {
  mutationAction.value = 'recompute'
  const current = requestScope.capture()
  try {
    const next = unwrapPayload<LearningProfile>(await recomputeLearningProfile(props.knowledgeBaseId))
    if (!current()) return
    if (next?.states) applyProfile(next)
    else await loadProfile()
    await Promise.allSettled([loadRecommendations(), loadEvidence(true)])
    MessagePlugin.success(t('learningGraph.messages.recomputed'))
  } catch (error: any) {
    if (!current()) return
    MessagePlugin.error(error?.message || t('learningGraph.messages.recomputeFailed'))
  } finally {
    if (!current()) return
    mutationAction.value = ''
  }
}

async function handleExport() {
  mutationAction.value = 'export'
  const current = requestScope.capture()
  try {
    const payload = unwrapPayload<any>(await exportLearningProfile(props.knowledgeBaseId))
    if (!current()) return
    const blob = new Blob([JSON.stringify(payload || {}, null, 2)], { type: 'application/json' })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = `weknora-learning-profile-${props.knowledgeBaseId}-${new Date().toISOString().slice(0, 10)}.json`
    link.click()
    URL.revokeObjectURL(url)
    MessagePlugin.success(t('learningGraph.messages.exported'))
  } catch (error: any) {
    if (!current()) return
    MessagePlugin.error(error?.message || t('learningGraph.messages.exportFailed'))
  } finally {
    if (!current()) return
    mutationAction.value = ''
  }
}

async function handleClear() {
  mutationAction.value = 'clear'
  const current = requestScope.capture()
  try {
    await clearLearningProfile(props.knowledgeBaseId)
    if (!current()) return
    requestScope.invalidate()
    profileRequest++; evidenceRequest++; recommendationRequest++
    checkVisible.value = false
    activeSession.value = null
    checkResult.value = null
    sessionLoading.value = false
    sessionSubmitting.value = false
    mutationAction.value = ''
    evidence.value = []
    evidenceTotal.value = 0
    recommendations.value = []
    profile.value = null
    emit('profile-cleared')
    await refresh()
    MessagePlugin.success(t('learningGraph.messages.cleared'))
  } catch (error: any) {
    if (!current()) return
    MessagePlugin.error(error?.message || t('learningGraph.messages.clearFailed'))
  } finally {
    if (!current()) return
    mutationAction.value = ''
  }
}

async function handleDeleteEvidence(id: string) {
  if (!id || deletingEvidenceId.value) return
  deletingEvidenceId.value = id
  const current = requestScope.capture()
  try {
    const response = unwrapPayload<any>(await deleteLearningEvidence(props.knowledgeBaseId, id))
    if (!current()) return
    applyServerState(response?.state)
    evidence.value = evidence.value.filter((item) => item.id !== id)
    evidenceTotal.value = Math.max(0, evidenceTotal.value - 1)
    await Promise.allSettled([loadProfile(), loadRecommendations()])
    MessagePlugin.success(t('learningGraph.messages.evidenceDeleted'))
  } catch (error: any) {
    if (!current()) return
    MessagePlugin.error(error?.message || t('learningGraph.messages.evidenceDeleteFailed'))
  } finally {
    if (!current()) return
    deletingEvidenceId.value = ''
  }
}

async function handleFeedback(
  recommendation: LearningRecommendation,
  action: LearningRecommendationFeedback,
) {
  const loadingKey = `${recommendation.id}:${action}`
  if (feedbackLoading.value) return
  feedbackLoading.value = loadingKey
  const current = requestScope.capture()
  try {
    const response = unwrapPayload<any>(await submitLearningRecommendationFeedback(
      props.knowledgeBaseId,
      recommendation.id,
      action,
    ))
    // Never infer a state from the action. In particular, a self-report of
    // "mastered" remains weak evidence until the service returns a state.
    if (!current()) return
    applyServerState(response?.state)
    if (Array.isArray(response?.recommendations)) recommendations.value = response.recommendations
    else await loadRecommendations()
    if (!current()) return
    if (action === 'start') await openLearningSession(recommendation.node_slug)
    else MessagePlugin.success(t(`learningGraph.messages.feedback.${action}`))
  } catch (error: any) {
    if (!current()) return
    MessagePlugin.error(error?.message || t('learningGraph.messages.feedbackFailed'))
  } finally {
    if (!current()) return
    feedbackLoading.value = ''
  }
}

async function focusRecommendation(recommendation: LearningRecommendation) {
  emit('focus-node', recommendation.node_slug)
  const current = requestScope.capture()
  try {
    const response = unwrapPayload<any>(await recordLearningEvidence(props.knowledgeBaseId, {
      node_slug: recommendation.node_slug,
      evidence_type: 'recommendation_open',
      idempotency_key: `recommendation-open:${recommendation.id}`,
    }))
    if (!current()) return
    applyServerState(response?.state)
    if (props.selectedSlug === recommendation.node_slug) await loadEvidence(true)
  } catch {
    // Opening a recommendation must remain usable if optional telemetry is
    // unavailable; the service-side recommendation itself is still durable.
  }
}

async function openLearningSession(nodeSlug: string) {
  if (!nodeSlug || sessionLoading.value) return
  checkVisible.value = true
  checkResult.value = null
  activeSession.value = null
  sessionLoading.value = true
  const current = requestScope.capture()
  try {
    const response = unwrapPayload<any>(await startLearningSession(props.knowledgeBaseId, nodeSlug))
    if (!current()) return
    activeSession.value = response?.data?.id ? response.data : response
    if (!activeSession.value?.id) throw new Error('invalid learning session')
  } catch (error: any) {
    if (!current()) return
    checkVisible.value = false
    MessagePlugin.error(error?.message || t('learningGraph.messages.sessionStartFailed'))
  } finally {
    if (!current()) return
    sessionLoading.value = false
  }
}

async function completeSession(explanation: string | Record<string, number>) {
  if (!activeSession.value?.id || sessionSubmitting.value) return
  sessionSubmitting.value = true
  const current = requestScope.capture()
  try {
    const response = unwrapPayload<any>(await completeLearningSession(
      props.knowledgeBaseId,
      activeSession.value.id,
      explanation,
    ))
    if (!current()) return
    const result: LearningSessionCompleteResult = response?.data?.session ? response.data : response
    if (!result?.state || !result?.rubric) throw new Error('invalid learning result')
    checkResult.value = result
    activeSession.value = result.session
    applyServerState(result.state)
    if (Array.isArray(result.recommendations)) recommendations.value = result.recommendations
    await loadEvidence(true)
    MessagePlugin.success(t('learningGraph.messages.sessionCompleted'))
  } catch (error: any) {
    if (!current()) return
    MessagePlugin.error(error?.message || t('learningGraph.messages.sessionCompleteFailed'))
  } finally {
    if (!current()) return
    sessionSubmitting.value = false
  }
}

watch(() => props.knowledgeBaseId, () => {
  requestScope.invalidate()
  profileRequest++; evidenceRequest++; recommendationRequest++
  checkVisible.value = false
  activeSession.value = null
  checkResult.value = null
  mutationAction.value = ''
  sessionLoading.value = false
  sessionSubmitting.value = false
  feedbackLoading.value = ''
  deletingEvidenceId.value = ''
  profile.value = null
  evidence.value = []
  recommendations.value = []
  refresh()
})

watch(() => props.selectedSlug, () => {
  evidence.value = []
  evidenceTotal.value = 0
  loadEvidence(true)
})

onMounted(refresh)
onUnmounted(() => requestScope.invalidate())

defineExpose({ refresh })
</script>

<style scoped lang="less">
.learning-panel {
  position: absolute;
  left: 16px;
  bottom: 16px;
  z-index: 12;
  width: 380px;
  max-height: calc(100% - 84px);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  border: 1px solid var(--td-component-stroke);
  border-radius: 10px;
  background: color-mix(in srgb, var(--td-bg-color-container) 96%, transparent);
  box-shadow: var(--td-shadow-2);
  backdrop-filter: blur(8px);
  transition: width 0.2s ease;

  &.collapsed {
    width: 52px;
  }
}

.learning-panel-header {
  min-height: 52px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 10px;
  border-bottom: 1px solid var(--td-component-stroke);
}

.panel-title-wrap {
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 9px;
}

.panel-logo {
  width: 30px;
  height: 30px;
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 8px;
  color: var(--td-brand-color);
  background: var(--td-brand-color-light);
}

.panel-title {
  color: var(--td-text-color-primary);
  font-size: 13px;
  font-weight: 600;
}

.panel-subtitle {
  overflow: hidden;
  color: var(--td-text-color-placeholder);
  font-size: 10px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.collapse-button,
.evidence-delete {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 0;
  color: var(--td-text-color-placeholder);
  background: transparent;
  cursor: pointer;
}

.collapse-button {
  width: 28px;
  height: 28px;
  flex-shrink: 0;
  border-radius: 6px;

  &:hover {
    color: var(--td-brand-color);
    background: var(--td-bg-color-secondarycontainer);
  }
}

.learning-panel-body {
  min-height: 0;
  overflow-y: auto;
  padding: 10px;
}

.learning-unavailable,
.inline-error,
.section-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  min-height: 54px;
  padding: 8px;
  color: var(--td-text-color-placeholder);
  font-size: 12px;
  text-align: center;
}

.profile-summary {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 6px;
}

.summary-item {
  min-width: 0;
  display: grid;
  grid-template-columns: 18px 1fr;
  align-items: center;
  column-gap: 4px;
  padding: 7px 6px;
  border-radius: 7px;
  background: var(--td-bg-color-secondarycontainer);

  strong {
    color: var(--td-text-color-primary);
    font-size: 13px;
    font-variant-numeric: tabular-nums;
  }

  > span:last-child {
    grid-column: 1 / -1;
    overflow: hidden;
    margin-top: 3px;
    color: var(--td-text-color-placeholder);
    font-size: 10px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}

.status-symbol {
  width: 16px;
  height: 16px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1.5px solid currentColor;
  border-radius: 50%;
  font-size: 10px;
  font-weight: 700;

  &.status-unknown { color: #8c8c8c; background: radial-gradient(#8c8c8c 1px, transparent 1px) 0 0 / 4px 4px; }
  &.status-learning { color: #0052d9; background: repeating-linear-gradient(135deg, #d9e7ff 0 3px, #fff 3px 5px); }
  &.status-mastered { color: #2ba471; background: #d8f3e6; }
  &.status-blind_spot { color: #d54941; background: repeating-linear-gradient(45deg, #fde2e0 0 2px, #fff 2px 4px); }
}

.profile-actions {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 2px;
  margin: 7px 0 4px;

  :deep(.t-button) {
    padding-left: 5px;
    padding-right: 5px;
    font-size: 11px;
  }
}

.panel-section {
  margin-top: 10px;
  padding-top: 10px;
  border-top: 1px solid var(--td-component-stroke);
}

.section-heading {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 9px;

  h3 {
    max-width: 230px;
    overflow: hidden;
    margin: 2px 0 0;
    color: var(--td-text-color-primary);
    font-size: 13px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}

.section-kicker {
  color: var(--td-text-color-placeholder);
  font-size: 9px;
  letter-spacing: 0.05em;
  text-transform: uppercase;
}

.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
  border: 1px solid currentColor;
  border-radius: 12px;
  padding: 3px 7px;
  font-size: 10px;

  &.status-unknown { color: #8c8c8c; }
  &.status-learning { color: #0052d9; }
  &.status-mastered { color: #2ba471; }
  &.status-blind_spot { color: #d54941; }
}

.mastery-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 7px;
}

.metric-card {
  display: grid;
  grid-template-columns: 1fr auto;
  align-items: center;
  gap: 6px;
  padding: 7px 8px;
  border-radius: 7px;
  background: var(--td-bg-color-secondarycontainer);

  > span {
    color: var(--td-text-color-secondary);
    font-size: 10px;
  }

  > strong {
    color: var(--td-text-color-primary);
    font-size: 12px;
    font-variant-numeric: tabular-nums;
  }

  :deep(.t-progress) {
    grid-column: 1 / -1;
  }
}

.posterior-row {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 7px 0;
  color: var(--td-text-color-placeholder);
  font-size: 10px;

  code {
    color: var(--td-text-color-secondary);
    font-family: inherit;
  }

  .evidence-count {
    margin-left: auto;
  }
}

.evidence-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 12px;

  h4 {
    margin: 0;
    color: var(--td-text-color-primary);
    font-size: 11px;
  }
}

.evidence-item {
  display: flex;
}

.evidence-rail {
  position: relative;
  width: 18px;
  flex-shrink: 0;

  &::after {
    content: '';
    position: absolute;
    top: 12px;
    bottom: -4px;
    left: 6px;
    width: 1px;
    background: var(--td-component-stroke);
  }
}

.evidence-item:last-child .evidence-rail::after {
  display: none;
}

.evidence-dot {
  position: relative;
  z-index: 1;
  width: 7px;
  height: 7px;
  display: block;
  margin: 9px 0 0 3px;
  border-radius: 50%;
  background: var(--td-text-color-placeholder);
  box-shadow: 0 0 0 3px var(--td-bg-color-container);

  &.positive { background: var(--td-success-color); }
  &.negative { background: var(--td-error-color); }
}

.evidence-content {
  min-width: 0;
  flex: 1;
  padding: 6px 6px 10px;
}

.evidence-title-row {
  display: flex;
  align-items: center;
  gap: 6px;

  strong {
    min-width: 0;
    flex: 1;
    overflow: hidden;
    color: var(--td-text-color-primary);
    font-size: 11px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}

.evidence-weight {
  color: var(--td-text-color-placeholder);
  font-size: 10px;
  font-variant-numeric: tabular-nums;

  &.positive { color: var(--td-success-color); }
  &.negative { color: var(--td-error-color); }
}

.evidence-delete {
  width: 20px;
  height: 20px;
  border-radius: 4px;

  &:hover { color: var(--td-error-color); background: var(--td-error-color-light); }
}

.evidence-meta,
.mapping-line {
  display: flex;
  gap: 8px;
  margin-top: 3px;
  color: var(--td-text-color-placeholder);
  font-size: 9px;
  line-height: 1.4;
}

.source-ref {
  max-width: 100%;
  display: flex;
  align-items: center;
  gap: 4px;
  overflow: hidden;
  margin-top: 4px;
  padding: 0;
  border: 0;
  color: var(--td-brand-color);
  background: transparent;
  font-size: 10px;
  text-overflow: ellipsis;
  white-space: nowrap;
  cursor: pointer;
}

.evidence-detail-line {
  margin: 3px 0 0;
  color: var(--td-text-color-secondary);
  font-size: 9px;
  line-height: 1.4;
  overflow-wrap: anywhere;
}

.recommendations-heading {
  align-items: center;
}

.recommendation-card {
  margin-bottom: 8px;
  overflow: hidden;
  border: 1px solid var(--td-component-stroke);
  border-radius: 8px;
  background: var(--td-bg-color-container);
}

.recommendation-main {
  width: 100%;
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 9px;
  border: 0;
  background: transparent;
  text-align: left;
  cursor: pointer;

  &:hover { background: var(--td-bg-color-secondarycontainer); }
}

.recommendation-rank {
  width: 20px;
  height: 20px;
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 6px;
  color: var(--td-brand-color);
  background: var(--td-brand-color-light);
  font-size: 10px;
  font-weight: 600;
}

.recommendation-copy {
  min-width: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 3px;

  strong {
    overflow: hidden;
    color: var(--td-text-color-primary);
    font-size: 11px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  span {
    display: -webkit-box;
    overflow: hidden;
    color: var(--td-text-color-secondary);
    font-size: 10px;
    line-height: 1.45;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
  }
}

.recommendation-score {
  color: var(--td-brand-color);
  font-size: 10px;
  font-weight: 600;
}

.factor-details {
  margin: 0 9px 7px;

  summary {
    color: var(--td-text-color-placeholder);
    font-size: 9px;
    cursor: pointer;
  }
}

.factor-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin-top: 6px;
}

.factor-row {
  display: grid;
  grid-template-columns: 78px 1fr 24px;
  align-items: center;
  gap: 5px;
  color: var(--td-text-color-secondary);
  font-size: 9px;

  strong {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
}

.recommendation-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 0;
  padding: 5px 7px;
  border-top: 1px solid var(--td-component-stroke);

  :deep(.t-button) {
    padding-left: 5px;
    padding-right: 5px;
    font-size: 9px;
  }
}

@media (max-width: 900px) {
  .learning-panel {
    width: min(360px, calc(100% - 32px));
  }
}
</style>
