package learning

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

var (
	ErrInvalidEvidence        = errors.New("learning: invalid evidence")
	ErrUnsupportedEvidence    = errors.New("learning: unsupported public evidence type")
	ErrLearningObjectNotFound = errors.New("learning: object not found")
	ErrInvalidFeedback        = errors.New("learning: invalid recommendation feedback")
	ErrSessionAlreadyClosed   = errors.New("learning: session is not active")
)

const (
	maxEvidenceListLimit = 200
	defaultEvidenceLimit = 50
	maxEvidenceDetails   = 4096
	maxIdempotencyKey    = 128
	maxExplanationRunes  = 8000
	maxMaterialRunes     = 1400
)

// Service joins the evidence repository with the existing Wiki graph and
// long-term memory. WikiPageService is the authorization-filtered source of
// candidate nodes; MemoryService contributes only weak interest/source data.
type Service struct {
	repo   interfaces.LearningRepository
	wiki   learningWikiReader
	memory learningMemoryReader
	now    func() time.Time
}

type learningWikiReader interface {
	ListAllPages(ctx context.Context, knowledgeBaseID string) ([]*types.WikiPage, error)
	GetPageBySlug(ctx context.Context, knowledgeBaseID, slug string) (*types.WikiPage, error)
}

type learningMemoryReader interface {
	ListDocuments(ctx context.Context, limit, offset int) ([]*types.MemoryDocView, int64, error)
	RetrievalContextFor(ctx context.Context) interfaces.RetrievalContext
}

func NewService(
	repo interfaces.LearningRepository,
	wiki interfaces.WikiPageService,
	memory interfaces.MemoryService,
) interfaces.LearningService {
	return &Service{repo: repo, wiki: wiki, memory: memory, now: func() time.Time { return time.Now().UTC() }}
}

// ResolveScope anchors personal state to the immutable caller workspace. A KB
// access guard may temporarily rewrite TenantID to a shared KB owner; the
// caller-tenant key intentionally survives that rewrite. Non-HTTP/background
// contexts fall back to TenantID for compatibility.
func ResolveScope(ctx context.Context) (interfaces.LearningScope, error) {
	tenantID, ok := types.CallerTenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		return interfaces.LearningScope{}, interfaces.ErrInvalidLearningScope
	}
	principal, ok := types.PrincipalFromContext(ctx)
	if !ok || principal.StorageID() == "" {
		return interfaces.LearningScope{}, interfaces.ErrInvalidLearningScope
	}
	return interfaces.LearningScope{TenantID: tenantID, SubjectID: principal.StorageID()}, nil
}

func (s *Service) GetProfile(ctx context.Context, knowledgeBaseID string) (*types.LearningProfileView, error) {
	scope, err := ResolveScope(ctx)
	if err != nil {
		return nil, err
	}
	knowledgeBaseID = strings.TrimSpace(knowledgeBaseID)
	if knowledgeBaseID == "" {
		return nil, ErrInvalidEvidence
	}
	profile, err := s.repo.EnsureProfile(ctx, scope, knowledgeBaseID)
	if err != nil {
		return nil, err
	}
	pages, err := s.wiki.ListAllPages(ctx, knowledgeBaseID)
	if err != nil {
		return nil, err
	}
	stored, err := s.repo.ListNodeStates(ctx, scope, knowledgeBaseID)
	if err != nil {
		return nil, err
	}
	evidence, err := s.repo.ListAllEvidence(ctx, scope, knowledgeBaseID)
	if err != nil {
		return nil, err
	}
	return buildProfileView(profile, pages, stored, evidence, s.now()), nil
}

