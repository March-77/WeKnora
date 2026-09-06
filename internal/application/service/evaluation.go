package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// EvaluationService owns both the durable EvalOps API and the legacy HTTP
// compatibility adapter. Both paths create the same database-backed state
// machine and enqueue the same worker task; there is no process-local run
// registry or bare evaluation goroutine.
type EvaluationService struct {
	config               *config.Config
	dataset              interfaces.DatasetService
	knowledgeBaseService interfaces.KnowledgeBaseService
	knowledgeService     interfaces.KnowledgeService
	sessionService       interfaces.SessionService
	modelService         interfaces.ModelService
	evaluationRepository interfaces.EvaluationRepository
	taskEnqueuer         interfaces.TaskEnqueuer
	tenantService        interfaces.TenantService
	modelCallQuery       interfaces.ModelCallQueryService
}

func NewEvaluationService(
	config *config.Config,
	dataset interfaces.DatasetService,
	knowledgeBaseService interfaces.KnowledgeBaseService,
	knowledgeService interfaces.KnowledgeService,
	sessionService interfaces.SessionService,
	modelService interfaces.ModelService,
	evaluationRepository interfaces.EvaluationRepository,
	taskEnqueuer interfaces.TaskEnqueuer,
	tenantService interfaces.TenantService,
	modelCallQuery interfaces.ModelCallQueryService,
) interfaces.EvaluationService {
	return &EvaluationService{
		config: config, dataset: dataset,
		knowledgeBaseService: knowledgeBaseService, knowledgeService: knowledgeService,
		sessionService: sessionService, modelService: modelService,
		evaluationRepository: evaluationRepository, taskEnqueuer: taskEnqueuer,
		tenantService: tenantService, modelCallQuery: modelCallQuery,
	}
}

// Evaluation converts the historical server dataset request into an immutable
// EvalOps bundle and returns the durable run id as the old task id.
func (e *EvaluationService) Evaluation(
	ctx context.Context, datasetID, knowledgeBaseID, chatModelID, rerankModelID string,
) (*types.EvaluationDetail, error) {
	if strings.TrimSpace(datasetID) == "" {
		datasetID = "default"
	}
	pairs, err := e.dataset.GetDatasetByID(ctx, datasetID)
	if err != nil {
		return nil, err
	}
	embeddingModelID, defaultChatModelID, err := e.legacyEvaluationModels(ctx, knowledgeBaseID)
	if err != nil {
		return nil, err
	}
	if chatModelID == "" {
		chatModelID = defaultChatModelID
	}
	if chatModelID == "" || embeddingModelID == "" {
		return nil, errors.New("legacy evaluation requires embedding and chat models")
	}

	cases, fixtures, err := legacyEvaluationBundle(pairs)
	if err != nil {
		return nil, err
	}
	datasetHash := hashEvaluationJSON(cases)
	fixtureHash := hashEvaluationJSON(fixtures)
	chunkSize, chunkOverlap := e.config.KnowledgeBase.ChunkSize, e.config.KnowledgeBase.ChunkOverlap
	if chunkSize <= 0 {
		chunkSize = 512
	}
	if chunkOverlap < 0 || chunkOverlap >= chunkSize {
		chunkOverlap = 0
	}
	topK := e.config.Conversation.EmbeddingTopK
	if topK <= 0 {
		topK = 10
	}
	benchmark := types.EvaluationBenchmarkConfig{
		Budget:  &types.EvaluationBudget{MaxCalls: 10000, MaxInputBytes: 1 << 20, MaxOutputTokens: 512, Currency: "USD"},
		Version: types.EvaluationBenchmarkConfigVersion, Name: "legacy-" + datasetID,
		Dataset: types.EvaluationDatasetConfig{Path: "server:" + datasetID, SHA256: datasetHash, Format: "server"},
		KnowledgeBase: types.EvaluationKnowledgeBaseConfig{
			Fixtures: "server:" + datasetID, FixtureSHA256: fixtureHash,
			EmbeddingRef: embeddingModelID,
			Chunking:     types.EvaluationChunkingConfig{Size: chunkSize, Overlap: chunkOverlap, Strategy: "recursive"},
		},
		Retrieval: types.EvaluationRetrievalConfig{
			TopK: topK, Keyword: true, Rerank: rerankModelID != "", RerankModelRef: rerankModelID,
			RerankTopK: e.config.Conversation.RerankTopK, RerankThreshold: e.config.Conversation.RerankThreshold,
			VectorThreshold: e.config.Conversation.VectorThreshold, KeywordThreshold: e.config.Conversation.KeywordThreshold,
		},
		Generation: types.EvaluationGenerationConfig{
			ModelRef: chatModelID, Temperature: e.config.Conversation.Summary.Temperature,
			Seed: int64(e.config.Conversation.Summary.Seed), MaxTokens: e.config.Conversation.Summary.MaxTokens,
			PromptVersion: "legacy-rag-v1",
		},
		Metrics: []string{"precision", "recall", "ndcg3", "ndcg10", "mrr", "map", "hit_rate", "context_coverage", "bleu1", "bleu2", "bleu4", "rouge1", "rouge2", "rougel", "total_latency_ms"},
		Seed:    2026,
	}
	if benchmark.Generation.MaxTokens <= 0 || benchmark.Generation.MaxTokens > 512 {
		benchmark.Generation.MaxTokens = 512
	}
	run, err := e.CreateRun(ctx, &types.EvaluationCreateRunRequest{
		Config: benchmark, DatasetCases: cases, Fixtures: fixtures,
		DatasetHash: datasetHash, FixtureHash: fixtureHash, RequestedBy: "legacy-api",
	})
	if err != nil {
		return nil, err
	}
	return legacyEvaluationDetail(run, nil), nil
}

