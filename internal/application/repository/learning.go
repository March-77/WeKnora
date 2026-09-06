package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type learningRepository struct {
	db *gorm.DB
}

// NewLearningRepository creates the Learning Graph persistence adapter.
func NewLearningRepository(db *gorm.DB) interfaces.LearningRepository {
	return &learningRepository{db: db}
}

func validateLearningScope(scope interfaces.LearningScope, knowledgeBaseID string) error {
	if !scope.Valid() || strings.TrimSpace(knowledgeBaseID) == "" {
		return interfaces.ErrInvalidLearningScope
	}
	return nil
}

func learningScoped(
	db *gorm.DB, scope interfaces.LearningScope, knowledgeBaseID string,
) *gorm.DB {
	return db.Where(
		"tenant_id = ? AND subject_id = ? AND knowledge_base_id = ?",
		scope.TenantID, scope.SubjectID, knowledgeBaseID,
	)
}

func (r *learningRepository) scoped(
	ctx context.Context, scope interfaces.LearningScope, knowledgeBaseID string,
) *gorm.DB {
	return learningScoped(r.db.WithContext(ctx), scope, knowledgeBaseID)
}

func getLearningProfile(
	db *gorm.DB, scope interfaces.LearningScope, knowledgeBaseID string, lock bool,
) (*types.LearningProfileRecord, error) {
	var profile types.LearningProfileRecord
	query := learningScoped(db, scope, knowledgeBaseID)
	if lock {
		query = query.Clauses(forUpdateClause())
	}
	if err := query.First(&profile).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &profile, nil
}

func ensureLearningProfile(
	db *gorm.DB, scope interfaces.LearningScope, knowledgeBaseID string,
) (*types.LearningProfileRecord, error) {
	profile := &types.LearningProfileRecord{
		ID:               uuid.NewString(),
		TenantID:         scope.TenantID,
		SubjectID:        scope.SubjectID,
		KnowledgeBaseID:  knowledgeBaseID,
		Generation:       1,
		AlgorithmVersion: types.LearningAlgorithmVersion,
	}
	if err := db.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "tenant_id"}, {Name: "subject_id"}, {Name: "knowledge_base_id"},
		},
		DoNothing: true,
	}).Create(profile).Error; err != nil {
		return nil, err
	}
	return getLearningProfile(db, scope, knowledgeBaseID, false)
}

func (r *learningRepository) EnsureProfile(
	ctx context.Context, scope interfaces.LearningScope, knowledgeBaseID string,
) (*types.LearningProfileRecord, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, err
	}
	return ensureLearningProfile(r.db.WithContext(ctx), scope, knowledgeBaseID)
}

func (r *learningRepository) GetProfile(
	ctx context.Context, scope interfaces.LearningScope, knowledgeBaseID string,
) (*types.LearningProfileRecord, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, err
	}
	return getLearningProfile(r.db.WithContext(ctx), scope, knowledgeBaseID, false)
}

func (r *learningRepository) BumpProfileStateRevision(
	ctx context.Context, scope interfaces.LearningScope, knowledgeBaseID string,
) (int64, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return 0, err
	}
	var revision int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := ensureLearningProfile(tx, scope, knowledgeBaseID); err != nil {
			return err
		}
		profile, err := getLearningProfile(tx, scope, knowledgeBaseID, true)
		if err != nil {
			return err
		}
		if profile == nil {
			return errors.New("learning profile vanished after ensure")
		}
		revision = profile.StateRevision + 1
		return learningScoped(tx, scope, knowledgeBaseID).
			Model(&types.LearningProfileRecord{}).
			Updates(map[string]interface{}{
				"state_revision": revision,
				"updated_at":     time.Now(),
			}).Error
	})
	return revision, err
}

