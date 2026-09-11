package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
	"strings"
	"testing"
)

func TestEvaluationLiteralPassagePreservesLockedText(t *testing.T) {
	for _, value := range []string{"before\fafter", "source\x01text", `<iframe src="example"></iframe>`} {
		if !validEvaluationLiteralPassage(value) {
			t.Fatalf("literal text rejected: %q", value)
		}
		if _, accepted := utils.ValidateInput(value); accepted {
			t.Fatal("normal user-input validation was relaxed")
		}
	}
	for _, value := range []string{"a\x00b", string([]byte{0xff})} {
		if validEvaluationLiteralPassage(value) {
			t.Fatal("database-incompatible text accepted")
		}
	}
}

func TestEvaluationLiteralPassageRejectsWrongScopeOrKnowledgeBase(t *testing.T) {
	value := []string{`<iframe>source text</iframe>`}
	// An external caller cannot get the literal path by naming the channel.
	service := &knowledgeService{}
	if _, err := service.CreateKnowledgeFromPassageSync(context.Background(), "kb", value, "evalops"); err == nil {
		t.Fatal("channel alone enabled literal input")
	}
	ctx := modelcall.WithEvalScope(context.Background(), "run", "")
	for _, kb := range []*types.KnowledgeBase{nil, {Name: "evalops-run"}, {Name: "evalops-other", IsTemporary: true}} {
		service.kbService = &createKnowledgeFileKBServiceStub{kb: kb}
		_, err := service.CreateKnowledgeFromPassageSync(ctx, "kb", value, "evalops")
		if err == nil || !strings.Contains(err.Error(), "temporary knowledge base") {
			t.Fatalf("foreign/non-temporary KB accepted: %v", err)
		}
	}
}

func TestEvaluationControlledDegradationRemovesEvidenceNotAnswers(t *testing.T) {
	item := &types.SearchResult{ChunkIndex: 0, Content: "actual evidence"}
	managed := &types.ChatManage{PipelineState: types.PipelineState{SearchResult: []*types.SearchResult{item}, RerankResult: []*types.SearchResult{item}, MergeResult: []*types.SearchResult{item}, ChatResponse: &types.ChatResponse{Content: "unchanged"}}}
	index := evaluationFixtureIndex{byID: map[string]int{"p": 0}, byChunk: map[int]int{0: 0}}
	fault := dropEvaluationRetrieval(managed, index)
	if len(fault.BeforePassageIDs) != 1 || fault.BeforePassageIDs[0] != "p" || fault.RemovedMerge != 1 {
		t.Fatalf("missing intervention evidence: %+v", fault)
	}
	if len(evaluationRetrievedFixtureIDs(managed, index)) != 0 || len(managed.MergeResult) != 0 {
		t.Fatal("retrieval remained")
	}
	if managed.ChatResponse.Content != "unchanged" || item.Content != "actual evidence" {
		t.Fatal("intervention fabricated answer or changed source")
	}
}
