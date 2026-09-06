package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newLearningRepositoryTestDB(t *testing.T) interfaces.LearningRepository {
	t.Helper()
	db, err := gorm.Open(
		sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared"),
		&gorm.Config{},
	)
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.LearningProfileRecord{},
		&types.LearningNodeState{},
		&types.LearningEvidence{},
		&types.LearningEvidenceTombstone{},
		&types.LearningRecommendation{},
		&types.LearningSession{},
	))
	return NewLearningRepository(db)
}

func learningTestEvidence(fingerprint string, generation int64) *types.LearningEvidence {
	return &types.LearningEvidence{
		NodeSlug:          "concept/bayes",
		EvidenceType:      types.LearningEvidenceTypeQuizAnswer,
		Direction:         types.LearningEvidenceDirectionPositive,
		Weight:            1.5,
		MappingMethod:     types.LearningMappingMethodExactSource,
		MappingScore:      1,
		MappingVersion:    "mapping-v1",
		OccurredAt:        time.Now().UTC(),
		HalfLifeDays:      30,
		SourceRef:         "message:m-1",
		Fingerprint:       fingerprint,
		ProfileGeneration: generation,
	}
}

func TestLearningRepositoryEvidenceIsIdempotentAndScoped(t *testing.T) {
	repo := newLearningRepositoryTestDB(t)
	ctx := context.Background()
	alice := interfaces.LearningScope{TenantID: 1, SubjectID: "web_user:alice"}
	bob := interfaces.LearningScope{TenantID: 1, SubjectID: "web_user:bob"}
	otherTenant := interfaces.LearningScope{TenantID: 2, SubjectID: "web_user:alice"}

	profile, err := repo.EnsureProfile(ctx, alice, "kb-1")
	require.NoError(t, err)
	require.Equal(t, int64(1), profile.Generation)

	first, created, err := repo.UpsertEvidence(ctx, alice, "kb-1", learningTestEvidence("fp-1", 1))
	require.NoError(t, err)
	require.True(t, created)
	require.NotEmpty(t, first.ID)

	duplicate := learningTestEvidence("fp-1", 1)
	duplicate.Weight = 99
	stored, created, err := repo.UpsertEvidence(ctx, alice, "kb-1", duplicate)
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, first.ID, stored.ID)
	require.Equal(t, 1.5, stored.Weight, "an idempotent retry must not rewrite trusted scoring")

	for _, foreign := range []struct {
		scope interfaces.LearningScope
		kbID  string
	}{{bob, "kb-1"}, {otherTenant, "kb-1"}, {alice, "kb-2"}} {
		got, getErr := repo.GetEvidence(ctx, foreign.scope, foreign.kbID, first.ID)
		require.NoError(t, getErr)
		require.Nil(t, got, "object IDs must not cross tenant, subject, or KB scope")
	}

	rows, total, err := repo.ListEvidence(ctx, alice, "kb-1", "concept/bayes", 10, 0)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Len(t, rows, 1)
}

func TestLearningRepositoryDeleteWritesTombstone(t *testing.T) {
	repo := newLearningRepositoryTestDB(t)
	ctx := context.Background()
	scope := interfaces.LearningScope{TenantID: 1, SubjectID: "web_user:alice"}

	evidence, _, err := repo.UpsertEvidence(ctx, scope, "kb-1", learningTestEvidence("forgotten", 0))
	require.NoError(t, err)
	tombstone, err := repo.DeleteEvidence(ctx, scope, "kb-1", evidence.ID, "user_deleted")
	require.NoError(t, err)
	require.NotNil(t, tombstone)
	require.Equal(t, "forgotten", tombstone.Fingerprint)

	got, err := repo.GetEvidence(ctx, scope, "kb-1", evidence.ID)
	require.NoError(t, err)
	require.Nil(t, got)
	has, err := repo.HasEvidenceTombstone(ctx, scope, "kb-1", "forgotten")
	require.NoError(t, err)
	require.True(t, has)

	_, _, err = repo.UpsertEvidence(ctx, scope, "kb-1", learningTestEvidence("forgotten", 0))
	require.ErrorIs(t, err, interfaces.ErrLearningEvidenceTombstoned)
}

