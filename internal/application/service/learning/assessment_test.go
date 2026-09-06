package learning

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

func addTestQuiz(svc *Service) {
	questions := []QuizQuestion{}
	for i := 0; i < 4; i++ {
		questions = append(questions, QuizQuestion{ID: fmt.Sprint(i), Prompt: "Which fact is supported?", Options: []string{"supported", "unsupported"}, Answer: 0, SourceRef: "doc-basics", Rationale: "The authored source supports option one."})
	}
	page := svc.wiki.(*fakeLearningWiki).pages[0]
	page.SourceRefs = types.StringArray{"doc-basics|Basics"}
	page.PageMetadata = jsonValue(map[string]any{"learning": map[string]any{"schema_version": 1, "quiz": AuthoredQuiz{Version: "basics-1", Questions: questions}}})
}

func TestLearningQuizFirstAttemptAndSnapshot(t *testing.T) {
	svc, repo, ctx := newLearningServiceTestHarness(t)
	addTestQuiz(svc)
	session, err := svc.StartSession(ctx, "kb-1", "concept/basics")
	require.NoError(t, err)
	public, err := json.Marshal(PublicQuiz(session))
	require.NoError(t, err)
	require.NotContains(t, string(public), `"answer"`)
	require.NotContains(t, string(public), `"rationale"`)
	// A later Wiki edit does not change an in-flight question's answer key.
	svc.wiki.(*fakeLearningWiki).pages[0].PageMetadata = nil
	result, err := svc.CompleteSession(ctx, "kb-1", session.ID, `{"0":0,"1":0,"2":0,"3":0}`)
	require.NoError(t, err)
	require.Equal(t, StatusMastered, result.State.Status)
	next, err := svc.Recommendations(ctx, "kb-1", 20)
	require.NoError(t, err)
	found := false
	for _, item := range next {
		if item.NodeSlug == "concept/vector" {
			found = true
		}
	}
	require.True(t, found)
	addTestQuiz(svc)
	again, err := svc.StartSession(ctx, "kb-1", "concept/basics")
	require.NoError(t, err)
	second, err := svc.CompleteSession(ctx, "kb-1", again.ID, `{"0":0,"1":0,"2":0,"3":0}`)
	require.NoError(t, err)
	require.InDelta(t, result.State.Mastery, second.State.Mastery, 1e-12)
	scope, _ := ResolveScope(ctx)
	rows, err := repo.ListAllEvidence(ctx, scope, "kb-1")
	require.NoError(t, err)
	require.Len(t, rows, 4)
	_, err = svc.CompleteSession(ctx, "kb-1", again.ID, `{"0":1,"1":1,"2":1,"3":1}`)
	require.ErrorIs(t, err, ErrSessionAlreadyClosed)
}

func TestLearningQuizRejectsMalformedAnswersWithoutPartialEvidence(t *testing.T) {
	svc, repo, ctx := newLearningServiceTestHarness(t)
	addTestQuiz(svc)
	session, err := svc.StartSession(ctx, "kb-1", "concept/basics")
	require.NoError(t, err)
	for _, response := range []string{`{"0":0}`, `{"0":null,"1":0,"2":0,"3":0}`, `{"0":0,"1":0,"2":0,"3":9}`, `{"0":0,"1":0,"2":0,"foreign":0}`} {
		_, err = svc.CompleteSession(ctx, "kb-1", session.ID, response)
		require.ErrorIs(t, err, ErrInvalidEvidence)
	}
	scope, _ := ResolveScope(ctx)
	rows, err := repo.ListAllEvidence(ctx, scope, "kb-1")
	require.NoError(t, err)
	require.Empty(t, rows)
	_, err = svc.Clear(ctx, "kb-1")
	require.NoError(t, err)
	_, err = svc.completeQuiz(ctx, "kb-1", session, `{"0":0,"1":0,"2":0,"3":0}`)
	require.ErrorIs(t, err, interfaces.ErrLearningGenerationStale)
	rows, err = repo.ListAllEvidence(ctx, scope, "kb-1")
	require.NoError(t, err)
	require.Empty(t, rows)
}

func TestLearningWeakSignalsCannotManufactureMastery(t *testing.T) {
	now := time.Date(2026, 9, 6, 0, 0, 0, 0, time.UTC)
	points := []EvidencePoint{}
	for i := 0; i < 1000; i++ {
		for _, kind := range []string{"document_view", "recommendation_open", "source_used", "memory_association", "self_assessment", "explanation"} {
			points = append(points, EvidencePoint{EvidenceType: kind, Direction: DirectionPositive, Weight: 2, OccurredAt: now})
		}
	}
	got := CalculateMastery(points, now)
	require.NotEqual(t, StatusMastered, got.Status)
	require.InDelta(t, 0.3, got.EffectiveMass, 1e-12)
}

