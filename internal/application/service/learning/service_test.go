package learning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type fakeLearningWiki struct {
	pages []*types.WikiPage
}

func (f *fakeLearningWiki) ListAllPages(_ context.Context, kbID string) ([]*types.WikiPage, error) {
	result := make([]*types.WikiPage, 0)
	for _, page := range f.pages {
		if page != nil && page.KnowledgeBaseID == kbID {
			result = append(result, page)
		}
	}
	return result, nil
}

func (f *fakeLearningWiki) GetPageBySlug(_ context.Context, kbID, slug string) (*types.WikiPage, error) {
	for _, page := range f.pages {
		if page != nil && page.KnowledgeBaseID == kbID && page.Slug == slug {
			copyOf := *page
			return &copyOf, nil
		}
	}
	return nil, nil
}

type fakeLearningMemory struct {
	documents []*types.MemoryDocView
	interests []string
	listHook  func()
}

func (f *fakeLearningMemory) ListDocuments(
	_ context.Context, _, _ int,
) ([]*types.MemoryDocView, int64, error) {
	if f.listHook != nil {
		f.listHook()
	}
	return f.documents, int64(len(f.documents)), nil
}

func (f *fakeLearningMemory) RetrievalContextFor(context.Context) interfaces.RetrievalContext {
	return interfaces.RetrievalContext{Interests: append([]string(nil), f.interests...)}
}

func newLearningServiceTestHarness(t *testing.T) (*Service, interfaces.LearningRepository, context.Context) {
	t.Helper()
	dsn := fmt.Sprintf("file:learning-service-%s?mode=memory&cache=shared", t.Name())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.LearningProfileRecord{},
		&types.LearningNodeState{},
		&types.LearningEvidence{},
		&types.LearningEvidenceTombstone{},
		&types.LearningRecommendation{},
		&types.LearningSession{},
	))
	repo := repository.NewLearningRepository(db)
	now := time.Date(2026, 8, 22, 10, 0, 0, 0, time.UTC)
	wiki := &fakeLearningWiki{pages: []*types.WikiPage{
		learningTestPage("kb-1", "concept/basics", "检索基础", nil),
		learningTestPage("kb-1", "concept/vector", "向量索引", map[string]any{
			"prerequisite_slugs": []string{"concept/basics"},
			"difficulty":         3,
			"key_points":         []string{"向量索引使用近似最近邻", "召回率与延迟需要权衡"},
		}),
		learningTestPage("kb-1", "concept/rerank", "重排序", nil),
	}}
	wiki.pages[1].Summary = "向量索引使用近似最近邻。召回率与延迟需要权衡。"
	wiki.pages[1].SourceRefs = types.StringArray{"doc-vector|向量指南"}
	wiki.pages[0].OutLinks = types.StringArray{"concept/vector"}
	wiki.pages[1].InLinks = types.StringArray{"concept/basics"}
	svc := &Service{
		repo:   repo,
		wiki:   wiki,
		memory: &fakeLearningMemory{interests: []string{"向量检索"}},
		now:    func() time.Time { return now },
	}
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(999))
	ctx = types.WithCallerTenantID(ctx, 7)
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	return svc, repo, ctx
}

func learningTestPage(kbID, slug, title string, learningMetadata map[string]any) *types.WikiPage {
	page := &types.WikiPage{
		ID: slug, KnowledgeBaseID: kbID, Slug: slug, Title: title,
		PageType: types.WikiPageTypeConcept, Status: types.WikiPageStatusPublished,
	}
	if learningMetadata != nil {
		encoded, _ := json.Marshal(map[string]any{"learning": learningMetadata})
		page.PageMetadata = types.JSON(encoded)
	}
	return page
}

func TestLearningProfileShowsEveryLiveNodeAsUnknown(t *testing.T) {
	svc, _, ctx := newLearningServiceTestHarness(t)
	profile, err := svc.GetProfile(ctx, "kb-1")
	require.NoError(t, err)
	require.Len(t, profile.States, 3)
	require.Equal(t, 3, profile.Summary.TotalNodes)
	require.Equal(t, 3, profile.Summary.UnknownCount)
	for _, state := range profile.States {
		require.Equal(t, StatusUnknown, state.Status)
		require.Equal(t, 0.5, state.Mastery)
	}
}

