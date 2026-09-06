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
	MemoryAvailable(ctx context.Context) bool
	ListItems(ctx context.Context, status string, limit, offset int) ([]*types.MemoryItem, int64, error)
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
	var stored []*types.LearningNodeState
	evidence, err := s.repo.ListAllEvidence(ctx, scope, knowledgeBaseID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	liveMemory, err := s.currentMemorySources(ctx, evidence)
	if err != nil {
		return nil, err
	}
	pageBySlug := make(map[string]*types.WikiPage)
	for _, page := range pages {
		if learningPage(page) {
			pageBySlug[page.Slug] = page
		}
	}
	grouped := make(map[string][]*types.LearningEvidence)
	for _, row := range evidence {
		if row != nil && row.ProfileGeneration == profile.Generation && evidenceSourceCurrent(row, pageBySlug[row.NodeSlug]) && memorySourceCurrent(row, liveMemory) {
			grouped[row.NodeSlug] = append(grouped[row.NodeSlug], row)
		}
	}
	stored = nil
	for slug, rows := range grouped {
		stored = append(stored, stateFromEvidence(knowledgeBaseID, slug, profile.Generation, profile.StateRevision, rows, now))
	}
	profile.AlgorithmVersion = AlgorithmVersion
	latest, err := s.repo.GetProfile(ctx, scope, knowledgeBaseID)
	if err != nil {
		return nil, err
	}
	if latest == nil || latest.Generation != profile.Generation {
		return nil, interfaces.ErrLearningGenerationStale
	}
	return buildProfileView(profile, pages, stored, evidence, now), nil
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
		if !learningPage(page) {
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

// Index pages are navigation, not learning objectives. A removed source cannot
// continue to establish mastery; its evidence remains exportable for audit.
func learningPage(page *types.WikiPage) bool {
	if page == nil || page.Slug == "" || page.Status == types.WikiPageStatusArchived || page.PageType == types.WikiPageTypeIndex || page.PageType == types.WikiPageTypeSummary {
		return false
	}
	root, _ := page.PageMetadata.Map()
	if metadata, ok := root["learning"].(map[string]any); ok {
		if enabled, ok := metadata["enabled"].(bool); ok && !enabled {
			return false
		}
	}
	return true
}
func evidenceSourceCurrent(row *types.LearningEvidence, page *types.WikiPage) bool {
	if !learningPage(page) {
		return false
	}
	if row.SourceRef == "" || (row.EvidenceType == "memory_association" && strings.HasPrefix(row.SourceRef, "memory:")) {
		return true
	}
	for _, ref := range page.SourceRefs {
		if types.WikiSourceKnowledgeID(ref) == types.WikiSourceKnowledgeID(row.SourceRef) {
			return true
		}
	}
	return false
}

func memorySourceCurrent(row *types.LearningEvidence, sources map[string]bool) bool {
	return !strings.HasPrefix(row.SourceRef, "memory:") || sources[row.SourceRef]
}

// Recheck the caller's active memory, so expired/deleted memories no longer
// contribute even before another explicit sync. Keep the evidence for audit.
func (s *Service) currentMemorySources(ctx context.Context, rows []*types.LearningEvidence) (map[string]bool, error) {
	sources := map[string]bool{}
	needed := false
	for _, row := range rows {
		if row != nil && strings.HasPrefix(row.SourceRef, "memory:") {
			needed = true
			break
		}
	}
	memoryCtx := learningMemoryContext(ctx)
	if !needed || s.memory == nil || !s.memory.MemoryAvailable(memoryCtx) {
		return sources, nil
	}
	for offset := 0; ; {
		items, total, err := s.memory.ListItems(memoryCtx, "active", 200, offset)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if item != nil && item.Status == "active" && (item.ExpiresAt == nil || item.ExpiresAt.After(s.now())) {
				sources["memory:"+item.ID] = true
			}
		}
		offset += len(items)
		if len(items) == 0 || int64(offset) >= total {
			break
		}
	}
	return sources, nil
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
	details := mergeMappingDetails(request.Details, mapping)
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
	fingerprintNode := mapping.NodeSlug
	if request.SourceRef != "" {
		fingerprintNode = ""
	}
	fingerprint := evidenceFingerprint(kbID, request.EvidenceType, fingerprintNode, request.SourceRef, idempotency)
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
	page, err := s.wiki.GetPageBySlug(ctx, knowledgeBaseID, nodeSlug)
	if err != nil {
		return nil, err
	}
	liveMemory, err := s.currentMemorySources(ctx, rows)
	if err != nil {
		return nil, err
	}
	valid := make([]*types.LearningEvidence, 0, len(rows))
	for _, row := range rows {
		if row != nil && row.ProfileGeneration == profile.Generation && evidenceSourceCurrent(row, page) && memorySourceCurrent(row, liveMemory) {
			valid = append(valid, row)
		}
	}
	rows = valid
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
		if !learningPage(page) {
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

func mergeMappingDetails(details types.JSON, mapping MappingResult) types.JSON {
	data := make(map[string]any)
	if len(details) > 0 {
		_ = json.Unmarshal(details, &data)
	}
	if data == nil {
		data = make(map[string]any)
	}
	delete(data, "mapping_candidates")
	data["mapping_rejected"] = mapping.Rejected
	data["mapping_uncertainty"] = "Association confidence is not a calibrated probability of understanding."
	data["runner_up_score"] = 0.0
	if len(mapping.Alternatives) > 0 {
		data["mapping_candidates"] = mapping.Alternatives
	}
	if len(mapping.Alternatives) > 1 {
		data["runner_up_score"] = mapping.Alternatives[1].Score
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
	memoryCtx := learningMemoryContext(ctx)
	if !s.memory.MemoryAvailable(memoryCtx) {
		return &types.LearningSyncResult{Profile: generationProfile}, nil
	}
	var documents []*types.MemoryDocView
	for offset := 0; ; {
		batch, total, readErr := s.memory.ListDocuments(memoryCtx, 200, offset)
		if readErr != nil {
			return nil, readErr
		}
		documents = append(documents, batch...)
		offset += len(batch)
		if len(batch) == 0 || int64(offset) >= total {
			break
		}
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
	for offset := 0; ; {
		items, total, readErr := s.memory.ListItems(memoryCtx, "active", 200, offset)
		if readErr != nil {
			return nil, readErr
		}
		for _, item := range items {
			if item == nil || item.Status != "active" || (item.ExpiresAt != nil && !item.ExpiresAt.After(s.now())) {
				continue
			}
			text := strings.TrimSpace(item.Topic)
			if text == "" {
				text = item.Content
			}
			recorded, recordErr := s.recordEvidence(ctx, recordEvidenceRequest{
				KnowledgeBaseID: knowledgeBaseID, ExpectedGeneration: generationProfile.Generation,
				Mapping: MappingInput{Text: text}, EvidenceType: "memory_association",
				Direction: DirectionPositive, Weight: 0.05, HalfLifeDays: 30,
				OccurredAt: item.UpdatedAt, SourceRef: "memory:" + item.ID,
				IdempotencyKey: "memory-item:" + item.ID,
				Details:        jsonValue(map[string]any{"source": "memory_item", "memory_id": item.ID, "source_message_id": item.SourceMessageID, "basis": "topic_or_content", "uncertainty": "association_only_not_mastery"}),
			})
			if errors.Is(recordErr, interfaces.ErrLearningEvidenceTombstoned) {
				result.Skipped++
				continue
			}
			if recordErr != nil {
				return nil, recordErr
			}
			if recorded.Created {
				result.Imported++
			} else {
				result.Skipped++
			}
			if recorded.Evidence.NodeSlug == "" {
				result.Unmapped++
			}
		}
		offset += len(items)
		if len(items) == 0 || int64(offset) >= total {
			break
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
	view, err := s.GetProfile(ctx, kbID)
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
	latest, err := s.repo.GetProfile(ctx, scope, kbID)
	if err != nil {
		return nil, err
	}
	if profile == nil {
		profile = view.Profile
	}
	if latest == nil || latest.Generation != profile.Generation {
		return nil, interfaces.ErrLearningGenerationStale
	}
	return &types.LearningProfileExport{
		ExportedAt:      s.now(),
		Profile:         profile,
		States:          nonNilStates(view.States),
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

// Shared KB authorization can replace TenantID; personal memory stays in the caller workspace.
func learningMemoryContext(ctx context.Context) context.Context {
	if tenant, ok := types.CallerTenantIDFromContext(ctx); ok {
		return context.WithValue(ctx, types.TenantIDContextKey, tenant)
	}
	return ctx
}