func (e *EvaluationService) EvaluationResult(ctx context.Context, taskID string) (*types.EvaluationDetail, error) {
	detail, err := e.GetRunDetail(ctx, taskID)
	if err != nil {
		return nil, err
	}
	return legacyEvaluationDetail(detail.Run, detail.Metrics), nil
}

func (e *EvaluationService) legacyEvaluationModels(ctx context.Context, knowledgeBaseID string) (string, string, error) {
	if knowledgeBaseID != "" {
		kb, err := e.knowledgeBaseService.GetKnowledgeBaseByID(ctx, knowledgeBaseID)
		if err != nil {
			return "", "", err
		}
		return kb.EmbeddingModelID, kb.SummaryModelID, nil
	}
	models, err := e.modelService.ListModels(ctx)
	if err != nil {
		return "", "", err
	}
	var embedding, chat string
	for _, model := range models {
		if model == nil {
			continue
		}
		if embedding == "" && model.Type == types.ModelTypeEmbedding {
			embedding = model.ID
		}
		if chat == "" && model.Type == types.ModelTypeKnowledgeQA {
			chat = model.ID
		}
	}
	return embedding, chat, nil
}

func legacyEvaluationBundle(pairs []*types.QAPair) ([]types.EvaluationDatasetCase, []types.EvaluationFixture, error) {
	if len(pairs) == 0 {
		return nil, nil, errors.New("legacy evaluation dataset is empty")
	}
	fixtureByID := map[string]types.EvaluationFixture{}
	cases := make([]types.EvaluationDatasetCase, 0, len(pairs))
	for _, pair := range pairs {
		if pair == nil || strings.TrimSpace(pair.Question) == "" {
			return nil, nil, errors.New("legacy evaluation contains an empty question")
		}
		if len(pair.PIDs) != len(pair.Passages) {
			return nil, nil, fmt.Errorf("legacy case %d has mismatched passage ids and content", pair.QID)
		}
		relevant := make([]string, 0, len(pair.PIDs))
		for index, passageID := range pair.PIDs {
			id := strconv.Itoa(passageID)
			content := pair.Passages[index]
			if previous, exists := fixtureByID[id]; exists && previous.Content != content {
				return nil, nil, fmt.Errorf("legacy fixture %s has conflicting content", id)
			}
			fixtureByID[id] = types.EvaluationFixture{ID: id, Content: content}
			relevant = append(relevant, id)
		}
		cases = append(cases, types.EvaluationDatasetCase{
			CaseKey: strconv.Itoa(pair.QID), Question: pair.Question,
			ExpectedAnswer: pair.Answer, RelevantPassageIDs: relevant,
		})
	}
	ids := make([]string, 0, len(fixtureByID))
	for id := range fixtureByID {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	fixtures := make([]types.EvaluationFixture, 0, len(ids))
	for _, id := range ids {
		fixtures = append(fixtures, fixtureByID[id])
	}
	return cases, fixtures, nil
}

func hashEvaluationJSON(value any) string {
	encoded, _ := json.Marshal(value)
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func legacyEvaluationDetail(run *types.EvaluationRun, metrics []*types.EvaluationMetricValue) *types.EvaluationDetail {
	status := types.EvaluationStatuePending
	switch run.Status {
	case types.EvaluationRunStatusPreparing, types.EvaluationRunStatusRunning, types.EvaluationRunStatusCancelling:
		status = types.EvaluationStatueRunning
	case types.EvaluationRunStatusSucceeded:
		status = types.EvaluationStatueSuccess
	case types.EvaluationRunStatusFailed, types.EvaluationRunStatusCancelled:
		status = types.EvaluationStatueFailed
	}
	result := &types.MetricResult{}
	for _, metric := range metrics {
		if metric == nil || metric.CaseID != "" || metric.Value == nil {
			continue
		}
		value := *metric.Value
		switch metric.MetricName {
		case "precision":
			result.RetrievalMetrics.Precision = value
		case "recall":
			result.RetrievalMetrics.Recall = value
		case "ndcg3":
			result.RetrievalMetrics.NDCG3 = value
		case "ndcg10":
			result.RetrievalMetrics.NDCG10 = value
		case "mrr":
			result.RetrievalMetrics.MRR = value
		case "map":
			result.RetrievalMetrics.MAP = value
		case "bleu1":
			result.GenerationMetrics.BLEU1 = value
		case "bleu2":
			result.GenerationMetrics.BLEU2 = value
		case "bleu4":
			result.GenerationMetrics.BLEU4 = value
		case "rouge1":
			result.GenerationMetrics.ROUGE1 = value
		case "rouge2":
			result.GenerationMetrics.ROUGE2 = value
		case "rougel":
			result.GenerationMetrics.ROUGEL = value
		}
	}
	return &types.EvaluationDetail{Task: &types.EvaluationTask{
		ID: run.ID, TenantID: run.TenantID, DatasetID: run.Name,
		StartTime: run.CreatedAt, Status: status, ErrMsg: run.ErrorMessage,
		Total: run.TotalCases, Finished: run.CompletedCases + run.FailedCases + run.SkippedCases,
	}, Metric: result}
}