func (r *learningRepository) UpsertEvidence(
	ctx context.Context,
	scope interfaces.LearningScope,
	knowledgeBaseID string,
	evidence *types.LearningEvidence,
) (*types.LearningEvidence, bool, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, false, err
	}
	if evidence == nil || strings.TrimSpace(evidence.Fingerprint) == "" {
		return nil, false, errors.New("learning: evidence fingerprint is required")
	}

	candidate := *evidence
	candidate.ID = strings.TrimSpace(candidate.ID)
	if candidate.ID == "" {
		candidate.ID = uuid.NewString()
	}
	candidate.TenantID = scope.TenantID
	candidate.SubjectID = scope.SubjectID
	candidate.KnowledgeBaseID = knowledgeBaseID
	candidate.Fingerprint = strings.TrimSpace(candidate.Fingerprint)
	if candidate.OccurredAt.IsZero() {
		candidate.OccurredAt = time.Now()
	}
	if candidate.MappingMethod == "" {
		candidate.MappingMethod = types.LearningMappingMethodUnmapped
	}

	var (
		stored  *types.LearningEvidence
		created bool
	)
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := ensureLearningProfile(tx, scope, knowledgeBaseID); err != nil {
			return err
		}
		profile, err := getLearningProfile(tx, scope, knowledgeBaseID, true)
		if err != nil {
			return err
		}
		if profile == nil {
			return errors.New("learning profile vanished after ensure")
		}
		if candidate.ProfileGeneration == 0 {
			candidate.ProfileGeneration = profile.Generation
		} else if candidate.ProfileGeneration != profile.Generation {
			return interfaces.ErrLearningGenerationStale
		}

		var tombstoneCount int64
		if err := learningScoped(tx, scope, knowledgeBaseID).
			Model(&types.LearningEvidenceTombstone{}).
			Where("fingerprint = ?", candidate.Fingerprint).
			Count(&tombstoneCount).Error; err != nil {
			return err
		}
		if tombstoneCount > 0 {
			return interfaces.ErrLearningEvidenceTombstoned
		}

		result := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{
				{Name: "tenant_id"}, {Name: "subject_id"}, {Name: "knowledge_base_id"}, {Name: "fingerprint"},
			},
			DoNothing: true,
		}).Create(&candidate)
		if result.Error != nil {
			return result.Error
		}
		created = result.RowsAffected == 1

		var row types.LearningEvidence
		if err := learningScoped(tx, scope, knowledgeBaseID).
			Where("fingerprint = ?", candidate.Fingerprint).
			First(&row).Error; err != nil {
			return err
		}
		stored = &row
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return stored, created, nil
}

func (r *learningRepository) ListEvidence(
	ctx context.Context,
	scope interfaces.LearningScope,
	knowledgeBaseID, nodeSlug string,
	limit, offset int,
) ([]*types.LearningEvidence, int64, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, 0, err
	}
	query := r.scoped(ctx, scope, knowledgeBaseID).Model(&types.LearningEvidence{})
	if nodeSlug != "" {
		query = query.Where("node_slug = ?", nodeSlug)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	var rows []*types.LearningEvidence
	if err := query.Order("occurred_at DESC, id ASC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func (r *learningRepository) ListAllEvidence(
	ctx context.Context, scope interfaces.LearningScope, knowledgeBaseID string,
) ([]*types.LearningEvidence, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, err
	}
	var rows []*types.LearningEvidence
	err := r.scoped(ctx, scope, knowledgeBaseID).
		Order("occurred_at ASC, id ASC").Find(&rows).Error
	return rows, err
}

func (r *learningRepository) GetEvidence(
	ctx context.Context, scope interfaces.LearningScope, knowledgeBaseID, evidenceID string,
) (*types.LearningEvidence, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(evidenceID) == "" {
		return nil, nil
	}
	var evidence types.LearningEvidence
	if err := r.scoped(ctx, scope, knowledgeBaseID).
		Where("id = ?", evidenceID).First(&evidence).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &evidence, nil
}

