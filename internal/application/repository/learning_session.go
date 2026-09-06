package repository

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *learningRepository) CommitSessionEvidence(ctx context.Context, scope interfaces.LearningScope, kbID, sessionID, response string, generation int64, rubric types.JSON, evidence []*types.LearningEvidence) (*types.LearningSession, error) {
	if err := validateLearningScope(scope, kbID); err != nil {
		return nil, err
	}
	var session types.LearningSession
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		profile, err := getLearningProfile(tx, scope, kbID, true)
		if err != nil {
			return err
		}
		if profile == nil || generation == 0 || profile.Generation != generation {
			return interfaces.ErrLearningGenerationStale
		}
		if err := learningScoped(tx, scope, kbID).Where("id = ?", sessionID).First(&session).Error; err != nil {
			return err
		}
		if session.Status != types.LearningSessionStatusActive || session.ProfileGeneration != generation {
			return interfaces.ErrLearningGenerationStale
		}
		for _, item := range evidence {
			if item == nil || item.Fingerprint == "" || item.ProfileGeneration != generation {
				return interfaces.ErrLearningGenerationStale
			}
			var count int64
			if err := learningScoped(tx, scope, kbID).Model(&types.LearningEvidenceTombstone{}).Where("fingerprint = ?", item.Fingerprint).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return interfaces.ErrLearningEvidenceTombstoned
			}
			row := *item
			row.ID = uuid.NewString()
			row.TenantID = scope.TenantID
			row.SubjectID = scope.SubjectID
			row.KnowledgeBaseID = kbID
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}, {Name: "subject_id"}, {Name: "knowledge_base_id"}, {Name: "fingerprint"}}, DoNothing: true}).Create(&row).Error; err != nil {
				return err
			}
		}
		now := time.Now().UTC()
		session.Response = response
		session.Rubric = rubric
		session.Status = types.LearningSessionStatusCompleted
		session.CompletedAt = &now
		return learningScoped(tx, scope, kbID).Model(&types.LearningSession{}).Where("id = ?", sessionID).Updates(map[string]any{"response": response, "rubric": rubric, "status": session.Status, "completed_at": now, "updated_at": now}).Error
	})
	if err != nil {
		return nil, err
	}
	return &session, nil
}