func buildProfileView(
	profile *types.LearningProfileRecord,
	pages []*types.WikiPage,
	stored []*types.LearningNodeState,
	evidence []*types.LearningEvidence,
	now time.Time,
) *types.LearningProfileView {
	stateBySlug := make(map[string]*types.LearningNodeState, len(stored))
	for _, state := range stored {
		if state != nil && state.NodeSlug != "" {
			stateBySlug[state.NodeSlug] = state
		}
	}
	view := &types.LearningProfileView{
		KnowledgeBaseID:  profile.KnowledgeBaseID,
		AlgorithmVersion: profile.AlgorithmVersion,
		UpdatedAt:        profile.UpdatedAt,
		Profile:          profile,
	}
	for _, page := range pages {
		if page == nil || page.Slug == "" || page.Status == types.WikiPageStatusArchived {
			continue
		}
		state := stateBySlug[page.Slug]
		if state == nil {
			state = &types.LearningNodeState{
				KnowledgeBaseID:  page.KnowledgeBaseID,
				NodeSlug:         page.Slug,
				Alpha:            1,
				Beta:             1,
				Mastery:          0.5,
				Status:           StatusUnknown,
				AlgorithmVersion: AlgorithmVersion,
				RecomputedAt:     now,
			}
		}
		view.States = append(view.States, state)
	}
	sort.Slice(view.States, func(i, j int) bool { return view.States[i].NodeSlug < view.States[j].NodeSlug })
	view.Summary.TotalNodes = len(view.States)
	for _, state := range view.States {
		if state.EvidenceCount > 0 {
			view.Summary.MappedNodes++
		}
		view.Summary.AverageMastery += state.Mastery
		view.Summary.AverageConfidence += state.Confidence
		switch state.Status {
		case StatusMastered:
			view.Summary.MasteredCount++
		case StatusBlindSpot:
			view.Summary.BlindSpotCount++
		case StatusLearning:
			view.Summary.LearningCount++
		default:
			view.Summary.UnknownCount++
		}
	}
	if len(view.States) > 0 {
		view.Summary.AverageMastery /= float64(len(view.States))
		view.Summary.AverageConfidence /= float64(len(view.States))
	}
	for _, item := range evidence {
		if item != nil && item.NodeSlug == "" {
			view.Summary.UnmappedEvidence++
		}
	}
	if view.States == nil {
		view.States = []*types.LearningNodeState{}
	}
	return view
}

func (s *Service) ListEvidence(
	ctx context.Context, knowledgeBaseID, nodeSlug string, limit, offset int,
) (*types.LearningEvidenceList, error) {
	scope, err := ResolveScope(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = defaultEvidenceLimit
	}
	if limit > maxEvidenceListLimit {
		limit = maxEvidenceListLimit
	}
	if offset < 0 {
		offset = 0
	}
	items, total, err := s.repo.ListEvidence(
		ctx, scope, strings.TrimSpace(knowledgeBaseID), strings.TrimSpace(nodeSlug), limit, offset,
	)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []*types.LearningEvidence{}
	}
	return &types.LearningEvidenceList{Data: items, Total: total, Limit: limit, Offset: offset}, nil
}

func (s *Service) RecordEvidence(
	ctx context.Context, knowledgeBaseID string, input types.LearningEvidenceInput,
) (*types.LearningRecordResult, error) {
	weight, direction, halfLife, err := publicEvidencePolicy(input.EvidenceType)
	if err != nil {
		return nil, err
	}
	details, err := sanitizeDetails(input.Details)
	if err != nil {
		return nil, err
	}
	return s.recordEvidence(ctx, recordEvidenceRequest{
		KnowledgeBaseID: knowledgeBaseID,
		Mapping:         MappingInput{NodeSlug: input.NodeSlug, SourceRef: input.SourceRef},
		EvidenceType:    input.EvidenceType,
		Direction:       direction,
		Weight:          weight,
		HalfLifeDays:    halfLife,
		OccurredAt:      input.OccurredAt,
		SourceRef:       input.SourceRef,
		IdempotencyKey:  input.IdempotencyKey,
		Details:         details,
	})
}

func publicEvidencePolicy(evidenceType string) (float64, string, float64, error) {
	switch strings.TrimSpace(evidenceType) {
	case types.LearningEvidenceTypeDocumentView:
		return 0.08, DirectionPositive, 14, nil
	case types.LearningEvidenceTypeRecommendationOpen:
		return 0.05, DirectionPositive, 14, nil
	default:
		return 0, "", 0, ErrUnsupportedEvidence
	}
}