func TestLearningRepositoryClearIsScopedAndRejectsStaleWork(t *testing.T) {
	repo := newLearningRepositoryTestDB(t)
	ctx := context.Background()
	alice := interfaces.LearningScope{TenantID: 1, SubjectID: "web_user:alice"}
	bob := interfaces.LearningScope{TenantID: 1, SubjectID: "web_user:bob"}

	aliceEvidence, _, err := repo.UpsertEvidence(ctx, alice, "kb-1", learningTestEvidence("alice-old", 1))
	require.NoError(t, err)
	_, _, err = repo.UpsertEvidence(ctx, bob, "kb-1", learningTestEvidence("bob-live", 1))
	require.NoError(t, err)

	require.NoError(t, repo.UpsertNodeState(ctx, alice, "kb-1", &types.LearningNodeState{
		NodeSlug: "concept/bayes", Alpha: 2.5, Beta: 1, Mastery: .71,
		Confidence: .4, Status: types.LearningNodeStatusLearning, ProfileGeneration: 1,
	}))
	require.NoError(t, repo.ReplaceRecommendations(ctx, alice, "kb-1", []*types.LearningRecommendation{{
		NodeSlug: "concept/bayes", Title: "Bayes", Rank: 1, Score: .8,
		PrerequisiteReadiness: 1, MasteryGap: .5, GraphImportance: .8,
		InterestAffinity: .9, DifficultyFit: .8, Novelty: .9,
		ProfileGeneration: 1,
	}}))
	require.NoError(t, repo.CreateSession(ctx, alice, "kb-1", &types.LearningSession{
		NodeSlug: "concept/bayes", SourceMaterial: "material", ProfileGeneration: 1,
	}))

	cleared, err := repo.ClearProfile(ctx, alice, "kb-1", "profile_cleared")
	require.NoError(t, err)
	require.Equal(t, int64(2), cleared.Generation)
	require.Equal(t, int64(1), cleared.DeletedEvidence)
	require.Equal(t, int64(1), cleared.DeletedStates)
	require.Equal(t, int64(1), cleared.DeletedRecommendations)
	require.Equal(t, int64(1), cleared.DeletedSessions)

	profile, err := repo.GetProfile(ctx, alice, "kb-1")
	require.NoError(t, err)
	require.Equal(t, int64(2), profile.Generation)
	require.NotNil(t, profile.ClearedAt)
	has, err := repo.HasEvidenceTombstone(ctx, alice, "kb-1", aliceEvidence.Fingerprint)
	require.NoError(t, err)
	require.True(t, has)

	_, _, err = repo.UpsertEvidence(ctx, alice, "kb-1", learningTestEvidence("late-new-event", 1))
	require.ErrorIs(t, err, interfaces.ErrLearningGenerationStale,
		"generation rejects even stale events that did not exist at clear time")
	err = repo.UpsertNodeState(ctx, alice, "kb-1", &types.LearningNodeState{
		NodeSlug: "concept/resurrected", ProfileGeneration: 1,
	})
	require.ErrorIs(t, err, interfaces.ErrLearningGenerationStale)
	err = repo.CreateSession(ctx, alice, "kb-1", &types.LearningSession{
		NodeSlug: "concept/resurrected", ProfileGeneration: 1,
	})
	require.ErrorIs(t, err, interfaces.ErrLearningGenerationStale)

	fresh, created, err := repo.UpsertEvidence(ctx, alice, "kb-1", learningTestEvidence("fresh-event", 2))
	require.NoError(t, err)
	require.True(t, created)
	require.Equal(t, int64(2), fresh.ProfileGeneration)

	bobRows, err := repo.ListAllEvidence(ctx, bob, "kb-1")
	require.NoError(t, err)
	require.Len(t, bobRows, 1, "clearing Alice must not touch Bob")
}