func (r *learningRepository) DeleteEvidence(
	ctx context.Context,
	scope interfaces.LearningScope,
	knowledgeBaseID, evidenceID, reason string,
) (*types.LearningEvidenceTombstone, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(evidenceID) == "" {
		return nil, nil
	}

	var tombstone *types.LearningEvidenceTombstone
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		profile, err := getLearningProfile(tx, scope, knowledgeBaseID, true)
		if err != nil || profile == nil {
			return err
		}
		var evidence types.LearningEvidence
		if err := learningScoped(tx, scope, knowledgeBaseID).
			Where("id = ?", evidenceID).First(&evidence).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}

		row := &types.LearningEvidenceTombstone{
			ID:                uuid.NewString(),
			TenantID:          scope.TenantID,
			SubjectID:         scope.SubjectID,
			KnowledgeBaseID:   knowledgeBaseID,
			EvidenceID:        evidence.ID,
			Fingerprint:       evidence.Fingerprint,
			ProfileGeneration: profile.Generation,
			Reason:            strings.TrimSpace(reason),
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{
				{Name: "tenant_id"}, {Name: "subject_id"}, {Name: "knowledge_base_id"}, {Name: "fingerprint"},
			},
			DoNothing: true,
		}).Create(row).Error; err != nil {
			return err
		}
		if err := learningScoped(tx, scope, knowledgeBaseID).
			Where("id = ?", evidence.ID).Delete(&types.LearningEvidence{}).Error; err != nil {
			return err
		}
		var stored types.LearningEvidenceTombstone
		if err := learningScoped(tx, scope, knowledgeBaseID).
			Where("fingerprint = ?", evidence.Fingerprint).First(&stored).Error; err != nil {
			return err
		}
		tombstone = &stored
		return nil
	})
	return tombstone, err
}

func (r *learningRepository) HasEvidenceTombstone(
	ctx context.Context, scope interfaces.LearningScope, knowledgeBaseID, fingerprint string,
) (bool, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return false, err
	}
	if strings.TrimSpace(fingerprint) == "" {
		return false, nil
	}
	var count int64
	err := r.scoped(ctx, scope, knowledgeBaseID).
		Model(&types.LearningEvidenceTombstone{}).
		Where("fingerprint = ?", strings.TrimSpace(fingerprint)).Count(&count).Error
	return count > 0, err
}

func (r *learningRepository) ListEvidenceTombstones(
	ctx context.Context, scope interfaces.LearningScope, knowledgeBaseID string,
) ([]*types.LearningEvidenceTombstone, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, err
	}
	var rows []*types.LearningEvidenceTombstone
	err := r.scoped(ctx, scope, knowledgeBaseID).
		Order("created_at ASC, id ASC").Find(&rows).Error
	return rows, err
}

func (r *learningRepository) ListNodeEvidence(
	ctx context.Context, scope interfaces.LearningScope, knowledgeBaseID, nodeSlug string,
) ([]*types.LearningEvidence, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(nodeSlug) == "" {
		return []*types.LearningEvidence{}, nil
	}
	var rows []*types.LearningEvidence
	err := r.scoped(ctx, scope, knowledgeBaseID).
		Where("node_slug = ?", nodeSlug).
		Order("occurred_at ASC, id ASC").Find(&rows).Error
	return rows, err
}

func (r *learningRepository) ListNodeStates(
	ctx context.Context, scope interfaces.LearningScope, knowledgeBaseID string,
) ([]*types.LearningNodeState, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, err
	}
	var states []*types.LearningNodeState
	err := r.scoped(ctx, scope, knowledgeBaseID).
		Order("node_slug ASC").Find(&states).Error
	return states, err
}

func (r *learningRepository) GetNodeState(
	ctx context.Context, scope interfaces.LearningScope, knowledgeBaseID, nodeSlug string,
) (*types.LearningNodeState, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(nodeSlug) == "" {
		return nil, nil
	}
	var state types.LearningNodeState
	if err := r.scoped(ctx, scope, knowledgeBaseID).
		Where("node_slug = ?", nodeSlug).First(&state).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &state, nil
}