type recordEvidenceRequest struct {
	KnowledgeBaseID string
	// ExpectedGeneration pins work that began from an earlier profile snapshot.
	// Zero is reserved for synchronous public events that intentionally use the
	// current generation. The repository rejects a non-zero stale value.
	ExpectedGeneration int64
	Mapping            MappingInput
	EvidenceType       string
	Direction          string
	Weight             float64
	HalfLifeDays       float64
	OccurredAt         time.Time
	SourceRef          string
	IdempotencyKey     string
	Details            types.JSON
}

func (s *Service) recordEvidence(
	ctx context.Context, request recordEvidenceRequest,
) (*types.LearningRecordResult, error) {
	scope, err := ResolveScope(ctx)
	if err != nil {
		return nil, err
	}
	kbID := strings.TrimSpace(request.KnowledgeBaseID)
	if kbID == "" || strings.TrimSpace(request.EvidenceType) == "" ||
		(request.Direction != DirectionPositive && request.Direction != DirectionNegative) ||
		boundedEvidenceWeight(request.Weight) == 0 {
		return nil, ErrInvalidEvidence
	}
	profile, err := s.repo.EnsureProfile(ctx, scope, kbID)
	if err != nil {
		return nil, err
	}
	pages, err := s.wiki.ListAllPages(ctx, kbID)
	if err != nil {
		return nil, err
	}
	mapping := MapEvidence(request.Mapping, pageCandidates(pages))
	details := mergeMappingDetails(request.Details, mapping.Alternatives)
	occurredAt := request.OccurredAt.UTC()
	if occurredAt.IsZero() || occurredAt.After(s.now()) {
		occurredAt = s.now()
	}
	idempotency := strings.TrimSpace(request.IdempotencyKey)
	if utf8.RuneCountInString(idempotency) > maxIdempotencyKey {
		idempotency = string([]rune(idempotency)[:maxIdempotencyKey])
	}
	if idempotency == "" {
		idempotency = occurredAt.Format("2006-01-02")
	}
	fingerprint := evidenceFingerprint(
		kbID, request.EvidenceType, mapping.NodeSlug, request.SourceRef, idempotency,
	)
	generation := request.ExpectedGeneration
	if generation == 0 {
		generation = profile.Generation
	}
	evidence := &types.LearningEvidence{
		ID:                uuid.NewString(),
		KnowledgeBaseID:   kbID,
		NodeSlug:          mapping.NodeSlug,
		EvidenceType:      request.EvidenceType,
		Direction:         request.Direction,
		Weight:            boundedEvidenceWeight(request.Weight),
		MappingMethod:     mapping.Method,
		MappingScore:      mapping.Score,
		MappingVersion:    mapping.Version,
		OccurredAt:        occurredAt,
		HalfLifeDays:      request.HalfLifeDays,
		SourceRef:         strings.TrimSpace(request.SourceRef),
		Fingerprint:       fingerprint,
		Details:           details,
		ProfileGeneration: generation,
	}
	if mapping.Rejected {
		// Preserve unclassified provenance without letting it affect a node.
		evidence.NodeSlug = ""
		evidence.Direction = types.LearningEvidenceDirectionNeutral
		evidence.Weight = 0
	}
	stored, created, err := s.repo.UpsertEvidence(ctx, scope, kbID, evidence)
	if err != nil {
		return nil, err
	}
	result := &types.LearningRecordResult{Evidence: stored, Created: created}
	if stored != nil && stored.NodeSlug != "" {
		state, recomputeErr := s.recomputeNode(ctx, scope, kbID, stored.NodeSlug)
		if recomputeErr != nil {
			return nil, recomputeErr
		}
		result.State = state
	}
	return result, nil
}

func (s *Service) DeleteEvidence(
	ctx context.Context, knowledgeBaseID, evidenceID string,
) (*types.LearningNodeState, error) {
	scope, err := ResolveScope(ctx)
	if err != nil {
		return nil, err
	}
	kbID := strings.TrimSpace(knowledgeBaseID)
	evidence, err := s.repo.GetEvidence(ctx, scope, kbID, strings.TrimSpace(evidenceID))
	if err != nil {
		return nil, err
	}
	if evidence == nil {
		return nil, ErrLearningObjectNotFound
	}
	if _, err = s.repo.DeleteEvidence(ctx, scope, kbID, evidence.ID, "user_deleted"); err != nil {
		return nil, err
	}
	if evidence.NodeSlug == "" {
		return nil, nil
	}
	return s.recomputeNode(ctx, scope, kbID, evidence.NodeSlug)
}