func TestLearningEvidenceDeleteRebuildsAndTombstones(t *testing.T) {
	svc, _, ctx := newLearningServiceTestHarness(t)
	input := types.LearningEvidenceInput{
		NodeSlug:       "concept/vector",
		EvidenceType:   types.LearningEvidenceTypeDocumentView,
		IdempotencyKey: "view-1",
	}
	recorded, err := svc.RecordEvidence(ctx, "kb-1", input)
	require.NoError(t, err)
	require.NotNil(t, recorded.Evidence)
	require.Greater(t, recorded.State.Mastery, 0.5)

	state, err := svc.DeleteEvidence(ctx, "kb-1", recorded.Evidence.ID)
	require.NoError(t, err)
	require.Equal(t, StatusUnknown, state.Status)
	require.Equal(t, 0, state.EvidenceCount)
	require.InDelta(t, 0.5, state.Mastery, 1e-12)

	_, err = svc.RecordEvidence(ctx, "kb-1", input)
	require.ErrorIs(t, err, interfaces.ErrLearningEvidenceTombstoned)
}

func TestLearningSelfReportDoesNotTurnNodeGreen(t *testing.T) {
	svc, _, ctx := newLearningServiceTestHarness(t)
	recommendations, err := svc.Recommendations(ctx, "kb-1", 5)
	require.NoError(t, err)
	require.NotEmpty(t, recommendations)
	var target *types.LearningRecommendation
	for _, item := range recommendations {
		if item.NodeSlug == "concept/rerank" {
			target = item
			break
		}
	}
	require.NotNil(t, target)
	_, err = svc.Feedback(ctx, "kb-1", target.ID, feedbackMastered)
	require.NoError(t, err)
	profile, err := svc.GetProfile(ctx, "kb-1")
	require.NoError(t, err)
	for _, state := range profile.States {
		if state.NodeSlug == target.NodeSlug {
			require.NotEqual(t, StatusMastered, state.Status)
			require.Less(t, state.Confidence, masteredConfidenceThreshold)
			return
		}
	}
	t.Fatal("target state missing")
}

func TestLearningRecommendationLaterUsesFiniteCooldown(t *testing.T) {
	svc, _, ctx := newLearningServiceTestHarness(t)
	recommendations, err := svc.Recommendations(ctx, "kb-1", 5)
	require.NoError(t, err)
	require.NotEmpty(t, recommendations)
	target := recommendations[0]

	feedback, err := svc.Feedback(ctx, "kb-1", target.ID, feedbackLater)
	require.NoError(t, err)
	require.Equal(t, types.LearningRecommendationStatusLater, feedback.Recommendation.Status)

	cooled, err := svc.Recommendations(ctx, "kb-1", 20)
	require.NoError(t, err)
	for _, item := range cooled {
		require.NotEqual(t, target.NodeSlug, item.NodeSlug)
	}

	svc.now = func() time.Time { return target.GeneratedAt.Add(recommendationCooldown + time.Minute) }
	afterCooldown, err := svc.Recommendations(ctx, "kb-1", 20)
	require.NoError(t, err)
	found := false
	for _, item := range afterCooldown {
		if item.NodeSlug == target.NodeSlug {
			found = true
		}
	}
	require.True(t, found)
}

func TestLearningRecommendationHardFiltersUnmetPrerequisite(t *testing.T) {
	svc, _, ctx := newLearningServiceTestHarness(t)
	recommendations, err := svc.Recommendations(ctx, "kb-1", 10)
	require.NoError(t, err)
	for _, item := range recommendations {
		require.NotEqual(t, "concept/vector", item.NodeSlug, "unmet prerequisite must be a hard filter")
	}

	for i := 0; i < 4; i++ {
		_, err = svc.recordEvidence(ctx, recordEvidenceRequest{KnowledgeBaseID: "kb-1", Mapping: MappingInput{NodeSlug: "concept/basics"}, EvidenceType: types.LearningEvidenceTypeQuizAnswer, Direction: DirectionPositive, Weight: 1.2, OccurredAt: svc.now(), IdempotencyKey: fmt.Sprint(i)})
		require.NoError(t, err)
	}
	recommendations, err = svc.Recommendations(ctx, "kb-1", 10)
	require.NoError(t, err)
	found := false
	for _, item := range recommendations {
		if item.NodeSlug == "concept/vector" {
			found = true
			require.NotEmpty(t, item.Explanation)
			require.Equal(t, "向量索引", item.Title)
		}
	}
	require.True(t, found)
}