func (r *learningRepository) UpsertNodeState(
	ctx context.Context,
	scope interfaces.LearningScope,
	knowledgeBaseID string,
	state *types.LearningNodeState,
) error {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return err
	}
	if state == nil || strings.TrimSpace(state.NodeSlug) == "" {
		return errors.New("learning: node slug is required")
	}
	candidate := *state
	if candidate.ID == "" {
		candidate.ID = uuid.NewString()
	}
	candidate.TenantID = scope.TenantID
	candidate.SubjectID = scope.SubjectID
	candidate.KnowledgeBaseID = knowledgeBaseID
	if candidate.AlgorithmVersion == "" {
		candidate.AlgorithmVersion = types.LearningAlgorithmVersion
	}
	if candidate.RecomputedAt.IsZero() {
		candidate.RecomputedAt = time.Now()
	}

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := ensureLearningProfile(tx, scope, knowledgeBaseID); err != nil {
			return err
		}
		profile, err := getLearningProfile(tx, scope, knowledgeBaseID, true)
		if err != nil {
			return err
		}
		if candidate.ProfileGeneration == 0 {
			candidate.ProfileGeneration = profile.Generation
		} else if candidate.ProfileGeneration != profile.Generation {
			return interfaces.ErrLearningGenerationStale
		}
		return tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{
				{Name: "tenant_id"}, {Name: "subject_id"}, {Name: "knowledge_base_id"}, {Name: "node_slug"},
			},
			DoUpdates: clause.AssignmentColumns([]string{
				"alpha", "beta", "mastery", "confidence", "status", "evidence_count",
				"last_evidence_at", "algorithm_version", "profile_generation",
				"state_revision", "recomputed_at", "updated_at",
			}),
		}).Create(&candidate).Error
	})
}

func (r *learningRepository) DeleteNodeStates(
	ctx context.Context, scope interfaces.LearningScope, knowledgeBaseID string,
) error {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return err
	}
	return r.scoped(ctx, scope, knowledgeBaseID).Delete(&types.LearningNodeState{}).Error
}

func (r *learningRepository) ReplaceRecommendations(
	ctx context.Context,
	scope interfaces.LearningScope,
	knowledgeBaseID string,
	recommendations []*types.LearningRecommendation,
) error {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return err
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := ensureLearningProfile(tx, scope, knowledgeBaseID); err != nil {
			return err
		}
		profile, err := getLearningProfile(tx, scope, knowledgeBaseID, true)
		if err != nil {
			return err
		}
		// Replace only the active batch. Acted-on rows are a durable preference
		// signal (especially dismissed/not_interested) and must survive so a
		// later ranking pass does not immediately recommend the node again.
		if err := learningScoped(tx, scope, knowledgeBaseID).
			Where("status = ?", types.LearningRecommendationStatusPending).
			Delete(&types.LearningRecommendation{}).Error; err != nil {
			return err
		}
		now := time.Now()
		rows := make([]*types.LearningRecommendation, 0, len(recommendations))
		for _, recommendation := range recommendations {
			if recommendation == nil || strings.TrimSpace(recommendation.NodeSlug) == "" {
				return errors.New("learning: recommendation node slug is required")
			}
			row := *recommendation
			if row.ProfileGeneration != 0 && row.ProfileGeneration != profile.Generation {
				return interfaces.ErrLearningGenerationStale
			}
			if row.ID == "" {
				row.ID = uuid.NewString()
			}
			row.TenantID = scope.TenantID
			row.SubjectID = scope.SubjectID
			row.KnowledgeBaseID = knowledgeBaseID
			row.ProfileGeneration = profile.Generation
			if row.Status == "" {
				row.Status = types.LearningRecommendationStatusPending
			}
			if row.AlgorithmVersion == "" {
				row.AlgorithmVersion = types.LearningAlgorithmVersion
			}
			if row.GeneratedAt.IsZero() {
				row.GeneratedAt = now
			}
			if row.ReasonCodes == nil {
				row.ReasonCodes = types.StringArray{}
			}
			rows = append(rows, &row)
		}
		if len(rows) == 0 {
			return nil
		}
		return tx.Create(&rows).Error
	})
}