func TestLearningRepositoryRecommendationAndSessionPointWritesAreScoped(t *testing.T) {
	repo := newLearningRepositoryTestDB(t)
	ctx := context.Background()
	alice := interfaces.LearningScope{TenantID: 1, SubjectID: "web_user:alice"}
	bob := interfaces.LearningScope{TenantID: 1, SubjectID: "web_user:bob"}

	require.NoError(t, repo.ReplaceRecommendations(ctx, alice, "kb-1", []*types.LearningRecommendation{{
		NodeSlug: "concept/rag", Title: "RAG", Rank: 1, Score: .7,
		PrerequisiteReadiness: 1, MasteryGap: .8, GraphImportance: .9,
		InterestAffinity: .8, DifficultyFit: .7, Novelty: .6,
	}}))
	recommendations, err := repo.ListRecommendations(ctx, alice, "kb-1", 10)
	require.NoError(t, err)
	require.Len(t, recommendations, 1)
	updated, err := repo.UpdateRecommendationFeedback(
		ctx, bob, "kb-1", recommendations[0].ID,
		types.LearningRecommendationStatusDismissed, types.JSON(`{"reason":"skip"}`), time.Now(),
	)
	require.NoError(t, err)
	require.Nil(t, updated)
	updated, err = repo.UpdateRecommendationFeedback(
		ctx, alice, "kb-1", recommendations[0].ID,
		types.LearningRecommendationStatusAccepted, types.JSON(`{"reason":"start"}`), time.Now(),
	)
	require.NoError(t, err)
	require.Equal(t, types.LearningRecommendationStatusAccepted, updated.Status)
	updated, err = repo.UpdateRecommendationFeedback(
		ctx, alice, "kb-1", recommendations[0].ID,
		types.LearningRecommendationStatusDismissed, types.JSON(`{"reason":"later"}`), time.Now(),
	)
	require.NoError(t, err)
	require.Equal(t, types.LearningRecommendationStatusDismissed, updated.Status)
	require.NoError(t, repo.ReplaceRecommendations(ctx, alice, "kb-1", []*types.LearningRecommendation{{
		NodeSlug: "concept/search", Title: "Search", Rank: 1, Score: .6,
		PrerequisiteReadiness: 1, MasteryGap: .8, GraphImportance: .7,
		InterestAffinity: .7, DifficultyFit: .7, Novelty: .8,
	}}))
	allRecommendations, err := repo.ListAllRecommendations(ctx, alice, "kb-1")
	require.NoError(t, err)
	require.Len(t, allRecommendations, 2, "acted-on recommendations are durable preference history")

	session := &types.LearningSession{NodeSlug: "concept/rag", SourceMaterial: "read this"}
	require.NoError(t, repo.CreateSession(ctx, alice, "kb-1", session))
	sessions, err := repo.ListSessions(ctx, alice, "kb-1")
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	foreign, err := repo.CompleteSession(
		ctx, bob, "kb-1", sessions[0].ID, "answer", types.JSON(`{"coverage":1}`),
		types.LearningSessionStatusCompleted, time.Now(),
	)
	require.ErrorIs(t, err, interfaces.ErrLearningGenerationStale)
	require.Nil(t, foreign)
	completed, err := repo.CompleteSession(
		ctx, alice, "kb-1", sessions[0].ID, "answer", types.JSON(`{"coverage":1}`),
		types.LearningSessionStatusCompleted, time.Now(),
	)
	require.NoError(t, err)
	require.Equal(t, "answer", completed.Response)
	require.Equal(t, types.LearningSessionStatusCompleted, completed.Status)
}

func TestLearningRepositoryRejectsInvalidScope(t *testing.T) {
	repo := newLearningRepositoryTestDB(t)
	_, err := repo.EnsureProfile(context.Background(), interfaces.LearningScope{}, "kb-1")
	require.True(t, errors.Is(err, interfaces.ErrInvalidLearningScope))
}