func (s *Service) Recompute(ctx context.Context, knowledgeBaseID string) (*types.LearningProfileView, error) {
	scope, err := ResolveScope(ctx)
	if err != nil {
		return nil, err
	}
	kbID := strings.TrimSpace(knowledgeBaseID)
	profile, err := s.repo.EnsureProfile(ctx, scope, kbID)
	if err != nil {
		return nil, err
	}
	evidence, err := s.repo.ListAllEvidence(ctx, scope, kbID)
	if err != nil {
		return nil, err
	}
	if err = s.repo.DeleteNodeStates(ctx, scope, kbID); err != nil {
		return nil, err
	}
	revision, err := s.repo.BumpProfileStateRevision(ctx, scope, kbID)
	if err != nil {
		return nil, err
	}
	grouped := make(map[string][]*types.LearningEvidence)
	for _, item := range evidence {
		if item != nil && item.NodeSlug != "" {
			grouped[item.NodeSlug] = append(grouped[item.NodeSlug], item)
		}
	}
	for slug, rows := range grouped {
		state := stateFromEvidence(kbID, slug, profile.Generation, revision, rows, s.now())
		if err = s.repo.UpsertNodeState(ctx, scope, kbID, state); err != nil {
			return nil, err
		}
	}
	return s.GetProfile(ctx, kbID)
}

func (s *Service) recomputeNode(
	ctx context.Context, scope interfaces.LearningScope, knowledgeBaseID, nodeSlug string,
) (*types.LearningNodeState, error) {
	profile, err := s.repo.EnsureProfile(ctx, scope, knowledgeBaseID)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListNodeEvidence(ctx, scope, knowledgeBaseID, nodeSlug)
	if err != nil {
		return nil, err
	}
	revision, err := s.repo.BumpProfileStateRevision(ctx, scope, knowledgeBaseID)
	if err != nil {
		return nil, err
	}
	state := stateFromEvidence(knowledgeBaseID, nodeSlug, profile.Generation, revision, rows, s.now())
	if err = s.repo.UpsertNodeState(ctx, scope, knowledgeBaseID, state); err != nil {
		return nil, err
	}
	return state, nil
}

func stateFromEvidence(
	kbID, nodeSlug string,
	generation, revision int64,
	rows []*types.LearningEvidence,
	now time.Time,
) *types.LearningNodeState {
	points := make([]EvidencePoint, 0, len(rows))
	var lastEvidenceAt *time.Time
	for _, row := range rows {
		if row == nil {
			continue
		}
		points = append(points, EvidencePoint{
			EvidenceType: row.EvidenceType,
			Direction:    row.Direction,
			Weight:       row.Weight,
			OccurredAt:   row.OccurredAt,
			HalfLifeDays: row.HalfLifeDays,
		})
		if lastEvidenceAt == nil || row.OccurredAt.After(*lastEvidenceAt) {
			stamp := row.OccurredAt
			lastEvidenceAt = &stamp
		}
	}
	snapshot := CalculateMastery(points, now)
	return &types.LearningNodeState{
		ID:                uuid.NewString(),
		KnowledgeBaseID:   kbID,
		NodeSlug:          nodeSlug,
		Alpha:             snapshot.Alpha,
		Beta:              snapshot.Beta,
		Mastery:           snapshot.Mastery,
		Confidence:        snapshot.Confidence,
		Status:            snapshot.Status,
		EvidenceCount:     snapshot.EvidenceCount,
		LastEvidenceAt:    lastEvidenceAt,
		AlgorithmVersion:  AlgorithmVersion,
		ProfileGeneration: generation,
		StateRevision:     revision,
		RecomputedAt:      now,
	}
}

func pageCandidates(pages []*types.WikiPage) []MappingCandidate {
	candidates := make([]MappingCandidate, 0, len(pages))
	for _, page := range pages {
		if page == nil || page.Slug == "" || page.Status == types.WikiPageStatusArchived {
			continue
		}
		candidates = append(candidates, MappingCandidate{
			Slug:       page.Slug,
			Title:      page.Title,
			PageType:   page.PageType,
			Aliases:    append([]string(nil), page.Aliases...),
			SourceRefs: append([]string(nil), page.SourceRefs...),
		})
	}
	return candidates
}