func (r *learningRepository) ListRecommendations(
	ctx context.Context, scope interfaces.LearningScope, knowledgeBaseID string, limit int,
) ([]*types.LearningRecommendation, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 20
	}
	var rows []*types.LearningRecommendation
	err := r.scoped(ctx, scope, knowledgeBaseID).
		Where("status = ?", types.LearningRecommendationStatusPending).
		Order("rank ASC, score DESC, node_slug ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *learningRepository) ListAllRecommendations(
	ctx context.Context, scope interfaces.LearningScope, knowledgeBaseID string,
) ([]*types.LearningRecommendation, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, err
	}
	var rows []*types.LearningRecommendation
	err := r.scoped(ctx, scope, knowledgeBaseID).
		Order("generated_at ASC, rank ASC, id ASC").Find(&rows).Error
	return rows, err
}

func (r *learningRepository) GetRecommendation(
	ctx context.Context, scope interfaces.LearningScope, knowledgeBaseID, recommendationID string,
) (*types.LearningRecommendation, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(recommendationID) == "" {
		return nil, nil
	}
	var row types.LearningRecommendation
	if err := r.scoped(ctx, scope, knowledgeBaseID).
		Where("id = ?", recommendationID).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *learningRepository) UpdateRecommendationFeedback(
	ctx context.Context,
	scope interfaces.LearningScope,
	knowledgeBaseID, recommendationID, status string,
	feedback types.JSON,
	respondedAt time.Time,
) (*types.LearningRecommendation, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(recommendationID) == "" {
		return nil, nil
	}
	if respondedAt.IsZero() {
		respondedAt = time.Now()
	}
	result := r.scoped(ctx, scope, knowledgeBaseID).
		Model(&types.LearningRecommendation{}).
		Where("id = ?", recommendationID).
		Updates(map[string]interface{}{
			"status":       status,
			"feedback":     feedback,
			"responded_at": respondedAt,
			"updated_at":   respondedAt,
		})
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, nil
	}
	return r.GetRecommendation(ctx, scope, knowledgeBaseID, recommendationID)
}

func (r *learningRepository) CreateSession(
	ctx context.Context,
	scope interfaces.LearningScope,
	knowledgeBaseID string,
	session *types.LearningSession,
) error {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return err
	}
	if session == nil || strings.TrimSpace(session.NodeSlug) == "" {
		return errors.New("learning: session node slug is required")
	}
	candidate := *session
	if candidate.ID == "" {
		candidate.ID = uuid.NewString()
	}
	candidate.TenantID = scope.TenantID
	candidate.SubjectID = scope.SubjectID
	candidate.KnowledgeBaseID = knowledgeBaseID
	if candidate.Status == "" {
		candidate.Status = types.LearningSessionStatusActive
	}
	if candidate.KeyPoints == nil {
		candidate.KeyPoints = types.StringArray{}
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := ensureLearningProfile(tx, scope, knowledgeBaseID); err != nil {
			return err
		}
		profile, err := getLearningProfile(tx, scope, knowledgeBaseID, true)
		if err != nil {
			return err
		}
		if candidate.ProfileGeneration == 0 {
			candidate.ProfileGeneration = profile.Generation
		} else if candidate.ProfileGeneration != profile.Generation {
			return interfaces.ErrLearningGenerationStale
		}
		return tx.Create(&candidate).Error
	})
	if err == nil {
		*session = candidate
	}
	return err
}