func TestLearningRecommendationRejectsInvalidAndCyclicPrerequisites(t *testing.T) {
	svc, _, ctx := newLearningServiceTestHarness(t)
	wiki := svc.wiki.(*fakeLearningWiki)
	wiki.pages = append(wiki.pages,
		learningTestPage("kb-1", "concept/missing", "缺失先修", map[string]any{
			"schema_version": 1, "prerequisites": []string{"concept/does-not-exist"},
		}),
		learningTestPage("kb-1", "concept/cycle-a", "环 A", map[string]any{
			"schema_version": 1, "prerequisites": []string{"concept/cycle-b"},
		}),
		learningTestPage("kb-1", "concept/cycle-b", "环 B", map[string]any{
			"schema_version": 1, "prerequisites": []string{"concept/cycle-a"},
		}),
		learningTestPage("kb-1", "concept/unsupported", "未知版本", map[string]any{
			"schema_version": 2,
		}),
	)

	recommendations, err := svc.Recommendations(ctx, "kb-1", 20)
	require.NoError(t, err)
	for _, recommendation := range recommendations {
		switch recommendation.NodeSlug {
		case "concept/missing", "concept/cycle-a", "concept/cycle-b", "concept/unsupported":
			t.Fatalf("unsafe prerequisite node was recommended: %s", recommendation.NodeSlug)
		}
	}
}

func TestLearningSessionProducesVersionedRubricAndEvidence(t *testing.T) {
	svc, _, ctx := newLearningServiceTestHarness(t)
	session, err := svc.StartSession(ctx, "kb-1", "concept/vector")
	require.NoError(t, err)
	require.Equal(t, types.LearningSessionStatusActive, session.Status)
	require.Len(t, session.KeyPoints, 2)

	result, err := svc.CompleteSession(
		ctx, "kb-1", session.ID,
		"向量索引使用近似最近邻；召回率与延迟需要权衡。",
	)
	require.NoError(t, err)
	require.Equal(t, types.LearningSessionStatusCompleted, result.Session.Status)
	require.Equal(t, DirectionPositive, result.Evidence.Direction)
	require.Greater(t, result.State.Mastery, 0.5)
	var rubric RubricResult
	require.NoError(t, json.Unmarshal(result.Session.Rubric, &rubric))
	require.Equal(t, RubricVersion, rubric.Version)
	require.InDelta(t, 1, rubric.Coverage, 1e-12)
}

func TestLearningScopeUsesCallerTenantAcrossSharedKBRewrite(t *testing.T) {
	svc, _, alice := newLearningServiceTestHarness(t)
	_, err := svc.RecordEvidence(alice, "kb-1", types.LearningEvidenceInput{
		NodeSlug:       "concept/rerank",
		EvidenceType:   types.LearningEvidenceTypeDocumentView,
		IdempotencyKey: "alice-view",
	})
	require.NoError(t, err)

	bob := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(999))
	bob = types.WithCallerTenantID(bob, 8)
	bob = types.WithPrincipal(bob, types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	profile, err := svc.GetProfile(bob, "kb-1")
	require.NoError(t, err)
	for _, state := range profile.States {
		require.Equal(t, StatusUnknown, state.Status)
	}
}

func TestLearningExportAndForeignDeleteStayInsideCallerScope(t *testing.T) {
	svc, _, alice := newLearningServiceTestHarness(t)
	recorded, err := svc.RecordEvidence(alice, "kb-1", types.LearningEvidenceInput{
		NodeSlug: "concept/rerank", EvidenceType: types.LearningEvidenceTypeDocumentView,
		IdempotencyKey: "alice-export",
	})
	require.NoError(t, err)

	bob := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(7))
	bob = types.WithCallerTenantID(bob, 7)
	bob = types.WithPrincipal(bob, types.Principal{Type: types.PrincipalWebUser, ID: "bob"})
	_, err = svc.RecordEvidence(bob, "kb-1", types.LearningEvidenceInput{
		NodeSlug: "concept/vector", EvidenceType: types.LearningEvidenceTypeDocumentView,
		IdempotencyKey: "bob-export",
	})
	require.NoError(t, err)

	exported, err := svc.Export(alice, "kb-1")
	require.NoError(t, err)
	require.Len(t, exported.Evidence, 1)
	require.Equal(t, recorded.Evidence.ID, exported.Evidence[0].ID)
	encoded, err := json.Marshal(exported)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "web_user:alice")
	require.NotContains(t, string(encoded), "web_user:bob")

	_, err = svc.DeleteEvidence(bob, "kb-1", recorded.Evidence.ID)
	require.ErrorIs(t, err, ErrLearningObjectNotFound)
	aliceExport, err := svc.Export(alice, "kb-1")
	require.NoError(t, err)
	require.Len(t, aliceExport.Evidence, 1)
}

