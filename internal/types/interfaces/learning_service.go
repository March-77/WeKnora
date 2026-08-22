package interfaces

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// LearningService is the caller-scoped application API for Learning Graph.
// Implementations resolve LearningScope from context; no method accepts a
// tenant or subject supplied by a client.
type LearningService interface {
	GetProfile(ctx context.Context, knowledgeBaseID string) (*types.LearningProfileView, error)
	ListEvidence(
		ctx context.Context, knowledgeBaseID, nodeSlug string, limit, offset int,
	) (*types.LearningEvidenceList, error)
	RecordEvidence(
		ctx context.Context, knowledgeBaseID string, input types.LearningEvidenceInput,
	) (*types.LearningRecordResult, error)
	DeleteEvidence(ctx context.Context, knowledgeBaseID, evidenceID string) (*types.LearningNodeState, error)
	SyncFromMemory(ctx context.Context, knowledgeBaseID string) (*types.LearningSyncResult, error)
	Recompute(ctx context.Context, knowledgeBaseID string) (*types.LearningProfileView, error)
	Recommendations(ctx context.Context, knowledgeBaseID string, limit int) ([]*types.LearningRecommendation, error)
	Feedback(
		ctx context.Context, knowledgeBaseID, recommendationID, action string,
	) (*types.LearningRecommendationFeedbackResult, error)
	StartSession(ctx context.Context, knowledgeBaseID, nodeSlug string) (*types.LearningSession, error)
	CompleteSession(
		ctx context.Context, knowledgeBaseID, sessionID, explanation string,
	) (*types.LearningSessionResult, error)
	Export(ctx context.Context, knowledgeBaseID string) (*types.LearningProfileExport, error)
	Clear(ctx context.Context, knowledgeBaseID string) (*types.LearningClearResult, error)

	// ObserveAnswerSources converts cited documents into weak, source-grounded
	// evidence after a chat answer. It is best effort and never fails the chat.
	ObserveAnswerSources(ctx context.Context, messageID string, refs []types.MemoryDocAffinity)
}