func (r *learningRepository) GetSession(
	ctx context.Context, scope interfaces.LearningScope, knowledgeBaseID, sessionID string,
) (*types.LearningSession, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(sessionID) == "" {
		return nil, nil
	}
	var row types.LearningSession
	if err := r.scoped(ctx, scope, knowledgeBaseID).
		Where("id = ?", sessionID).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *learningRepository) CompleteSession(
	ctx context.Context,
	scope interfaces.LearningScope,
	knowledgeBaseID, sessionID, response string,
	rubric types.JSON,
	status string,
	completedAt time.Time,
) (*types.LearningSession, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(sessionID) == "" {
		return nil, nil
	}
	if completedAt.IsZero() {
		completedAt = time.Now()
	}
	result := r.scoped(ctx, scope, knowledgeBaseID).
		Model(&types.LearningSession{}).
		Where("id = ? AND status = ?", sessionID, types.LearningSessionStatusActive).
		Updates(map[string]interface{}{
			"response":     response,
			"rubric":       rubric,
			"status":       status,
			"completed_at": completedAt,
			"updated_at":   completedAt,
		})
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, interfaces.ErrLearningGenerationStale
	}
	return r.GetSession(ctx, scope, knowledgeBaseID, sessionID)
}

func (r *learningRepository) ListSessions(
	ctx context.Context, scope interfaces.LearningScope, knowledgeBaseID string,
) ([]*types.LearningSession, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, err
	}
	var rows []*types.LearningSession
	err := r.scoped(ctx, scope, knowledgeBaseID).
		Order("created_at ASC, id ASC").Find(&rows).Error
	return rows, err
}

func (r *learningRepository) ClearProfile(
	ctx context.Context,
	scope interfaces.LearningScope,
	knowledgeBaseID, reason string,
) (*types.LearningClearResult, error) {
	if err := validateLearningScope(scope, knowledgeBaseID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(reason) == "" {
		reason = "profile_cleared"
	}

	result := &types.LearningClearResult{KnowledgeBaseID: knowledgeBaseID}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := ensureLearningProfile(tx, scope, knowledgeBaseID); err != nil {
			return err
		}
		profile, err := getLearningProfile(tx, scope, knowledgeBaseID, true)
		if err != nil {
			return err
		}

		var evidence []*types.LearningEvidence
		if err := learningScoped(tx, scope, knowledgeBaseID).Find(&evidence).Error; err != nil {
			return err
		}
		if len(evidence) > 0 {
			tombstones := make([]*types.LearningEvidenceTombstone, 0, len(evidence))
			for _, item := range evidence {
				tombstones = append(tombstones, &types.LearningEvidenceTombstone{
					ID:                uuid.NewString(),
					TenantID:          scope.TenantID,
					SubjectID:         scope.SubjectID,
					KnowledgeBaseID:   knowledgeBaseID,
					EvidenceID:        item.ID,
					Fingerprint:       item.Fingerprint,
					ProfileGeneration: profile.Generation,
					Reason:            reason,
				})
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{
					{Name: "tenant_id"}, {Name: "subject_id"}, {Name: "knowledge_base_id"}, {Name: "fingerprint"},
				},
				DoNothing: true,
			}).CreateInBatches(&tombstones, 100).Error; err != nil {
				return err
			}
		}

		deleteScoped := func(model interface{}) (int64, error) {
			deleted := learningScoped(tx, scope, knowledgeBaseID).Delete(model)
			return deleted.RowsAffected, deleted.Error
		}
		if result.DeletedEvidence, err = deleteScoped(&types.LearningEvidence{}); err != nil {
			return err
		}
		if result.DeletedStates, err = deleteScoped(&types.LearningNodeState{}); err != nil {
			return err
		}
		if result.DeletedRecommendations, err = deleteScoped(&types.LearningRecommendation{}); err != nil {
			return err
		}
		if result.DeletedSessions, err = deleteScoped(&types.LearningSession{}); err != nil {
			return err
		}

		now := time.Now()
		result.Generation = profile.Generation + 1
		result.ClearedAt = now
		updated := learningScoped(tx, scope, knowledgeBaseID).
			Model(&types.LearningProfileRecord{}).
			Updates(map[string]interface{}{
				"generation":     result.Generation,
				"state_revision": 0,
				"cleared_at":     now,
				"updated_at":     now,
			})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return fmt.Errorf("learning: expected one profile row during clear, updated %d", updated.RowsAffected)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