func TestLearningMemorySyncIsIdempotent(t *testing.T) {
	svc, _, ctx := newLearningServiceTestHarness(t)
	svc.memory = &fakeLearningMemory{documents: []*types.MemoryDocView{{
		ID: "affinity-1", KnowledgeID: "doc-vector", KnowledgeBaseID: "kb-1",
		Title: "向量指南", Hits: 3, LastUsedAt: svc.now(),
	}}}
	first, err := svc.SyncFromMemory(ctx, "kb-1")
	require.NoError(t, err)
	require.Equal(t, 1, first.Imported)
	require.Equal(t, 0, first.Skipped)

	second, err := svc.SyncFromMemory(ctx, "kb-1")
	require.NoError(t, err)
	require.Equal(t, 0, second.Imported)
	require.Equal(t, 1, second.Skipped)

	evidence, err := svc.ListEvidence(ctx, "kb-1", "concept/vector", 20, 0)
	require.NoError(t, err)
	require.Equal(t, int64(1), evidence.Total)
}

func TestLearningClearBlocksDetachedRetry(t *testing.T) {
	svc, _, ctx := newLearningServiceTestHarness(t)
	input := types.LearningEvidenceInput{
		NodeSlug:       "concept/rerank",
		EvidenceType:   types.LearningEvidenceTypeDocumentView,
		IdempotencyKey: "detached-job",
	}
	_, err := svc.RecordEvidence(ctx, "kb-1", input)
	require.NoError(t, err)
	cleared, err := svc.Clear(ctx, "kb-1")
	require.NoError(t, err)
	require.Greater(t, cleared.Generation, int64(1))

	_, err = svc.RecordEvidence(ctx, "kb-1", input)
	require.True(t, errors.Is(err, interfaces.ErrLearningEvidenceTombstoned))
	profile, err := svc.GetProfile(ctx, "kb-1")
	require.NoError(t, err)
	require.Equal(t, 0, profile.Summary.MappedNodes)
}

func TestLearningMemorySyncRejectsGenerationCapturedBeforeClear(t *testing.T) {
	svc, _, ctx := newLearningServiceTestHarness(t)
	var clearErr error
	svc.memory = &fakeLearningMemory{
		documents: []*types.MemoryDocView{{
			ID: "affinity-stale", KnowledgeID: "doc-vector", KnowledgeBaseID: "kb-1",
			Title: "向量指南", Hits: 3, LastUsedAt: svc.now(),
		}},
		listHook: func() {
			_, clearErr = svc.Clear(ctx, "kb-1")
		},
	}

	_, err := svc.SyncFromMemory(ctx, "kb-1")
	require.NoError(t, clearErr)
	require.ErrorIs(t, err, interfaces.ErrLearningGenerationStale)

	evidence, listErr := svc.ListEvidence(ctx, "kb-1", "", 20, 0)
	require.NoError(t, listErr)
	require.Zero(t, evidence.Total)
}

func TestLearningDetachedSessionEvidenceRejectsGenerationCapturedBeforeClear(t *testing.T) {
	svc, _, ctx := newLearningServiceTestHarness(t)
	session, err := svc.StartSession(ctx, "kb-1", "concept/vector")
	require.NoError(t, err)
	_, err = svc.Clear(ctx, "kb-1")
	require.NoError(t, err)

	_, err = svc.recordEvidence(ctx, recordEvidenceRequest{
		KnowledgeBaseID:    "kb-1",
		ExpectedGeneration: session.ProfileGeneration,
		Mapping:            MappingInput{NodeSlug: session.NodeSlug},
		EvidenceType:       types.LearningEvidenceTypeExplanation,
		Direction:          DirectionPositive,
		Weight:             1,
		HalfLifeDays:       120,
		OccurredAt:         svc.now(),
		IdempotencyKey:     "learning-session:" + session.ID,
	})
	require.ErrorIs(t, err, interfaces.ErrLearningGenerationStale)
}

func (f *fakeLearningMemory) MemoryAvailable(context.Context) bool { return true }
func (f *fakeLearningMemory) ListItems(context.Context, string, int, int) ([]*types.MemoryItem, int64, error) {
	return nil, 0, nil
}