func evidenceFingerprint(parts ...string) string {
	hash := sha256.New()
	for _, part := range parts {
		hash.Write([]byte(strings.TrimSpace(part)))
		hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func sanitizeDetails(details types.JSON) (types.JSON, error) {
	if len(details) == 0 {
		return nil, nil
	}
	if len(details) > maxEvidenceDetails || !json.Valid(details) {
		return nil, ErrInvalidEvidence
	}
	copyOf := append([]byte(nil), details...)
	return types.JSON(copyOf), nil
}

func mergeMappingDetails(details types.JSON, alternatives []MappingAlternative) types.JSON {
	data := make(map[string]any)
	if len(details) > 0 {
		_ = json.Unmarshal(details, &data)
	}
	if len(alternatives) > 0 {
		data["mapping_candidates"] = alternatives
	}
	if len(data) == 0 {
		return nil
	}
	encoded, _ := json.Marshal(data)
	return types.JSON(encoded)
}

func jsonValue(value any) types.JSON {
	encoded, _ := json.Marshal(value)
	return types.JSON(encoded)
}

func (s *Service) SyncFromMemory(ctx context.Context, knowledgeBaseID string) (*types.LearningSyncResult, error) {
	if s.memory == nil {
		return &types.LearningSyncResult{}, nil
	}
	scope, err := ResolveScope(ctx)
	if err != nil {
		return nil, err
	}
	generationProfile, err := s.repo.EnsureProfile(ctx, scope, strings.TrimSpace(knowledgeBaseID))
	if err != nil {
		return nil, err
	}
	documents, _, err := s.memory.ListDocuments(ctx, 200, 0)
	if err != nil {
		return nil, err
	}
	result := &types.LearningSyncResult{}
	for _, document := range documents {
		if document == nil || document.KnowledgeBaseID != knowledgeBaseID || document.KnowledgeID == "" {
			continue
		}
		recorded, recordErr := s.recordEvidence(ctx, recordEvidenceRequest{
			KnowledgeBaseID:    knowledgeBaseID,
			ExpectedGeneration: generationProfile.Generation,
			Mapping:            MappingInput{SourceRef: document.KnowledgeID},
			EvidenceType:       types.LearningEvidenceTypeSourceUsed,
			Direction:          DirectionPositive,
			Weight:             0.18,
			HalfLifeDays:       60,
			OccurredAt:         document.LastUsedAt,
			SourceRef:          document.KnowledgeID,
			IdempotencyKey:     "memory-affinity:" + document.ID,
			Details:            jsonValue(map[string]any{"hits": document.Hits, "source": "memory_doc_affinity"}),
		})
		if recordErr != nil {
			if errors.Is(recordErr, interfaces.ErrLearningEvidenceTombstoned) {
				result.Skipped++
				continue
			}
			return nil, recordErr
		}
		if recorded.Evidence != nil && recorded.Evidence.NodeSlug == "" {
			result.Unmapped++
		}
		if recorded.Created {
			result.Imported++
		} else {
			result.Skipped++
		}
	}
	profile, err := s.GetProfile(ctx, knowledgeBaseID)
	if err != nil {
		return nil, err
	}
	result.Profile = profile.Profile
	result.Recomputed = profile.Summary.MappedNodes
	return result, nil
}

// ObserveAnswerSources records one weak event per answer and source document.
// It deliberately runs after Memory.RecordAnswerSources so familiarity and
// learning use the same provenance but retain different semantics.
func (s *Service) ObserveAnswerSources(ctx context.Context, messageID string, refs []types.MemoryDocAffinity) {
	messageID = strings.TrimSpace(messageID)
	generations := make(map[string]int64)
	for _, ref := range refs {
		if ref.KnowledgeBaseID == "" || ref.KnowledgeID == "" {
			continue
		}
		generation, known := generations[ref.KnowledgeBaseID]
		if !known {
			scope, scopeErr := ResolveScope(ctx)
			if scopeErr != nil {
				logger.Warnf(ctx, "learning: resolve answer-source scope failed: %v", scopeErr)
				return
			}
			profile, profileErr := s.repo.EnsureProfile(ctx, scope, ref.KnowledgeBaseID)
			if profileErr != nil {
				logger.Warnf(ctx, "learning: load answer-source generation failed: %v", profileErr)
				return
			}
			generation = profile.Generation
			generations[ref.KnowledgeBaseID] = generation
		}
		_, err := s.recordEvidence(ctx, recordEvidenceRequest{
			KnowledgeBaseID:    ref.KnowledgeBaseID,
			ExpectedGeneration: generation,
			Mapping:            MappingInput{SourceRef: ref.KnowledgeID},
			EvidenceType:       types.LearningEvidenceTypeSourceUsed,
			Direction:          DirectionPositive,
			Weight:             0.12,
			HalfLifeDays:       45,
			OccurredAt:         s.now(),
			SourceRef:          ref.KnowledgeID,
			IdempotencyKey:     "answer:" + messageID + ":" + ref.KnowledgeID,
			Details:            jsonValue(map[string]any{"message_id": messageID, "source": "answer_reference"}),
		})
		if err != nil && !errors.Is(err, interfaces.ErrLearningEvidenceTombstoned) {
			logger.Warnf(ctx, "learning: record answer source %s failed: %v", ref.KnowledgeID, err)
		}
	}
}

func (s *Service) Export(ctx context.Context, knowledgeBaseID string) (*types.LearningProfileExport, error) {
	scope, err := ResolveScope(ctx)
	if err != nil {
		return nil, err
	}
	kbID := strings.TrimSpace(knowledgeBaseID)
	profile, err := s.repo.GetProfile(ctx, scope, kbID)
	if err != nil {
		return nil, err
	}
	states, err := s.repo.ListNodeStates(ctx, scope, kbID)
	if err != nil {
		return nil, err
	}
	evidence, err := s.repo.ListAllEvidence(ctx, scope, kbID)
	if err != nil {
		return nil, err
	}
	tombstones, err := s.repo.ListEvidenceTombstones(ctx, scope, kbID)
	if err != nil {
		return nil, err
	}
	recommendations, err := s.repo.ListAllRecommendations(ctx, scope, kbID)
	if err != nil {
		return nil, err
	}
	sessions, err := s.repo.ListSessions(ctx, scope, kbID)
	if err != nil {
		return nil, err
	}
	return &types.LearningProfileExport{
		ExportedAt:      s.now(),
		Profile:         profile,
		States:          nonNilStates(states),
		Evidence:        nonNilEvidence(evidence),
		Tombstones:      nonNilTombstones(tombstones),
		Recommendations: nonNilRecommendations(recommendations),
		Sessions:        nonNilSessions(sessions),
	}, nil
}

func (s *Service) Clear(ctx context.Context, knowledgeBaseID string) (*types.LearningClearResult, error) {
	scope, err := ResolveScope(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ClearProfile(ctx, scope, strings.TrimSpace(knowledgeBaseID), "user_cleared_profile")
}

func nonNilStates(items []*types.LearningNodeState) []*types.LearningNodeState {
	if items == nil {
		return []*types.LearningNodeState{}
	}
	return items
}
func nonNilEvidence(items []*types.LearningEvidence) []*types.LearningEvidence {
	if items == nil {
		return []*types.LearningEvidence{}
	}
	return items
}
func nonNilTombstones(items []*types.LearningEvidenceTombstone) []*types.LearningEvidenceTombstone {
	if items == nil {
		return []*types.LearningEvidenceTombstone{}
	}
	return items
}
func nonNilRecommendations(items []*types.LearningRecommendation) []*types.LearningRecommendation {
	if items == nil {
		return []*types.LearningRecommendation{}
	}
	return items
}
func nonNilSessions(items []*types.LearningSession) []*types.LearningSession {
	if items == nil {
		return []*types.LearningSession{}
	}
	return items
}

// Compile-time assertion remains near the implementation rather than only in
// container wiring, so interface drift fails a focused package build.
var _ interfaces.LearningService = (*Service)(nil)