func TestLearningRemovedSourceRevokesMasteryAndOldQuiz(t *testing.T) {
	svc, repo, ctx := newLearningServiceTestHarness(t)
	addTestQuiz(svc)
	first, err := svc.StartSession(ctx, "kb-1", "concept/basics")
	require.NoError(t, err)
	_, err = svc.CompleteSession(ctx, "kb-1", first.ID, `{"0":0,"1":0,"2":0,"3":0}`)
	require.NoError(t, err)
	old, err := svc.StartSession(ctx, "kb-1", "concept/basics")
	require.NoError(t, err)
	svc.wiki.(*fakeLearningWiki).pages[0].SourceRefs = nil
	view, err := svc.GetProfile(ctx, "kb-1")
	require.NoError(t, err)
	require.Zero(t, view.Summary.MasteredCount)
	_, err = svc.CompleteSession(ctx, "kb-1", old.ID, `{"0":0,"1":0,"2":0,"3":0}`)
	require.ErrorIs(t, err, ErrLearningObjectNotFound)
	scope, _ := ResolveScope(ctx)
	rows, err := repo.ListAllEvidence(ctx, scope, "kb-1")
	require.NoError(t, err)
	require.Len(t, rows, 4, "keep historical provenance; do not add stale answers")
	recs, err := svc.Recommendations(ctx, "kb-1", 20)
	require.NoError(t, err)
	for _, rec := range recs {
		require.NotEqual(t, "concept/vector", rec.NodeSlug, "revoked prerequisite must block dependent")
	}
}

func TestLearningIndexIsNotObjective(t *testing.T) {
	svc, _, ctx := newLearningServiceTestHarness(t)
	w := svc.wiki.(*fakeLearningWiki)
	w.pages = append(w.pages, &types.WikiPage{KnowledgeBaseID: "kb-1", Slug: "index", PageType: types.WikiPageTypeIndex, Status: types.WikiPageStatusPublished})
	view, err := svc.GetProfile(ctx, "kb-1")
	require.NoError(t, err)
	for _, state := range view.States {
		require.NotEqual(t, "index", state.NodeSlug)
	}
	_, err = svc.StartSession(ctx, "kb-1", "index")
	require.ErrorIs(t, err, ErrLearningObjectNotFound)
	recs, err := svc.Recommendations(ctx, "kb-1", 20)
	require.NoError(t, err)
	for _, rec := range recs {
		require.NotEqual(t, "index", rec.NodeSlug)
	}
}

func TestLearningSummariesAndAuthorExcludedPagesAreNotObjectives(t *testing.T) {
	svc, _, ctx := newLearningServiceTestHarness(t)
	w := svc.wiki.(*fakeLearningWiki)
	w.pages[0].PageType = types.WikiPageTypeSummary
	w.pages[1].PageMetadata = jsonValue(map[string]any{"learning": map[string]any{"enabled": false}})
	view, err := svc.GetProfile(ctx, "kb-1")
	require.NoError(t, err)
	require.Len(t, view.States, 1)
	for _, slug := range []string{"concept/basics", "concept/vector"} {
		_, err = svc.StartSession(ctx, "kb-1", slug)
		require.ErrorIs(t, err, ErrLearningObjectNotFound)
	}
	recs, err := svc.Recommendations(ctx, "kb-1", 20)
	require.NoError(t, err)
	for _, rec := range recs {
		require.Equal(t, "concept/rerank", rec.NodeSlug)
	}
}

type pagedLearningMemory struct {
	fakeLearningMemory
	contexts []uint64
	offsets  []int
	deleted  bool
}

func (f *pagedLearningMemory) ListItems(ctx context.Context, _ string, limit, offset int) ([]*types.MemoryItem, int64, error) {
	tenant, _ := types.TenantIDFromContext(ctx)
	f.contexts = append(f.contexts, tenant)
	f.offsets = append(f.offsets, offset)
	if f.deleted {
		return nil, 0, nil
	}
	if offset == 0 {
		return []*types.MemoryItem{{ID: "a", Topic: "检索基础", Status: "active"}}, 2, nil
	}
	return []*types.MemoryItem{{ID: "b", Topic: "no matching topic", Status: "active"}}, 2, nil
}
func TestLearningMemoryItemsMapWithRejectionAndCallerScope(t *testing.T) {
	svc, repo, ctx := newLearningServiceTestHarness(t)
	memory := &pagedLearningMemory{}
	svc.memory = memory
	result, err := svc.SyncFromMemory(ctx, "kb-1")
	require.NoError(t, err)
	require.Equal(t, 2, result.Imported)
	require.Equal(t, 1, result.Unmapped)
	require.Contains(t, memory.offsets, 0)
	require.Contains(t, memory.offsets, 1)
	for _, tenant := range memory.contexts {
		require.Equal(t, uint64(7), tenant)
	}
	scope, _ := ResolveScope(ctx)
	rows, err := repo.ListAllEvidence(ctx, scope, "kb-1")
	require.NoError(t, err)
	for _, row := range rows {
		require.Equal(t, "memory_association", row.EvidenceType)
		require.NotContains(t, string(row.Details), "检索基础")
	}
	view, err := svc.GetProfile(ctx, "kb-1")
	require.NoError(t, err)
	var before float64
	for _, state := range view.States {
		if state.NodeSlug == "concept/basics" {
			before = state.Mastery
		}
	}
	require.Greater(t, before, 0.5, "active association contributes only weak evidence")
	memory.deleted = true
	view, err = svc.GetProfile(ctx, "kb-1")
	require.NoError(t, err)
	for _, state := range view.States {
		if state.NodeSlug == "concept/basics" {
			require.Equal(t, 0.5, state.Mastery)
		}
	}
}

func TestLearningNullEvidenceDetailsDoNotPanic(t *testing.T) {
	svc, _, ctx := newLearningServiceTestHarness(t)
	_, err := svc.RecordEvidence(ctx, "kb-1", types.LearningEvidenceInput{NodeSlug: "concept/basics", EvidenceType: types.LearningEvidenceTypeDocumentView, Details: types.JSON(`null`)})
	require.NoError(t, err)
}
