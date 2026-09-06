package interfaces

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

var (
	ErrInvalidLearningScope       = errors.New("learning: invalid scope")
	ErrLearningGenerationStale    = errors.New("learning: stale profile generation")
	ErrLearningEvidenceTombstoned = errors.New("learning: evidence was deleted")
)

// LearningScope identifies the caller-owned portion of a learning profile.
// Knowledge-base ID remains a separate, server-resolved method argument so a
// scope can be derived from the same principal context used by memory.
type LearningScope struct {
	TenantID  uint64
	SubjectID string
}

func (s LearningScope) Valid() bool { return s.TenantID > 0 && s.SubjectID != "" }

// LearningRepository stores the evidence ledger and its rebuildable derived
// views. Every operation requires the explicit principal scope and knowledge
// base, including point lookups, so an object ID can never cross a boundary.
type LearningRepository interface {
	// CommitSessionEvidence serializes the first response and all question evidence
	// with profile deletion. A partial quiz must never enter the evidence ledger.
	CommitSessionEvidence(ctx context.Context, scope LearningScope, knowledgeBaseID, sessionID, response string, generation int64, rubric types.JSON, evidence []*types.LearningEvidence) (*types.LearningSession, error)
	EnsureProfile(ctx context.Context, scope LearningScope, knowledgeBaseID string) (*types.LearningProfileRecord, error)
	GetProfile(ctx context.Context, scope LearningScope, knowledgeBaseID string) (*types.LearningProfileRecord, error)
	BumpProfileStateRevision(ctx context.Context, scope LearningScope, knowledgeBaseID string) (int64, error)

	// UpsertEvidence is idempotent by fingerprint. created is false when an
	// identical row already exists. It rejects tombstoned fingerprints and a
	// non-zero ProfileGeneration different from the current profile.
	UpsertEvidence(
		ctx context.Context, scope LearningScope, knowledgeBaseID string, evidence *types.LearningEvidence,
	) (stored *types.LearningEvidence, created bool, err error)
	ListEvidence(
		ctx context.Context, scope LearningScope, knowledgeBaseID, nodeSlug string, limit, offset int,
	) ([]*types.LearningEvidence, int64, error)
	ListAllEvidence(ctx context.Context, scope LearningScope, knowledgeBaseID string) ([]*types.LearningEvidence, error)
	GetEvidence(ctx context.Context, scope LearningScope, knowledgeBaseID, evidenceID string) (*types.LearningEvidence, error)
	DeleteEvidence(
		ctx context.Context, scope LearningScope, knowledgeBaseID, evidenceID, reason string,
	) (*types.LearningEvidenceTombstone, error)
	HasEvidenceTombstone(
		ctx context.Context, scope LearningScope, knowledgeBaseID, fingerprint string,
	) (bool, error)
	ListEvidenceTombstones(
		ctx context.Context, scope LearningScope, knowledgeBaseID string,
	) ([]*types.LearningEvidenceTombstone, error)
	ListNodeEvidence(
		ctx context.Context, scope LearningScope, knowledgeBaseID, nodeSlug string,
	) ([]*types.LearningEvidence, error)

	ListNodeStates(ctx context.Context, scope LearningScope, knowledgeBaseID string) ([]*types.LearningNodeState, error)
	GetNodeState(
		ctx context.Context, scope LearningScope, knowledgeBaseID, nodeSlug string,
	) (*types.LearningNodeState, error)
	UpsertNodeState(
		ctx context.Context, scope LearningScope, knowledgeBaseID string, state *types.LearningNodeState,
	) error
	DeleteNodeStates(ctx context.Context, scope LearningScope, knowledgeBaseID string) error

	ReplaceRecommendations(
		ctx context.Context, scope LearningScope, knowledgeBaseID string, recommendations []*types.LearningRecommendation,
	) error
	ListRecommendations(
		ctx context.Context, scope LearningScope, knowledgeBaseID string, limit int,
	) ([]*types.LearningRecommendation, error)
	ListAllRecommendations(
		ctx context.Context, scope LearningScope, knowledgeBaseID string,
	) ([]*types.LearningRecommendation, error)
	GetRecommendation(
		ctx context.Context, scope LearningScope, knowledgeBaseID, recommendationID string,
	) (*types.LearningRecommendation, error)
	UpdateRecommendationFeedback(
		ctx context.Context, scope LearningScope, knowledgeBaseID, recommendationID, status string,
		feedback types.JSON, respondedAt time.Time,
	) (*types.LearningRecommendation, error)

	CreateSession(
		ctx context.Context, scope LearningScope, knowledgeBaseID string, session *types.LearningSession,
	) error
	GetSession(
		ctx context.Context, scope LearningScope, knowledgeBaseID, sessionID string,
	) (*types.LearningSession, error)
	CompleteSession(
		ctx context.Context, scope LearningScope, knowledgeBaseID, sessionID, response string,
		rubric types.JSON, status string, completedAt time.Time,
	) (*types.LearningSession, error)
	ListSessions(ctx context.Context, scope LearningScope, knowledgeBaseID string) ([]*types.LearningSession, error)

	// ClearProfile creates content-free tombstones for every current evidence
	// row, increments the generation barrier and removes raw/derived profile
	// rows atomically. The profile record itself is retained.
	ClearProfile(
		ctx context.Context, scope LearningScope, knowledgeBaseID, reason string,
	) (*types.LearningClearResult, error)
}
