package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/evalops"
	"github.com/Tencent/WeKnora/internal/infrastructure/chunker"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
)

const (
	evaluationMaxCases      = 10_000
	evaluationMaxFixtures   = 150_000
	evaluationMaxInputBytes = 256 << 20
	evaluationRunLease      = 15 * time.Minute
	evaluationHeartbeat     = 30 * time.Second
	evaluationResourceLease = 6 * time.Hour
	evaluationMetricVersion = "weknora.evalops.v2"
)

type evaluationInputBundle struct {
	Fixtures []types.EvaluationFixture `json:"fixtures"`
}

func (e *EvaluationService) CreateRun(ctx context.Context, request *types.EvaluationCreateRunRequest) (*types.EvaluationRun, error) {
	if request == nil {
		return nil, errors.New("evaluation request is required")
	}
	request.Config.ApplyDefaults()
	if err := request.Config.Budget.Validate(); err != nil {
		return nil, err
	}
	if request.Config.Generation.Prompt == "" {
		request.Config.Generation.Prompt = e.config.Conversation.Summary.Prompt
	}
	if request.Config.Generation.ContextTemplate == "" {
		request.Config.Generation.ContextTemplate = e.config.Conversation.Summary.ContextTemplate
	}
	if err := request.Config.Validate(); err != nil {
		return nil, err
	}
	if err := validateEvaluationBundle(request); err != nil {
		return nil, err
	}
	tenantID := types.MustTenantIDFromContext(ctx)
	configSnapshot, err := request.Config.CanonicalJSON()
	if err != nil {
		return nil, fmt.Errorf("snapshot evaluation config: %w", err)
	}
	fingerprint, err := request.Config.Fingerprint()
	if err != nil {
		return nil, fmt.Errorf("fingerprint evaluation config: %w", err)
	}
	inputBundle, err := json.Marshal(evaluationInputBundle{Fixtures: request.Fixtures})
	if err != nil {
		return nil, fmt.Errorf("snapshot evaluation fixtures: %w", err)
	}
	models, err := e.resolveEvaluationModels(ctx, request.Config)
	if err != nil {
		return nil, err
	}
	for _, raw := range models {
		if m, ok := raw.(map[string]any); ok && m["source"] != types.ModelSourceLocal && !request.Config.Budget.AllowPaid {
			return nil, errors.New("remote evaluation models require budget.allowPaid=true, including remote free endpoints")
		}
	}
	modelSnapshot, _ := evalops.CanonicalSnapshot(models)
	priceSnapshot, _ := evalops.CanonicalSnapshot(evaluationPriceSnapshot(tenantID, models))
	codeCommit, imageDigest := evaluationBuildProvenance()
	acceptedInput, err := json.Marshal(struct {
		Cases    []types.EvaluationDatasetCase `json:"cases"`
		Fixtures []types.EvaluationFixture     `json:"fixtures"`
	}{request.DatasetCases, request.Fixtures})
	if err != nil {
		return nil, err
	}
	acceptedHash := sha256.Sum256(acceptedInput)
	environmentSnapshot, _ := json.Marshal(map[string]any{
		"accepted_input_sha256": hex.EncodeToString(acceptedHash[:]),
		"go_version":            runtime.Version(), "go_os": runtime.GOOS, "go_arch": runtime.GOARCH,
		"code_commit": codeCommit, "image_digest": imageDigest,
		"source_snapshot_sha256":    os.Getenv("WEKNORA_SOURCE_SNAPSHOT_SHA256"),
		"working_tree_dirty":        os.Getenv("WEKNORA_WORKING_TREE_DIRTY") == "true",
		"controlled_retrieval_drop": os.Getenv("WEKNORA_EVALOPS_CONTROLLED_DEGRADATION") == "true" && strings.HasPrefix(request.Config.Name, "evalops-degradation-"),
	})
	now := time.Now().UTC()
	run := &types.EvaluationRun{
		ID: uuid.NewString(), TenantID: tenantID, Name: request.Config.Name,
		ConfigVersion: request.Config.Version, Status: types.EvaluationRunStatusQueued,
		GateStatus: types.EvaluationGateStatusNotEvaluated, DatasetHash: normalizeSHA256(request.DatasetHash),
		FixtureHash: normalizeSHA256(request.FixtureHash), ConfigFingerprint: fingerprint,
		ConfigSnapshot: configSnapshot, InputBundle: inputBundle, EnvironmentSnapshot: environmentSnapshot,
		ModelSnapshot: modelSnapshot, PriceSnapshot: priceSnapshot, SummarySnapshot: types.JSON(`{}`),
		PromptVersion: request.Config.Generation.PromptVersion, ParserVersion: request.Config.KnowledgeBase.Chunking.Strategy,
		CodeCommit: codeCommit, ImageDigest: imageDigest,
		RandomSeed: request.Config.Seed, BaselineRunID: firstNonEmpty(request.BaselineRunID, compareBaseline(request.Config.Compare)),
		RequestedBy: request.RequestedBy, QueuedAt: &now,
	}
	cases := make([]*types.EvaluationCase, 0, len(request.DatasetCases))
	for ordinal, item := range request.DatasetCases {
		expected, _ := json.Marshal(item.RelevantPassageIDs)
		metadata, _ := json.Marshal(item.Metadata)
		cases = append(cases, &types.EvaluationCase{
			ID: uuid.NewString(), TenantID: tenantID, RunID: run.ID, CaseKey: item.CaseKey, Ordinal: ordinal,
			Question: item.Question, ExpectedAnswer: item.ExpectedAnswer, ExpectedPassages: expected,
			InputSnapshot: metadata, Status: types.EvaluationCaseStatusPending,
		})
	}
	if err := e.evaluationRepository.CreateRunWithCases(ctx, run, cases); err != nil {
		return nil, err
	}
	if err := e.enqueueEvaluationRun(run); err != nil {
		// The durable queued row is intentional. Startup recovery (and a later
		// explicit retry) can repair a lost wake-up without duplicate cases.
		logger.Errorf(ctx, "evaluation run %s persisted but enqueue failed: %v", run.ID, err)
	}
	return run, nil
}

func evaluationPriceSnapshot(tenantID uint64, models map[string]any) map[string]any {
	result := make(map[string]any, len(models))
	for role, raw := range models {
		model, ok := raw.(map[string]any)
		if !ok || model == nil {
			continue
		}
		modelID, _ := model["id"].(string)
		entry := map[string]any{"model_id": modelID, "status": "unpriced"}
		if snapshot, found := modelcall.PriceSnapshotFor(tenantID, modelID); found {
			entry["status"] = "priced"
			entry["snapshot"] = snapshot
		}
		result[role] = entry
	}
	return result
}

func evaluationBuildProvenance() (string, string) {
	commit := strings.TrimSpace(os.Getenv("WEKNORA_CODE_COMMIT"))
	if commit == "" {
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, setting := range info.Settings {
				if setting.Key == "vcs.revision" {
					commit = setting.Value
					break
				}
			}
		}
	}
	return commit, strings.TrimSpace(os.Getenv("WEKNORA_IMAGE_DIGEST"))
}

func validateEvaluationBundle(request *types.EvaluationCreateRunRequest) error {
	if len(request.DatasetCases) == 0 || len(request.DatasetCases) > evaluationMaxCases {
		return fmt.Errorf("evaluation dataset must contain 1..%d cases", evaluationMaxCases)
	}
	if len(request.Fixtures) == 0 || len(request.Fixtures) > evaluationMaxFixtures {
		return fmt.Errorf("evaluation fixtures must contain 1..%d passages", evaluationMaxFixtures)
	}
	if normalizeSHA256(request.DatasetHash) != normalizeSHA256(request.Config.Dataset.SHA256) {
		return errors.New("evaluation dataset hash does not match benchmark config")
	}
	if request.Config.KnowledgeBase.FixtureSHA256 != "" && normalizeSHA256(request.FixtureHash) != normalizeSHA256(request.Config.KnowledgeBase.FixtureSHA256) {
		return errors.New("evaluation fixture hash does not match benchmark config")
	}
	fixtureIDs := make(map[string]struct{}, len(request.Fixtures))
	totalBytes := 0
	for _, fixture := range request.Fixtures {
		id := strings.TrimSpace(fixture.ID)
		if id == "" || len(id) > 256 || strings.TrimSpace(fixture.Content) == "" {
			return errors.New("evaluation fixtures require non-empty content and ids of at most 256 bytes")
		}
		if _, duplicate := fixtureIDs[id]; duplicate {
			return fmt.Errorf("duplicate fixture id %q", id)
		}
		fixtureIDs[id] = struct{}{}
		metadata, err := json.Marshal(fixture.Metadata)
		if err != nil {
			return fmt.Errorf("fixture %q metadata is not JSON serializable: %w", id, err)
		}
		totalBytes += len(id) + len(fixture.Content) + len(metadata)
	}
	caseKeys := make(map[string]struct{}, len(request.DatasetCases))
	for _, item := range request.DatasetCases {
		key := strings.TrimSpace(item.CaseKey)
		if key == "" || len(key) > 256 || strings.TrimSpace(item.Question) == "" {
			return errors.New("evaluation cases require non-empty questions and case_key values of at most 256 bytes")
		}
		if _, duplicate := caseKeys[key]; duplicate {
			return fmt.Errorf("duplicate evaluation case_key %q", key)
		}
		caseKeys[key] = struct{}{}
		for _, fixtureID := range item.RelevantPassageIDs {
			totalBytes += len(fixtureID)
			if _, ok := fixtureIDs[fixtureID]; !ok {
				return fmt.Errorf("case %q references missing fixture %q", key, fixtureID)
			}
		}
		metadata, err := json.Marshal(item.Metadata)
		if err != nil {
			return fmt.Errorf("case %q metadata is not JSON serializable: %w", key, err)
		}
		totalBytes += len(key) + len(item.Question) + len(item.ExpectedAnswer) + len(metadata)
	}
	if totalBytes > evaluationMaxInputBytes {
		return fmt.Errorf("evaluation input exceeds %d bytes", evaluationMaxInputBytes)
	}
	return nil
}

func normalizeSHA256(value string) string {
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(value)), "sha256:")
}

func compareBaseline(config *types.EvaluationCompareConfig) string {
	if config == nil {
		return ""
	}
	return config.BaselineRunID
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func (e *EvaluationService) resolveEvaluationModels(ctx context.Context, config types.EvaluationBenchmarkConfig) (map[string]any, error) {
	if !config.Retrieval.Rerank {
		config.Retrieval.RerankModelRef = ""
	}
	models, err := e.modelService.ListModels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list evaluation models: %w", err)
	}
	resolve := func(reference string, expected types.ModelType, required bool) (*types.Model, error) {
		if strings.TrimSpace(reference) == "" && !required {
			return nil, nil
		}
		var matches []*types.Model
		for _, model := range models {
			if model != nil && (model.ID == reference || model.Name == reference || model.DisplayName == reference) {
				matches = append(matches, model)
			}
		}
		if len(matches) != 1 {
			return nil, fmt.Errorf("model reference %q resolved to %d models", reference, len(matches))
		}
		if matches[0].Type != expected {
			return nil, fmt.Errorf("model %q has type %s, expected %s", reference, matches[0].Type, expected)
		}
		return matches[0], nil
	}
	embedding, err := resolve(config.KnowledgeBase.EmbeddingRef, types.ModelTypeEmbedding, true)
	if err != nil {
		return nil, err
	}
	generation, err := resolve(config.Generation.ModelRef, types.ModelTypeKnowledgeQA, true)
	if err != nil {
		return nil, err
	}
	rerank, err := resolve(config.Retrieval.RerankModelRef, types.ModelTypeRerank, config.Retrieval.Rerank)
	if err != nil {
		return nil, err
	}
	var judge *types.Model
	if config.Judge != nil {
		judge, err = resolve(config.Judge.ModelRef, types.ModelTypeKnowledgeQA, true)
		if err != nil {
			return nil, err
		}
	}
	compact := func(model *types.Model) any {
		if model == nil {
			return nil
		}
		return map[string]any{"config_identity": modelcall.ConfigIdentity{Provider: model.Parameters.Provider, BaseURL: model.Parameters.BaseURL, Model: model.Name, Dimensions: model.Parameters.EmbeddingParameters.Dimension, TruncateTokens: model.Parameters.EmbeddingParameters.TruncatePromptTokens}.Fingerprint(), "id": model.ID, "name": model.Name, "display_name": model.DisplayName, "type": model.Type, "source": model.Source, "provider": model.Parameters.Provider}
	}
	return map[string]any{"embedding": compact(embedding), "generation": compact(generation), "rerank": compact(rerank), "judge": compact(judge)}, nil
}

func (e *EvaluationService) enqueueEvaluationRun(run *types.EvaluationRun) error {
	payload, err := json.Marshal(types.EvaluationRunTaskPayload{TenantID: run.TenantID, RunID: run.ID, Initiator: run.RequestedBy})
	if err != nil {
		return err
	}
	// Deduplicate each recovery generation, without an archived old task ID
	// permanently blocking a durable run whose lease has expired.
	_, err = e.taskEnqueuer.Enqueue(asynq.NewTask(types.TypeEvaluationRun, payload), asynq.Queue(types.QueueEvaluation), asynq.MaxRetry(5), asynq.Timeout(24*time.Hour), asynq.TaskID(fmt.Sprintf("evalops:%s:%d", run.ID, run.Attempt)))
	if errors.Is(err, asynq.ErrTaskIDConflict) {
		return nil
	}
	return err
}

func (e *EvaluationService) ListRuns(ctx context.Context, opts types.EvaluationRunListOptions) ([]*types.EvaluationRun, error) {
	return e.evaluationRepository.ListRuns(ctx, types.MustTenantIDFromContext(ctx), opts)
}

func (e *EvaluationService) CountRuns(ctx context.Context, opts types.EvaluationRunListOptions) (int64, error) {
	return e.evaluationRepository.CountRuns(ctx, types.MustTenantIDFromContext(ctx), opts)
}

func (e *EvaluationService) GetRunDetail(ctx context.Context, runID string) (*types.EvaluationRunDetail, error) {
	tenantID := types.MustTenantIDFromContext(ctx)
	run, err := e.evaluationRepository.GetRun(ctx, tenantID, runID)
	if err != nil {
		return nil, err
	}
	metrics, err := e.evaluationRepository.ListMetricValues(ctx, tenantID, runID, "")
	if err != nil {
		return nil, err
	}
	gate := decodeEvaluationGate(run.SummarySnapshot, run.GateStatus, run.BaselineRunID)
	var budgetUsage *types.EvaluationBudgetUsage
	if reader, ok := e.evaluationRepository.(interface {
		GetEvaluationBudgetUsage(context.Context, uint64, string) (*types.EvaluationBudgetUsage, error)
	}); ok {
		budgetUsage, err = reader.GetEvaluationBudgetUsage(ctx, tenantID, runID)
		if err != nil {
			return nil, err
		}
	}
	percent := 0.0
	if run.TotalCases > 0 {
		percent = float64(run.CompletedCases+run.FailedCases+run.SkippedCases) * 100 / float64(run.TotalCases)
	}
	return &types.EvaluationRunDetail{Run: run, BudgetUsage: budgetUsage, Metrics: aggregateOnly(metrics), Gate: gate, Progress: types.EvaluationProgress{Completed: run.CompletedCases + run.FailedCases + run.SkippedCases, Total: run.TotalCases, Percent: percent}}, nil
}

func aggregateOnly(metrics []*types.EvaluationMetricValue) []*types.EvaluationMetricValue {
	result := make([]*types.EvaluationMetricValue, 0, len(metrics))
	for _, metric := range metrics {
		if metric.CaseID == "" {
			result = append(result, metric)
		}
	}
	return result
}

func decodeEvaluationGate(snapshot types.JSON, status types.EvaluationGateStatus, baseline string) types.EvaluationGateResult {
	result := types.EvaluationGateResult{Status: status, BaselineRunID: baseline, Rules: []types.EvaluationGateRuleResult{}}
	var envelope struct {
		Gate types.EvaluationGateResult `json:"gate"`
	}
	if json.Unmarshal(snapshot, &envelope) == nil && envelope.Gate.Status != "" {
		result = envelope.Gate
	}
	if result.Rules == nil {
		result.Rules = []types.EvaluationGateRuleResult{}
	}
	result.Metrics = append([]types.EvaluationGateRuleResult(nil), result.Rules...)
	return result
}

func (e *EvaluationService) ListCases(ctx context.Context, runID string) ([]*types.EvaluationCase, error) {
	return e.evaluationRepository.ListCases(ctx, types.MustTenantIDFromContext(ctx), runID)
}

func (e *EvaluationService) GetCaseDetail(ctx context.Context, runID, caseID string) (*types.EvaluationCaseDetail, error) {
	tenantID := types.MustTenantIDFromContext(ctx)
	item, err := e.evaluationRepository.GetCase(ctx, tenantID, runID, caseID)
	if err != nil {
		return nil, err
	}
	stages, err := e.evaluationRepository.ListStages(ctx, tenantID, runID, caseID)
	if err != nil {
		return nil, err
	}
	metrics, err := e.evaluationRepository.ListMetricValues(ctx, tenantID, runID, caseID)
	if err != nil {
		return nil, err
	}
	calls, _ := e.modelCallQuery.List(ctx, tenantID, types.ModelCallFilter{RunID: runID, CaseID: caseID, Limit: 1000})
	return &types.EvaluationCaseDetail{Case: item, Stages: stages, Metrics: metrics, Calls: calls}, nil
}

func (e *EvaluationService) CancelRun(ctx context.Context, runID string) (*types.EvaluationRun, error) {
	tenantID := types.MustTenantIDFromContext(ctx)
	if _, err := e.evaluationRepository.RequestCancel(ctx, tenantID, runID, time.Now().UTC()); err != nil {
		return nil, err
	}
	return e.evaluationRepository.GetRun(ctx, tenantID, runID)
}

func (e *EvaluationService) ProcessEvaluationRun(ctx context.Context, task *asynq.Task) error {
	var payload types.EvaluationRunTaskPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return fmt.Errorf("decode evaluation task: %w", err)
	}
	if payload.TenantID == 0 || payload.RunID == "" {
		return errors.New("invalid evaluation task scope")
	}
	ctx = context.WithValue(ctx, types.TenantIDContextKey, payload.TenantID)
	if tenant, err := e.tenantService.GetTenantByID(ctx, payload.TenantID); err == nil && tenant != nil {
		ctx = context.WithValue(ctx, types.TenantInfoContextKey, tenant)
	}
	owner := "evalops-" + uuid.NewString()
	now := time.Now().UTC()
	claimed, err := e.evaluationRepository.ClaimRun(ctx, payload.TenantID, payload.RunID, owner, now, now.Add(evaluationRunLease))
	if err != nil || !claimed {
		return err
	}
	if err := e.executeEvaluationRun(ctx, payload.TenantID, payload.RunID, owner); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		completed := time.Now().UTC()
		_, transitionErr := e.evaluationRepository.TransitionRunStatus(ctx, payload.TenantID, payload.RunID, types.EvaluationRunStatusUpdate{
			ExpectedLeaseOwner: owner,
			ExpectedStatuses:   []types.EvaluationRunStatus{types.EvaluationRunStatusPreparing, types.EvaluationRunStatusRunning, types.EvaluationRunStatusCancelling},
			Status:             types.EvaluationRunStatusFailed, ErrorCode: "EVALUATION_FAILED", ErrorMessage: truncateEvalError(err), CompletedAt: &completed,
		})
		if transitionErr != nil {
			return fmt.Errorf("evaluation failed: %v; persist failure: %w", err, transitionErr)
		}
		return nil
	}
	return nil
}

func truncateEvalError(err error) string {
	value := err.Error()
	if len(value) > 8192 {
		return value[:8192]
	}
	return value
}

func (e *EvaluationService) executeEvaluationRun(ctx context.Context, tenantID uint64, runID, owner string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		ticker := time.NewTicker(evaluationHeartbeat)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				ok, err := e.evaluationRepository.RenewRunLease(ctx, tenantID, runID, owner, now, now.Add(evaluationRunLease))
				if err != nil || !ok {
					cancel()
					return
				}
			}
		}
	}()
	run, err := e.evaluationRepository.GetRun(ctx, tenantID, runID)
	if err != nil {
		return err
	}
	var config types.EvaluationBenchmarkConfig
	if err := json.Unmarshal(run.ConfigSnapshot, &config); err != nil {
		return fmt.Errorf("decode config snapshot: %w", err)
	}
	var bundle evaluationInputBundle
	if err := json.Unmarshal(run.InputBundle, &bundle); err != nil {
		return fmt.Errorf("decode fixture snapshot: %w", err)
	}
	currentModels, err := e.resolveEvaluationModels(ctx, config)
	if err != nil {
		return err
	}
	currentSnapshot, err := evalops.CanonicalSnapshot(currentModels)
	if err != nil || !evaluationSnapshotsEqual(currentSnapshot, run.ModelSnapshot) {
		return errors.New("evaluation model configuration changed after submission; create a new run")
	}
	ctx, err = e.withEvaluationBudget(ctx, run, config)
	if err != nil {
		return err
	}
	models, err := e.resolveEvaluationModelEntities(ctx, config)
	if err != nil {
		return err
	}
	fixtureIndex := evaluationFixtureIndex{byID: map[string]int{}, byChunk: map[int]int{}}
	passages := []string{}
	for i, fixture := range bundle.Fixtures {
		fixtureIndex.byID[fixture.ID] = i
		parts := chunker.Split(fixture.Content, chunker.SplitterConfig{ChunkSize: config.KnowledgeBase.Chunking.Size, ChunkOverlap: config.KnowledgeBase.Chunking.Overlap, Separators: config.KnowledgeBase.Chunking.Separators, Strategy: config.KnowledgeBase.Chunking.Strategy})
		for _, part := range parts {
			if strings.TrimSpace(part.Content) != "" {
				fixtureIndex.byChunk[len(passages)] = i
				passages = append(passages, part.Content)
			}
		}
	}

	// A worker that takes over an expired run lease must retire the previous
	// worker's temporary KB before storing a new resource id. Otherwise the
	// SetTemporaryResourceLease update would make the old KB unreachable to the
	// recovery sweeper. Ownership of this run lease was established by the
	// caller before execution reaches this point.
	if run.TemporaryKnowledgeBaseID != "" && run.TemporaryResourceReleasedAt == nil {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		cleanupErr := e.knowledgeBaseService.DeleteKnowledgeBase(cleanupCtx, run.TemporaryKnowledgeBaseID)
		cancel()
		if cleanupErr != nil {
			return fmt.Errorf("remove previous temporary evaluation knowledge base: %w", cleanupErr)
		}
		if err := e.evaluationRepository.MarkTemporaryResourceReleased(ctx, tenantID, runID, time.Now().UTC()); err != nil {
			return fmt.Errorf("mark previous temporary evaluation resource released: %w", err)
		}
	}
	kb, err := e.knowledgeBaseService.CreateKnowledgeBase(ctx, &types.KnowledgeBase{
		IndexingStrategy: types.IndexingStrategy{VectorEnabled: true, KeywordEnabled: config.Retrieval.Keyword},
		Name:             "evalops-" + runID, Description: "temporary EvalOps fixture corpus", IsTemporary: true,
		EmbeddingModelID: models.embedding.ID, SummaryModelID: models.generation.ID,
		ChunkingConfig: types.ChunkingConfig{ChunkSize: config.KnowledgeBase.Chunking.Size, ChunkOverlap: config.KnowledgeBase.Chunking.Overlap, Separators: config.KnowledgeBase.Chunking.Separators, Strategy: config.KnowledgeBase.Chunking.Strategy},
	})
	if err != nil {
		return fmt.Errorf("create temporary evaluation knowledge base: %w", err)
	}
	var knowledgeID string
	// Install cleanup immediately after resource creation. Lease persistence and
	// every later setup step can fail, but none may leak the just-created KB.
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
		if knowledgeID != "" {
			_ = e.knowledgeService.DeleteKnowledge(cleanupCtx, knowledgeID)
		}
		if err := e.knowledgeBaseService.DeleteKnowledgeBase(cleanupCtx, kb.ID); err == nil {
			current, readErr := e.evaluationRepository.GetRun(cleanupCtx, tenantID, runID)
			if readErr == nil && current.TemporaryKnowledgeBaseID == kb.ID {
				_ = e.evaluationRepository.MarkTemporaryResourceReleased(cleanupCtx, tenantID, runID, time.Now().UTC())
			}
		}
	}()
	if err := e.evaluationRepository.SetTemporaryResourceLease(ctx, tenantID, runID, kb.ID, time.Now().UTC().Add(evaluationResourceLease)); err != nil {
		return err
	}
	if config.CorpusScope != "case" {
		knowledge, err := e.knowledgeService.CreateKnowledgeFromPassageSync(ctx, kb.ID, passages, "evalops")
		if err != nil {
			return fmt.Errorf("index temporary evaluation corpus: %w", err)
		}
		knowledgeID = knowledge.ID
		if err := modelcall.EvidenceError(ctx); err != nil {
			return fmt.Errorf("index ledger persistence failed: %w", err)
		}
		if knowledge.EnableStatus != "enabled" {
			return fmt.Errorf("evaluation corpus indexing failed: %s", knowledge.ErrorMessage)
		}
	}
	cases, err := e.evaluationRepository.ListCases(ctx, tenantID, runID)
	if err != nil {
		return err
	}
	for _, item := range cases {
		current, err := e.evaluationRepository.GetRun(ctx, tenantID, runID)
		if err != nil {
			return err
		}
		if current.Status == types.EvaluationRunStatusCancelling || current.Status == types.EvaluationRunStatusCancelled {
			return e.finishCancelledRun(ctx, tenantID, runID)
		}
		if item.Status.Terminal() {
			continue
		}
		claimed, err := e.evaluationRepository.ClaimCase(ctx, tenantID, runID, item.ID, owner, time.Now().UTC(), time.Now().UTC().Add(evaluationRunLease))
		if err != nil {
			return err
		}
		if !claimed {
			continue
		}
		item, err = e.evaluationRepository.GetCase(ctx, tenantID, runID, item.ID)
		if err != nil {
			return err
		}
		caseIndex := fixtureIndex
		if config.CorpusScope == "case" {
			var input struct {
				ContextIDs []string `json:"context_ids"`
			}
			if err := json.Unmarshal(item.InputSnapshot, &input); err != nil {
				return err
			}
			if len(input.ContextIDs) == 0 {
				return errors.New("case corpus requires context_ids")
			}
			caseIndex = evaluationFixtureIndex{byID: fixtureIndex.byID, byChunk: map[int]int{}}
			casePassages := []string{}
			for _, id := range input.ContextIDs {
				ordinal, ok := fixtureIndex.byID[id]
				if !ok {
					return fmt.Errorf("unknown case context %s", id)
				}
				parts := chunker.Split(bundle.Fixtures[ordinal].Content, chunker.SplitterConfig{ChunkSize: config.KnowledgeBase.Chunking.Size, ChunkOverlap: config.KnowledgeBase.Chunking.Overlap, Separators: config.KnowledgeBase.Chunking.Separators, Strategy: config.KnowledgeBase.Chunking.Strategy})
				for _, part := range parts {
					if strings.TrimSpace(part.Content) != "" {
						caseIndex.byChunk[len(casePassages)] = ordinal
						casePassages = append(casePassages, part.Content)
					}
				}
			}
			knowledge, err := e.knowledgeService.CreateKnowledgeFromPassageSync(ctx, kb.ID, casePassages, "evalops")
			if err != nil {
				return err
			}
			knowledgeID = knowledge.ID
			if knowledge.EnableStatus != "enabled" {
				return fmt.Errorf("case corpus indexing failed: %s", knowledge.ErrorMessage)
			}
		}
		caseCtx, stopHeartbeat := context.WithCancel(ctx)
		heartbeatErrors := make(chan error, 1)
		go e.heartbeatEvaluationCase(caseCtx, stopHeartbeat, tenantID, runID, item.ID, owner, heartbeatErrors)
		caseErr := e.executeEvaluationCase(caseCtx, run, item, kb.ID, caseIndex, models)
		stopHeartbeat()
		if config.CorpusScope == "case" && knowledgeID != "" {
			if err := e.knowledgeService.DeleteKnowledge(ctx, knowledgeID); err != nil {
				return err
			}
			knowledgeID = ""
		}
		if evidenceErr := modelcall.EvidenceError(caseCtx); evidenceErr != nil {
			return fmt.Errorf("evaluation ledger persistence failed: %w", evidenceErr)
		}
		select {
		case heartbeatErr := <-heartbeatErrors:
			return fmt.Errorf("case heartbeat: %v: %w", heartbeatErr, context.Canceled)
		default:
		}
		if caseErr != nil {
			completed := time.Now().UTC()
			_, err = e.evaluationRepository.TransitionCaseStatus(ctx, tenantID, runID, item.ID, types.EvaluationCaseStatusUpdate{ExpectedLeaseOwner: owner, ExpectedStatuses: []types.EvaluationCaseStatus{types.EvaluationCaseStatusRunning}, Status: types.EvaluationCaseStatusFailed, Classification: "technical_failure", ErrorCode: "CASE_FAILED", ErrorMessage: truncateEvalError(caseErr), CompletedAt: &completed})
			if err != nil {
				return err
			}
		} else {
			completed := time.Now().UTC()
			_, err = e.evaluationRepository.TransitionCaseStatus(ctx, tenantID, runID, item.ID, types.EvaluationCaseStatusUpdate{ExpectedLeaseOwner: owner, ExpectedStatuses: []types.EvaluationCaseStatus{types.EvaluationCaseStatusRunning}, Status: types.EvaluationCaseStatusSucceeded, Classification: "evaluated", GeneratedAnswer: item.GeneratedAnswer, LastSuccessfulStage: item.LastSuccessfulStage, CompletedAt: &completed})
			if err != nil {
				return err
			}
		}
		if err := e.refreshEvaluationProgress(ctx, tenantID, runID); err != nil {
			return err
		}
		_, _ = e.evaluationRepository.RenewRunLease(ctx, tenantID, runID, owner, time.Now().UTC(), time.Now().UTC().Add(evaluationRunLease))
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := e.aggregateEvaluationRun(ctx, tenantID, runID, config); err != nil {
		return err
	}
	completed := time.Now().UTC()
	_, err = e.evaluationRepository.TransitionRunStatus(ctx, tenantID, runID, types.EvaluationRunStatusUpdate{ExpectedLeaseOwner: owner, ExpectedStatuses: []types.EvaluationRunStatus{types.EvaluationRunStatusRunning}, Status: types.EvaluationRunStatusSucceeded, CompletedAt: &completed})
	return err
}

func (e *EvaluationService) heartbeatEvaluationCase(
	ctx context.Context,
	cancel context.CancelFunc,
	tenantID uint64,
	runID, caseID, owner string,
	errCh chan<- error,
) {
	ticker := time.NewTicker(evaluationHeartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			leaseUntil := now.Add(evaluationRunLease)
			runRenewed, err := e.evaluationRepository.RenewRunLease(ctx, tenantID, runID, owner, now, leaseUntil)
			if err == nil && runRenewed {
				var caseRenewed bool
				caseRenewed, err = e.evaluationRepository.RenewCaseLease(ctx, tenantID, runID, caseID, owner, leaseUntil)
				if err == nil && caseRenewed {
					continue
				}
			}
			if err == nil {
				err = errors.New("evaluation lease ownership was lost")
			}
			cancel()
			select {
			case errCh <- err:
			default:
			}
			return
		}
	}
}

type evaluationResolvedModels struct{ embedding, generation, rerank, judge *types.Model }

func (e *EvaluationService) resolveEvaluationModelEntities(ctx context.Context, config types.EvaluationBenchmarkConfig) (evaluationResolvedModels, error) {
	if !config.Retrieval.Rerank {
		config.Retrieval.RerankModelRef = ""
	}
	models, err := e.modelService.ListModels(ctx)
	if err != nil {
		return evaluationResolvedModels{}, err
	}
	find := func(ref string, kind types.ModelType, required bool) (*types.Model, error) {
		if ref == "" && !required {
			return nil, nil
		}
		var found *types.Model
		for _, model := range models {
			if model != nil && (model.ID == ref || model.Name == ref || model.DisplayName == ref) {
				if found != nil {
					return nil, fmt.Errorf("ambiguous model ref %q", ref)
				}
				found = model
			}
		}
		if found == nil {
			return nil, fmt.Errorf("model ref %q not found", ref)
		}
		if found.Type != kind {
			return nil, fmt.Errorf("model ref %q has wrong type %s", ref, found.Type)
		}
		return found, nil
	}
	result := evaluationResolvedModels{}
	result.embedding, err = find(config.KnowledgeBase.EmbeddingRef, types.ModelTypeEmbedding, true)
	if err != nil {
		return result, err
	}
	result.generation, err = find(config.Generation.ModelRef, types.ModelTypeKnowledgeQA, true)
	if err != nil {
		return result, err
	}
	result.rerank, err = find(config.Retrieval.RerankModelRef, types.ModelTypeRerank, config.Retrieval.Rerank)
	if err != nil {
		return result, err
	}
	if config.Judge != nil {
		result.judge, err = find(config.Judge.ModelRef, types.ModelTypeKnowledgeQA, true)
	}
	return result, err
}

func (e *EvaluationService) executeEvaluationCase(ctx context.Context, run *types.EvaluationRun, item *types.EvaluationCase, kbID string, fixtureIndex evaluationFixtureIndex, models evaluationResolvedModels) error {
	var config types.EvaluationBenchmarkConfig
	if err := json.Unmarshal(run.ConfigSnapshot, &config); err != nil {
		return err
	}
	stages, err := e.evaluationRepository.ListStages(ctx, run.TenantID, run.ID, item.ID)
	if err != nil {
		return err
	}
	metrics, err := e.evaluationRepository.ListMetricValues(ctx, run.TenantID, run.ID, item.ID)
	if err != nil {
		return err
	}
	var inputMetadata struct {
		Task string `json:"task"`
	}
	_ = json.Unmarshal(item.InputSnapshot, &inputMetadata)
	if checkpoint, judgeComplete := evaluationGenerationCheckpoint(stages, metrics, inputMetadata.Task == "retrieval"); checkpoint != nil {
		managed := &types.ChatManage{PipelineState: types.PipelineState{
			ChatResponse: &types.ChatResponse{Content: checkpoint.GeneratedAnswer},
			MergeResult:  checkpoint.MergeResult,
		}}
		item.GeneratedAnswer = checkpoint.GeneratedAnswer
		item.LastSuccessfulStage = string(types.EvaluationStageGeneration)
		if config.Judge != nil && models.judge != nil && !judgeComplete {
			if err := e.executeEvaluationJudge(ctx, run, item, managed, models.judge, *config.Judge); err != nil {
				logger.Warnf(ctx, "EvalOps judge unavailable while resuming case %s: %v", item.CaseKey, err)
				return nil
			}
			item.LastSuccessfulStage = string(types.EvaluationStageJudge)
		} else if judgeComplete {
			item.LastSuccessfulStage = string(types.EvaluationStageJudge)
		}
		return nil
	}
	started := time.Now().UTC()
	chatManage := &types.ChatManage{PipelineRequest: types.PipelineRequest{
		Query: item.Question, KnowledgeBaseIDs: []string{kbID}, SearchTargets: types.SearchTargets{&types.SearchTarget{Type: types.SearchTargetTypeKnowledgeBase, KnowledgeBaseID: kbID}},
		VectorThreshold: config.Retrieval.VectorThreshold, KeywordThreshold: config.Retrieval.KeywordThreshold, EmbeddingTopK: config.Retrieval.TopK,
		RerankModelID: modelID(models.rerank), RerankTopK: config.Retrieval.RerankTopK, RerankThreshold: config.Retrieval.RerankThreshold,
		ChatModelID: models.generation.ID, MaxRounds: e.config.Conversation.MaxRounds,
		SummaryConfig:    types.SummaryConfig{Thinking: config.Generation.Thinking, Prompt: config.Generation.Prompt, ContextTemplate: config.Generation.ContextTemplate, NoMatchPrefix: e.config.Conversation.Summary.NoMatchPrefix, Temperature: config.Generation.Temperature, Seed: int(config.Generation.Seed), MaxTokens: config.Generation.MaxTokens, MaxCompletionTokens: config.Generation.MaxTokens},
		FallbackStrategy: types.FallbackStrategyFixed, FallbackResponse: "insufficient information",
	}, PipelineState: types.PipelineState{
		// Evaluation skips query understanding. Search and rerank consume the
		// initialized retrieval query, just as in the normal session entry point.
		RewriteQuery: item.Question,
	}}
	stage := &types.EvaluationStage{TenantID: run.TenantID, RunID: run.ID, CaseID: item.ID, StageName: types.EvaluationStageGeneration, Attempt: max(item.Attempt, 1), Status: types.EvaluationStageStatusRunning, StartedAt: &started, InputSummary: mustEvalJSON(map[string]any{"question_bytes": len(item.Question), "top_k": config.Retrieval.TopK})}
	_ = e.evaluationRepository.UpsertStage(ctx, run.TenantID, stage)
	stageDurations := map[types.EvaluationStageName]time.Duration{}
	var experiment struct {
		Drop bool `json:"controlled_retrieval_drop"`
	}
	_ = json.Unmarshal(run.EnvironmentSnapshot, &experiment)
	var fault *evaluationRetrievalFault
	ctx = evalops.WithStageObserver(ctx, func(observation evalops.StageObservation) {
		name := evaluationStageForEvent(observation.Name)
		if name != "" {
			stageDurations[name] += observation.Duration
		}
		if experiment.Drop && observation.Err == nil && (observation.Name == string(types.CHUNK_MERGE) ||
			(inputMetadata.Task == "retrieval" && observation.Name == string(types.CHUNK_RERANK))) {
			fault = dropEvaluationRetrieval(chatManage, fixtureIndex)
		}
	})
	ctx = modelcall.WithEvalScope(ctx, run.ID, item.ID)
	pipeline := types.Pipline["rag"]
	if inputMetadata.Task == "retrieval" {
		pipeline = []types.EventType{types.CHUNK_SEARCH, types.CHUNK_RERANK}
	}
	err = e.sessionService.KnowledgeQAByEvent(ctx, chatManage, pipeline)
	completed := time.Now().UTC()
	stage.DurationMS = completed.Sub(started).Milliseconds()
	stage.CompletedAt = &completed
	if err != nil {
		stage.Status = types.EvaluationStageStatusFailed
		stage.ErrorCode = "PIPELINE_FAILED"
		stage.ErrorMessage = truncateEvalError(err)
		_ = e.evaluationRepository.UpsertStage(ctx, run.TenantID, stage)
		return err
	}
	stage.Status = types.EvaluationStageStatusSucceeded
	if duration := stageDurations[types.EvaluationStageGeneration]; duration > 0 {
		stage.DurationMS = duration.Milliseconds()
	}
	stage.OutputSnapshot = mustEvalJSON(evaluationGenerationOutput{
		ControlledDegradation: fault,
		RetrievedPassageIDs:   evaluationRetrievedFixtureIDs(chatManage, fixtureIndex),
		GeneratedAnswer:       chatContent(chatManage), MergeResult: chatManage.MergeResult,
		AnswerBytes: len(chatContent(chatManage)), SearchResults: len(chatManage.SearchResult), RerankResults: len(chatManage.RerankResult),
	})
	for _, name := range []types.EvaluationStageName{types.EvaluationStageRetrieval, types.EvaluationStageRerank} {
		duration, present := stageDurations[name]
		if !present {
			continue
		}
		stageStarted := started
		stageCompleted := stageStarted.Add(duration)
		if err := e.evaluationRepository.UpsertStage(ctx, run.TenantID, &types.EvaluationStage{TenantID: run.TenantID, RunID: run.ID, CaseID: item.ID, StageName: name, Attempt: max(item.Attempt, 1), Status: types.EvaluationStageStatusSucceeded, StartedAt: &stageStarted, CompletedAt: &stageCompleted, DurationMS: duration.Milliseconds(), OutputSnapshot: mustEvalJSON(map[string]any{"observed_pipeline_events": true})}); err != nil {
			return err
		}
	}
	if err := e.persistEvaluationCaseMetrics(ctx, run, item, chatManage, fixtureIndex, completed.Sub(started).Milliseconds()); err != nil {
		return err
	}
	// The successful generation checkpoint is written only after every
	// deterministic case metric. A crash during metric writes therefore replays
	// the case and idempotently overwrites partial evidence instead of resuming
	// from an incomplete checkpoint.
	if err := e.evaluationRepository.UpsertStage(ctx, run.TenantID, stage); err != nil {
		return err
	}
	item.GeneratedAnswer = chatContent(chatManage)
	item.LastSuccessfulStage = string(types.EvaluationStageGeneration)
	if config.Judge != nil && models.judge != nil {
		if err := e.executeEvaluationJudge(ctx, run, item, chatManage, models.judge, *config.Judge); err != nil {
			logger.Warnf(ctx, "EvalOps judge unavailable for case %s: %v", item.CaseKey, err)
		} else {
			item.LastSuccessfulStage = string(types.EvaluationStageJudge)
		}
	}
	return nil
}

var evaluationDeterministicMetricNames = [...]string{
	"precision", "recall", "ndcg3", "ndcg10", "mrr", "map", "hit_rate", "context_coverage",
	"bleu1", "bleu2", "bleu4", "rouge1", "rouge2", "rougel", "total_latency_ms",
}

const evaluationDeterministicMetricCount = len(evaluationDeterministicMetricNames)

type evaluationGenerationOutput struct {
	ControlledDegradation *evaluationRetrievalFault `json:"controlled_degradation,omitempty"`
	RetrievedPassageIDs   []string                  `json:"retrieved_passage_ids"`
	GeneratedAnswer       string                    `json:"generated_answer"`
	MergeResult           []*types.SearchResult     `json:"merge_result"`
	AnswerBytes           int                       `json:"answer_bytes"`
	SearchResults         int                       `json:"search_results"`
	RerankResults         int                       `json:"rerank_results"`
}

type evaluationRetrievalFault struct {
	Kind             string   `json:"kind"`
	BeforePassageIDs []string `json:"before_passage_ids"`
	RemovedSearch    int      `json:"removed_search"`
	RemovedRerank    int      `json:"removed_rerank"`
	RemovedMerge     int      `json:"removed_merge"`
}

// dropEvaluationRetrieval changes real pipeline evidence, never metric values.
// Generation continues with the original prompt and the now-empty contexts.
func dropEvaluationRetrieval(managed *types.ChatManage, index evaluationFixtureIndex) *evaluationRetrievalFault {
	fault := &evaluationRetrievalFault{Kind: "drop_all_retrieval_before_generation",
		BeforePassageIDs: evaluationRetrievedFixtureIDs(managed, index),
		RemovedSearch:    len(managed.SearchResult), RemovedRerank: len(managed.RerankResult), RemovedMerge: len(managed.MergeResult)}
	managed.SearchResult, managed.RerankResult, managed.MergeResult = nil, nil, nil
	return fault
}

func evaluationGenerationCheckpoint(
	stages []*types.EvaluationStage,
	metrics []*types.EvaluationMetricValue,
	retrievalOnly ...bool,
) (*evaluationGenerationOutput, bool) {
	retrieval := len(retrievalOnly) > 0 && retrievalOnly[0]
	deterministic := make(map[string]struct{}, evaluationDeterministicMetricCount)
	for _, metric := range metrics {
		if metric != nil && metric.MetricVersion == evaluationMetricVersion {
			deterministic[metric.MetricName] = struct{}{}
		}
	}
	for _, required := range evaluationDeterministicMetricNames {
		if retrieval && (strings.HasPrefix(required, "bleu") || strings.HasPrefix(required, "rouge")) {
			continue
		}
		if _, found := deterministic[required]; !found {
			return nil, false
		}
	}
	var checkpoint *evaluationGenerationOutput
	judgeComplete := false
	for _, stage := range stages {
		if stage == nil || stage.Status != types.EvaluationStageStatusSucceeded {
			continue
		}
		switch stage.StageName {
		case types.EvaluationStageJudge:
			judgeComplete = true
		case types.EvaluationStageGeneration:
			var output *evaluationGenerationOutput
			// Retrieval-only cases deliberately have no generated answer. Their
			// successful stage plus complete metrics is still a durable checkpoint.
			if json.Unmarshal(stage.OutputSnapshot, &output) == nil && output != nil && (retrieval || output.GeneratedAnswer != "") {
				checkpoint = output
			}
		}
	}
	return checkpoint, judgeComplete
}

func evaluationStageForEvent(event string) types.EvaluationStageName {
	switch types.EventType(event) {
	case types.CHUNK_SEARCH, types.CHUNK_SEARCH_PARALLEL, types.ENTITY_SEARCH, types.CHUNK_MERGE, types.FILTER_TOP_K:
		return types.EvaluationStageRetrieval
	case types.CHUNK_RERANK:
		return types.EvaluationStageRerank
	case types.INTO_CHAT_MESSAGE, types.CHAT_COMPLETION, types.CHAT_COMPLETION_STREAM:
		return types.EvaluationStageGeneration
	default:
		return ""
	}
}

func modelID(model *types.Model) string {
	if model == nil {
		return ""
	}
	return model.ID
}

const evaluationJudgePromptV1 = `You are a deterministic RAG evaluation judge. Score the generated answer from 0 to 1 for correctness, faithfulness to the retrieved context, relevance to the question, and overall quality. Return only one JSON object with numeric keys correctness, faithfulness, relevance, overall and a short string reason. Do not add markdown.`

func (e *EvaluationService) executeEvaluationJudge(ctx context.Context, run *types.EvaluationRun, item *types.EvaluationCase, managed *types.ChatManage, judgeModel *types.Model, config types.EvaluationJudgeConfig) error {
	model, err := e.modelService.GetChatModel(ctx, judgeModel.ID)
	if err != nil {
		return err
	}
	started := time.Now().UTC()
	answer := chatContent(managed)
	contextBytes, _ := json.Marshal(managed.MergeResult)
	user := fmt.Sprintf("question: %s\nexpected answer: %s\ngenerated answer: %s\nretrieved context: %s", item.Question, item.ExpectedAnswer, answer, truncateEvaluationString(string(contextBytes), 32<<10))
	type judgeOutput struct {
		Correctness  float64 `json:"correctness"`
		Faithfulness float64 `json:"faithfulness"`
		Relevance    float64 `json:"relevance"`
		Overall      float64 `json:"overall"`
		Reason       string  `json:"reason"`
	}
	repeats := max(config.Repeats, 1)
	outputs := make([]judgeOutput, 0, repeats)
	rawOutputs := make([]string, 0, repeats)
	usages := make([]types.TokenUsage, 0, repeats)
	stage := &types.EvaluationStage{TenantID: run.TenantID, RunID: run.ID, CaseID: item.ID, StageName: types.EvaluationStageJudge, Attempt: max(item.Attempt, 1), StartedAt: &started, InputSummary: mustEvalJSON(map[string]any{"prompt_version": firstNonEmpty(config.PromptVersion, "judge-v1"), "question_bytes": len(item.Question), "answer_bytes": len(answer), "repeats": repeats})}
	for repetition := 0; repetition < repeats; repetition++ {
		response, callErr := model.Chat(ctx, []chat.Message{{Role: "system", Content: evaluationJudgePromptV1}, {Role: "user", Content: user}}, &chat.ChatOptions{Temperature: config.Temperature, Seed: int(config.Seed) + repetition, MaxTokens: 512})
		if callErr != nil {
			stage.Status, stage.ErrorCode, stage.ErrorMessage = types.EvaluationStageStatusFailed, "JUDGE_CALL_FAILED", truncateEvalError(callErr)
			completed := time.Now().UTC()
			stage.CompletedAt, stage.DurationMS = &completed, completed.Sub(started).Milliseconds()
			_ = e.evaluationRepository.UpsertStage(ctx, run.TenantID, stage)
			return callErr
		}
		raw := strings.TrimSpace(response.Content)
		raw = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(raw, "```json"), "```"), "```"))
		var output judgeOutput
		if err := json.Unmarshal([]byte(raw), &output); err != nil {
			stage.Status, stage.ErrorCode, stage.ErrorMessage = types.EvaluationStageStatusFailed, "JUDGE_PARSE_FAILED", "judge response did not match v1 JSON schema"
			stage.OutputSnapshot = mustEvalJSON(map[string]any{"raw": truncateEvaluationString(raw, 16<<10), "repetition": repetition})
			completed := time.Now().UTC()
			stage.CompletedAt, stage.DurationMS = &completed, completed.Sub(started).Milliseconds()
			_ = e.evaluationRepository.UpsertStage(ctx, run.TenantID, stage)
			return err
		}
		for name, value := range map[string]float64{"correctness": output.Correctness, "faithfulness": output.Faithfulness, "relevance": output.Relevance, "judge_overall": output.Overall} {
			if value < 0 || value > 1 {
				rangeErr := fmt.Errorf("judge metric %s outside [0,1]", name)
				stage.Status, stage.ErrorCode, stage.ErrorMessage = types.EvaluationStageStatusFailed, "JUDGE_RANGE_INVALID", rangeErr.Error()
				stage.OutputSnapshot = mustEvalJSON(map[string]any{"raw": truncateEvaluationString(raw, 16<<10), "repetition": repetition})
				completed := time.Now().UTC()
				stage.CompletedAt, stage.DurationMS = &completed, completed.Sub(started).Milliseconds()
				_ = e.evaluationRepository.UpsertStage(ctx, run.TenantID, stage)
				return rangeErr
			}
		}
		outputs = append(outputs, output)
		rawOutputs = append(rawOutputs, truncateEvaluationString(raw, 16<<10))
		usages = append(usages, response.Usage)
	}
	series := map[string][]float64{"correctness": {}, "faithfulness": {}, "relevance": {}, "judge_overall": {}}
	for _, output := range outputs {
		series["correctness"] = append(series["correctness"], output.Correctness)
		series["faithfulness"] = append(series["faithfulness"], output.Faithfulness)
		series["relevance"] = append(series["relevance"], output.Relevance)
		series["judge_overall"] = append(series["judge_overall"], output.Overall)
	}
	unstable := false
	for name, values := range series {
		minimum, maximum, score := values[0], values[0], evalMean(values)
		for _, value := range values[1:] {
			minimum, maximum = math.Min(minimum, value), math.Max(maximum, value)
		}
		var metricValue *float64
		if maximum-minimum <= .25 {
			metricValue = &score
		} else {
			unstable = true
		}
		low, high := minimum, maximum
		if err := e.evaluationRepository.UpsertMetricValue(ctx, run.TenantID, &types.EvaluationMetricValue{
			TenantID: run.TenantID, RunID: run.ID, CaseID: item.ID,
			Category: types.EvaluationMetricCategoryAnswer, MetricName: name,
			MetricVersion: firstNonEmpty(config.PromptVersion, "judge-v1"), Value: metricValue,
			Unit: "ratio", SampleCount: repeats, CILow: &low, CIHigh: &high,
			Comparator: types.EvaluationMetricHigherIsBetter,
			Metadata:   mustEvalJSON(map[string]any{"range": maximum - minimum, "unstable": metricValue == nil}),
		}); err != nil {
			return err
		}
	}
	completed := time.Now().UTC()
	stage.CompletedAt, stage.DurationMS = &completed, completed.Sub(started).Milliseconds()
	stage.Status = types.EvaluationStageStatusSucceeded
	stage.OutputSnapshot = mustEvalJSON(map[string]any{"outputs": outputs, "raw": rawOutputs, "unstable": unstable, "stability_range_limit": .25})
	stage.UsageSnapshot = mustEvalJSON(usages)
	return e.evaluationRepository.UpsertStage(ctx, run.TenantID, stage)
}

func truncateEvaluationString(value string, maximum int) string {
	if len(value) > maximum {
		return value[:maximum]
	}
	return value
}
func chatContent(chat *types.ChatManage) string {
	if chat.ChatResponse == nil {
		return ""
	}
	return chat.ChatResponse.Content
}
func mustEvalJSON(value any) types.JSON { raw, _ := json.Marshal(value); return raw }

func (e *EvaluationService) persistEvaluationCaseMetrics(ctx context.Context, run *types.EvaluationRun, item *types.EvaluationCase, chat *types.ChatManage, fixtureIndex evaluationFixtureIndex, durationMS int64) error {
	var relevant []string
	if err := json.Unmarshal(item.ExpectedPassages, &relevant); err != nil {
		return err
	}
	groundTruth := make([]int, 0, len(relevant))
	for _, id := range relevant {
		if index, ok := fixtureIndex.byID[id]; ok {
			groundTruth = append(groundTruth, index)
		}
	}
	source := chat.RerankResult
	if len(source) == 0 {
		source = chat.SearchResult
	}
	retrieved := make([]int, 0, len(source))
	seen := map[int]struct{}{}
	for _, result := range source {
		if result == nil {
			continue
		}
		id, mapped := fixtureIndex.byChunk[evaluationPassageID(result)]
		if !mapped {
			continue
		}
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			retrieved = append(retrieved, id)
		}
	}
	list := &MetricList{}
	list.Append(&types.MetricInput{RetrievalGT: [][]int{groundTruth}, RetrievalIDs: retrieved, GeneratedTexts: chatContent(chat), GeneratedGT: item.ExpectedAnswer})
	result := list.Avg()
	var nativeLabels struct {
		Qrels map[string]float64 `json:"qrels"`
	}
	_ = json.Unmarshal(item.InputSnapshot, &nativeLabels)
	if len(nativeLabels.Qrels) > 0 {
		ids := evaluationRetrievedFixtureIDs(chat, fixtureIndex)
		result.RetrievalMetrics.NDCG3 = evalops.GradedNDCG(ids, nativeLabels.Qrels, 3)
		result.RetrievalMetrics.NDCG10 = evalops.GradedNDCG(ids, nativeLabels.Qrels, 10)
	}
	hit := 0.0
	relevantSet := map[int]struct{}{}
	for _, id := range groundTruth {
		relevantSet[id] = struct{}{}
	}
	for _, id := range retrieved {
		if _, ok := relevantSet[id]; ok {
			hit = 1
			break
		}
	}
	values := []struct {
		category   types.EvaluationMetricCategory
		name       string
		value      float64
		unit       string
		comparator types.EvaluationMetricComparator
	}{
		{types.EvaluationMetricCategoryRetrieval, "precision", result.RetrievalMetrics.Precision, "ratio", types.EvaluationMetricHigherIsBetter}, {types.EvaluationMetricCategoryRetrieval, "recall", result.RetrievalMetrics.Recall, "ratio", types.EvaluationMetricHigherIsBetter},
		{types.EvaluationMetricCategoryRetrieval, "ndcg3", result.RetrievalMetrics.NDCG3, "ratio", types.EvaluationMetricHigherIsBetter}, {types.EvaluationMetricCategoryRetrieval, "ndcg10", result.RetrievalMetrics.NDCG10, "ratio", types.EvaluationMetricHigherIsBetter},
		{types.EvaluationMetricCategoryRetrieval, "mrr", result.RetrievalMetrics.MRR, "ratio", types.EvaluationMetricHigherIsBetter}, {types.EvaluationMetricCategoryRetrieval, "map", result.RetrievalMetrics.MAP, "ratio", types.EvaluationMetricHigherIsBetter},
		{types.EvaluationMetricCategoryRetrieval, "hit_rate", hit, "ratio", types.EvaluationMetricHigherIsBetter}, {types.EvaluationMetricCategoryRetrieval, "context_coverage", result.RetrievalMetrics.Recall, "ratio", types.EvaluationMetricHigherIsBetter},
		{types.EvaluationMetricCategoryAnswer, "bleu1", result.GenerationMetrics.BLEU1, "ratio", types.EvaluationMetricHigherIsBetter}, {types.EvaluationMetricCategoryAnswer, "bleu2", result.GenerationMetrics.BLEU2, "ratio", types.EvaluationMetricHigherIsBetter}, {types.EvaluationMetricCategoryAnswer, "bleu4", result.GenerationMetrics.BLEU4, "ratio", types.EvaluationMetricHigherIsBetter},
		{types.EvaluationMetricCategoryAnswer, "rouge1", result.GenerationMetrics.ROUGE1, "ratio", types.EvaluationMetricHigherIsBetter}, {types.EvaluationMetricCategoryAnswer, "rouge2", result.GenerationMetrics.ROUGE2, "ratio", types.EvaluationMetricHigherIsBetter}, {types.EvaluationMetricCategoryAnswer, "rougel", result.GenerationMetrics.ROUGEL, "ratio", types.EvaluationMetricHigherIsBetter},
		{types.EvaluationMetricCategoryLatency, "total_latency_ms", float64(durationMS), "ms", types.EvaluationMetricLowerIsBetter},
	}
	var metadata struct {
		Language        string   `json:"language"`
		Task            string   `json:"task"`
		Answers         []string `json:"answers"`
		AnswerGroups    []any    `json:"answer_groups"`
		ExpectedRefusal bool     `json:"expected_refusal"`
	}
	_ = json.Unmarshal(item.InputSnapshot, &metadata)
	if len(metadata.Answers) == 0 && item.ExpectedAnswer != "" {
		metadata.Answers = []string{item.ExpectedAnswer}
	}
	if metadata.Task != "retrieval" {
		prediction, version := chatContent(chat), "v1"
		var scoringConfig types.EvaluationBenchmarkConfig
		if len(run.ConfigSnapshot) > 0 {
			if err := json.Unmarshal(run.ConfigSnapshot, &scoringConfig); err != nil {
				return err
			}
		}
		if scoringConfig.AnswerScoringVersion == "v2" {
			prediction, version = evalops.AnswerBody(prediction), "v2"
		}
		em, f1 := evalops.AnswerScores(prediction, metadata.Answers, metadata.Language)
		for name, score := range map[string]float64{"answer_em": em, "answer_f1": f1} {
			if err := e.evaluationRepository.UpsertMetricValue(ctx, run.TenantID, &types.EvaluationMetricValue{TenantID: run.TenantID, RunID: run.ID, CaseID: item.ID, Category: types.EvaluationMetricCategoryAnswer, MetricName: name, MetricVersion: "weknora.answer." + metadata.Language + "." + version, Value: &score, Unit: "ratio", SampleCount: 1, Comparator: types.EvaluationMetricHigherIsBetter}); err != nil {
				return err
			}
		}
		if metadata.Task == "robustness" {
			score := evalops.RGBAnswerCorrect(chatContent(chat), metadata.AnswerGroups, metadata.Language)
			if version == "v2" {
				score = evalops.RGBAnswerCorrectV2(prediction, metadata.AnswerGroups, metadata.Language)
			}
			if metadata.ExpectedRefusal {
				score = 0
				prediction := strings.ToLower(prediction)
				if strings.Contains(prediction, "信息不足") || strings.Contains(prediction, "insufficient information") {
					score = 1
				}
			}
			if err := e.evaluationRepository.UpsertMetricValue(ctx, run.TenantID, &types.EvaluationMetricValue{TenantID: run.TenantID, RunID: run.ID, CaseID: item.ID, Category: types.EvaluationMetricCategoryAnswer, MetricName: "rgb_answer_accuracy", MetricVersion: "rgb.and-or." + version, Value: &score, Unit: "ratio", SampleCount: 1, Comparator: types.EvaluationMetricHigherIsBetter}); err != nil {
				return err
			}
		}
	}
	for _, value := range values {
		if metadata.Task == "retrieval" && value.category == types.EvaluationMetricCategoryAnswer {
			continue
		}
		score := value.value
		if err := e.evaluationRepository.UpsertMetricValue(ctx, run.TenantID, &types.EvaluationMetricValue{TenantID: run.TenantID, RunID: run.ID, CaseID: item.ID, Category: value.category, MetricName: value.name, MetricVersion: evaluationMetricVersion, Value: &score, Unit: value.unit, SampleCount: 1, Comparator: value.comparator}); err != nil {
			return err
		}
	}
	return nil
}

func (e *EvaluationService) refreshEvaluationProgress(ctx context.Context, tenantID uint64, runID string) error {
	cases, err := e.evaluationRepository.ListCases(ctx, tenantID, runID)
	if err != nil {
		return err
	}
	completed, failed, skipped := 0, 0, 0
	for _, item := range cases {
		switch item.Status {
		case types.EvaluationCaseStatusSucceeded:
			completed++
		case types.EvaluationCaseStatusFailed:
			failed++
		case types.EvaluationCaseStatusSkipped, types.EvaluationCaseStatusCancelled:
			skipped++
		}
	}
	return e.evaluationRepository.UpdateRunProgress(ctx, tenantID, runID, types.EvaluationRunProgressUpdate{CompletedCases: &completed, FailedCases: &failed, SkippedCases: &skipped})
}

func (e *EvaluationService) finishCancelledRun(ctx context.Context, tenantID uint64, runID string) error {
	cases, err := e.evaluationRepository.ListCases(ctx, tenantID, runID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	for _, item := range cases {
		if !item.Status.Terminal() {
			_, _ = e.evaluationRepository.TransitionCaseStatus(ctx, tenantID, runID, item.ID, types.EvaluationCaseStatusUpdate{ExpectedStatuses: []types.EvaluationCaseStatus{types.EvaluationCaseStatusPending, types.EvaluationCaseStatusRunning}, Status: types.EvaluationCaseStatusCancelled, Classification: "cancelled", CompletedAt: &now})
		}
	}
	_ = e.refreshEvaluationProgress(ctx, tenantID, runID)
	_, err = e.evaluationRepository.TransitionRunStatus(ctx, tenantID, runID, types.EvaluationRunStatusUpdate{ExpectedStatuses: []types.EvaluationRunStatus{types.EvaluationRunStatusCancelling}, Status: types.EvaluationRunStatusCancelled, CompletedAt: &now, CancelledAt: &now})
	return err
}

func (e *EvaluationService) aggregateEvaluationRun(ctx context.Context, tenantID uint64, runID string, config types.EvaluationBenchmarkConfig) error {
	metrics, err := e.evaluationRepository.ListMetricValues(ctx, tenantID, runID, "")
	if err != nil {
		return err
	}
	groups := map[string][]float64{}
	exemplars := map[string]*types.EvaluationMetricValue{}
	for _, metric := range metrics {
		if metric.CaseID != "" && metric.Value != nil {
			groups[metric.MetricName] = append(groups[metric.MetricName], *metric.Value)
			exemplars[metric.MetricName] = metric
		}
	}
	summaryMetrics := map[string]float64{}
	for name, values := range groups {
		avg := evalMean(values)
		confidence, iterations := .95, 4000
		if config.Compare != nil {
			confidence, iterations = config.Compare.ConfidenceLevel, config.Compare.BootstrapSamples
		}
		ciLow, ciHigh := evalops.BootstrapMeanInterval(values, confidence, config.Seed+int64(len(name))*104729, iterations)
		summaryMetrics[name] = avg
		exemplar := exemplars[name]
		if err := e.evaluationRepository.UpsertMetricValue(ctx, tenantID, &types.EvaluationMetricValue{TenantID: tenantID, RunID: runID, Category: exemplar.Category, MetricName: name, MetricVersion: exemplar.MetricVersion, Value: &avg, Unit: exemplar.Unit, SampleCount: len(values), CILow: &ciLow, CIHigh: &ciHigh, Comparator: exemplar.Comparator}); err != nil {
			return err
		}
	}
	if latency := groups["total_latency_ms"]; len(latency) > 0 {
		for _, q := range []struct {
			name string
			p    float64
		}{{"p50_latency_ms", .5}, {"p95_latency_ms", .95}} {
			value := percentile(latency, q.p)
			summaryMetrics[q.name] = value
			if err := e.evaluationRepository.UpsertMetricValue(ctx, tenantID, &types.EvaluationMetricValue{TenantID: tenantID, RunID: runID, Category: types.EvaluationMetricCategoryLatency, MetricName: q.name, MetricVersion: evaluationMetricVersion, Value: &value, Unit: "ms", SampleCount: len(latency), Comparator: types.EvaluationMetricLowerIsBetter}); err != nil {
				return err
			}
		}
	}
	ledgerSummary, ledgerErr := e.modelCallQuery.Summary(ctx, tenantID, types.ModelCallFilter{RunID: runID}, types.ModelCallSummaryNone)
	if ledgerErr != nil {
		return fmt.Errorf("evaluation ledger aggregation failed: %w", ledgerErr)
	}
	if ledgerErr == nil {
		var calls, errorsCount, appHits, appMisses, unpriced, providerRequests int64
		costs := map[string]int64{}
		for _, row := range ledgerSummary {
			calls += row.Calls
			unpriced += row.UnpricedCalls
			providerRequests += row.ProviderRequests
			errorsCount += row.Errors
			appHits += row.AppCacheHits
			appMisses += row.AppCacheMisses
			if row.Currency != "" {
				costs[row.Currency] += row.EstimatedCostNanos
			}
		}
		for name, value := range map[string]float64{"model_calls": float64(calls), "model_call_errors": float64(errorsCount), "unpriced_model_calls": float64(unpriced), "provider_requests": float64(providerRequests)} {
			score := value
			summaryMetrics[name] = score
			if err := e.evaluationRepository.UpsertMetricValue(ctx, tenantID, &types.EvaluationMetricValue{TenantID: tenantID, RunID: runID, Category: types.EvaluationMetricCategoryCost, MetricName: name, MetricVersion: evaluationMetricVersion, Value: &score, Unit: "count", SampleCount: int(calls), Comparator: types.EvaluationMetricLowerIsBetter}); err != nil {
				return err
			}
		}
		if appHits+appMisses > 0 {
			score := float64(appHits) / float64(appHits+appMisses)
			summaryMetrics["embedding_cache_hit_rate"] = score
			if err := e.evaluationRepository.UpsertMetricValue(ctx, tenantID, &types.EvaluationMetricValue{TenantID: tenantID, RunID: runID, Category: types.EvaluationMetricCategoryCost, MetricName: "embedding_cache_hit_rate", MetricVersion: evaluationMetricVersion, Value: &score, Unit: "ratio", SampleCount: int(appHits + appMisses), Comparator: types.EvaluationMetricHigherIsBetter}); err != nil {
				return err
			}
		}
		for currency, nanos := range costs {
			name := "estimated_cost_nanos_" + strings.ToLower(currency)
			score := float64(nanos)
			summaryMetrics[name] = score
			if err := e.evaluationRepository.UpsertMetricValue(ctx, tenantID, &types.EvaluationMetricValue{TenantID: tenantID, RunID: runID, Category: types.EvaluationMetricCategoryCost, MetricName: name, MetricVersion: evaluationMetricVersion, Value: &score, Unit: currency + "_nanos", SampleCount: int(calls), Comparator: types.EvaluationMetricLowerIsBetter}); err != nil {
				return err
			}
		}
	}
	gateSamples := make(map[string][]float64, len(groups)+len(summaryMetrics))
	for name, values := range groups {
		gateSamples[name] = append([]float64(nil), values...)
	}
	for name, value := range summaryMetrics {
		if len(gateSamples[name]) == 0 {
			gateSamples[name] = []float64{value}
		}
	}
	gate, err := e.evaluateRunGate(ctx, tenantID, runID, config, gateSamples)
	if err != nil {
		return err
	}
	currentRun, err := e.evaluationRepository.GetRun(ctx, tenantID, runID)
	if err != nil {
		return err
	}
	applyEvaluationCompletenessGate(currentRun, &gate)
	if config.Judge != nil {
		applyEvaluationJudgeEvidenceGate(currentRun, len(groups["judge_overall"]), &gate)
	}
	snapshot := mustEvalJSON(map[string]any{"metrics": summaryMetrics, "gate": gate})
	if err := e.evaluationRepository.UpdateRunProgress(ctx, tenantID, runID, types.EvaluationRunProgressUpdate{SummarySnapshot: &snapshot}); err != nil {
		return err
	}
	_, err = e.evaluationRepository.TransitionRunStatus(ctx, tenantID, runID, types.EvaluationRunStatusUpdate{ExpectedStatuses: []types.EvaluationRunStatus{types.EvaluationRunStatusRunning}, Status: types.EvaluationRunStatusRunning, GateStatus: &gate.Status})
	return err
}

func evalMean(values []float64) float64 {
	total := 0.0
	for _, value := range values {
		total += value
	}
	return total / float64(len(values))
}
func percentile(values []float64, quantile float64) float64 {
	copied := append([]float64(nil), values...)
	sort.Float64s(copied)
	index := int(math.Ceil(quantile*float64(len(copied)))) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(copied) {
		index = len(copied) - 1
	}
	return copied[index]
}

func (e *EvaluationService) evaluateRunGate(ctx context.Context, tenantID uint64, runID string, config types.EvaluationBenchmarkConfig, candidate map[string][]float64) (types.EvaluationGateResult, error) {
	return e.evaluateRunGateAgainst(ctx, tenantID, runID, "", config, candidate)
}

func (e *EvaluationService) evaluateRunGateAgainst(
	ctx context.Context, tenantID uint64, runID, baselineOverride string,
	config types.EvaluationBenchmarkConfig, candidate map[string][]float64,
) (types.EvaluationGateResult, error) {
	run, err := e.evaluationRepository.GetRun(ctx, tenantID, runID)
	if err != nil {
		return types.EvaluationGateResult{}, err
	}
	allCandidate := candidate
	var pairing *types.EvaluationPairingEvidence
	pairedCandidate, baseline := map[string][]float64{}, map[string][]float64{}
	baselineRunID := firstNonEmpty(baselineOverride, run.BaselineRunID)
	if baselineRunID != "" {
		baselineRun, err := e.evaluationRepository.GetRun(ctx, tenantID, baselineRunID)
		if err != nil {
			return types.EvaluationGateResult{}, err
		}
		if reason := evaluationBaselineMismatch(baselineRun, run); reason != "" {
			return types.EvaluationGateResult{Status: types.EvaluationGateStatusInconclusive, BaselineRunID: baselineRunID, Reason: reason, Reasons: []string{reason}}, nil
		}
		baselineValues, err := e.evaluationRepository.ListMetricValues(ctx, tenantID, baselineRunID, "")
		if err != nil {
			return types.EvaluationGateResult{}, err
		}
		candidateValues, err := e.evaluationRepository.ListMetricValues(ctx, tenantID, runID, "")
		if err != nil {
			return types.EvaluationGateResult{}, err
		}
		if !evaluationMetricVersionsMatch(baselineValues) || !evaluationMetricVersionsMatch(candidateValues) || !evaluationMetricSchemasEqual(baselineValues, candidateValues) {
			return types.EvaluationGateResult{Status: types.EvaluationGateStatusInconclusive, BaselineRunID: baselineRunID, Reason: "metric version differs or evidence is empty"}, nil
		}
		baselineCases, err := e.evaluationRepository.ListCases(ctx, tenantID, baselineRunID)
		if err != nil {
			return types.EvaluationGateResult{}, err
		}
		candidateCases, err := e.evaluationRepository.ListCases(ctx, tenantID, runID)
		if err != nil {
			return types.EvaluationGateResult{}, err
		}
		if config.QualityProtocol == "public-quality-v2" {
			pairedCandidate, baseline, pairing = pairEvaluationQuestionSamples(candidateValues, candidateCases, baselineValues, baselineCases)
		} else {
			pairedCandidate, baseline = pairEvaluationMetricSamples(candidateValues, candidateCases, baselineValues, baselineCases)
		}
	} else if config.QualityProtocol == "public-quality-v2" {
		candidateCases, err := e.evaluationRepository.ListCases(ctx, tenantID, runID)
		if err != nil {
			return types.EvaluationGateResult{}, err
		}
		_, _, pairing = pairEvaluationQuestionSamples(nil, candidateCases, nil, nil)
	}
	policies := make([]evalops.MetricGate, 0, len(config.Thresholds))
	names := make([]string, 0, len(config.Thresholds))
	for name := range config.Thresholds {
		names = append(names, name)
	}
	sort.Strings(names)
	minimum, confidence := 20, .95
	if config.Compare != nil {
		minimum = config.Compare.MinPairedCases
		confidence = config.Compare.ConfidenceLevel
	}
	for _, name := range names {
		threshold := config.Thresholds[name]
		direction := evalops.HigherIsBetter
		if threshold.Comparator == types.EvaluationMetricLowerIsBetter {
			direction = evalops.LowerIsBetter
		}
		iterations := 4000
		if config.Compare != nil {
			iterations = config.Compare.BootstrapSamples
		}
		policies = append(policies, evalops.MetricGate{Metric: name, Direction: direction, AbsoluteMin: threshold.Min, AbsoluteMax: threshold.Max, MaxRelativeRegression: threshold.MaxRegression, MinSamples: minimum, Confidence: confidence, BootstrapSamples: iterations})
	}
	decision := evaluateEvaluationPolicies(
		policies, allCandidate, pairedCandidate, baseline, baselineRunID != "",
		run.CompletedCases, config.Seed,
	)
	result := types.EvaluationGateResult{Status: types.EvaluationGateStatus(decision.Status), BaselineRunID: baselineRunID, Rules: make([]types.EvaluationGateRuleResult, 0, len(decision.Metrics))}
	result.Pairing = pairing
	for _, metric := range decision.Metrics {
		rule := types.EvaluationGateRuleResult{Metric: metric.Metric, Status: types.EvaluationGateStatus(metric.Status), Reason: metric.Reason, CandidateMean: metric.CandidateMean, BaselineMean: metric.BaselineMean, Regression: metric.Regression, RegressionLow: metric.RegressionLow, RegressionHigh: metric.RegressionHigh, SampleCount: metric.SampleCount, Confidence: metric.Confidence}
		if pairing != nil {
			counts := pairing.Metrics[metric.Metric]
			rule.Reason += fmt.Sprintf("; sampling unit=original_question: %d paired originals / %d expanded scenarios", counts.PairedOriginals, counts.PairedExpanded)
			if baselineRunID != "" && len(counts.Excluded) > 0 {
				rule.Reason += fmt.Sprintf("; incomplete question pairs: %d (see pairing evidence)", len(counts.Excluded))
				if rule.Status != types.EvaluationGateStatusFail {
					rule.Status = types.EvaluationGateStatusInconclusive
				}
				if result.Status != types.EvaluationGateStatusFail {
					result.Status = types.EvaluationGateStatusInconclusive
				}
			}
		}
		result.Rules = append(result.Rules, rule)
		result.Reasons = append(result.Reasons, rule.Reason)
	}
	result.Metrics = append([]types.EvaluationGateRuleResult(nil), result.Rules...)
	if len(result.Reasons) > 0 {
		result.Reason = strings.Join(result.Reasons, "; ")
	}
	return result, nil
}

// evaluateEvaluationPolicies keeps absolute and regression evidence on their
// correct populations: absolute thresholds use every available candidate
// observation, while regression confidence intervals use only case-key paired
// observations. A missing/failed candidate case can no longer disappear merely
// because it was absent from the baseline intersection.
func evaluateEvaluationPolicies(
	policies []evalops.MetricGate,
	allCandidate, pairedCandidate, pairedBaseline map[string][]float64,
	hasBaseline bool,
	expectedCandidateSamples int,
	seed int64,
) evalops.GateResult {
	result := evalops.GateResult{Status: evalops.GatePass, Metrics: make([]evalops.MetricGateResult, 0, len(policies))}
	for index, policy := range policies {
		absolutePolicy := policy
		absolutePolicy.MaxAbsoluteRegression = nil
		absolutePolicy.MaxRelativeRegression = nil
		absolute := evalops.EvaluateMetricGate(absolutePolicy, allCandidate[policy.Metric], nil, seed+int64(index)*7919)
		combined := absolute
		combined.Reason = fmt.Sprintf("absolute (%d candidate): %s", absolute.SampleCount, absolute.Reason)

		hasRegression := policy.MaxAbsoluteRegression != nil || policy.MaxRelativeRegression != nil
		if hasRegression {
			regressionPolicy := policy
			regressionPolicy.AbsoluteMin = nil
			regressionPolicy.AbsoluteMax = nil
			candidateSamples, baselineSamples := pairedCandidate[policy.Metric], pairedBaseline[policy.Metric]
			if !hasBaseline {
				candidateSamples, baselineSamples = allCandidate[policy.Metric], nil
			}
			regression := evalops.EvaluateMetricGate(
				regressionPolicy, candidateSamples, baselineSamples,
				seed+int64(index)*7919+104729,
			)
			combined.BaselineMean = regression.BaselineMean
			combined.Regression = regression.Regression
			combined.RegressionLow = regression.RegressionLow
			combined.RegressionHigh = regression.RegressionHigh
			combined.SampleCount = regression.SampleCount
			combined.Confidence = regression.Confidence
			combined.Reason += fmt.Sprintf("; regression (%d paired): %s", regression.SampleCount, regression.Reason)
			combined.Status = dominantEvalGateStatus(absolute.Status, regression.Status)
		}
		expectedForMetric := 1
		if isEvaluationCaseMetric(policy.Metric) {
			expectedForMetric = expectedCandidateSamples
		}
		if expectedForMetric > 0 && len(allCandidate[policy.Metric]) < expectedForMetric {
			combined.Reason += fmt.Sprintf(
				"; metric evidence incomplete: %d observations, %d required",
				len(allCandidate[policy.Metric]), expectedForMetric,
			)
			if combined.Status != evalops.GateFail {
				combined.Status = evalops.GateInconclusive
			}
		}
		result.Metrics = append(result.Metrics, combined)
		result.Status = dominantEvalGateStatus(result.Status, combined.Status)
	}
	if len(policies) == 0 {
		result.Status = evalops.GateInconclusive
	}
	return result
}

func isEvaluationCaseMetric(name string) bool {
	switch name {
	case "precision", "recall", "ndcg3", "ndcg10", "mrr", "map", "hit_rate", "context_coverage",
		"bleu1", "bleu2", "bleu4", "rouge1", "rouge2", "rougel", "total_latency_ms",
		"answer_em", "answer_f1", "rgb_answer_accuracy", "correctness", "faithfulness", "relevance", "judge_overall":
		return true
	default:
		return false
	}
}

func dominantEvalGateStatus(first, second evalops.GateStatus) evalops.GateStatus {
	if first == evalops.GateFail || second == evalops.GateFail {
		return evalops.GateFail
	}
	if first == evalops.GateInconclusive || second == evalops.GateInconclusive {
		return evalops.GateInconclusive
	}
	return evalops.GatePass
}

func applyEvaluationCompletenessGate(run *types.EvaluationRun, gate *types.EvaluationGateResult) {
	if run == nil || gate == nil || run.TotalCases <= 0 {
		return
	}
	accounted := run.CompletedCases + run.FailedCases + run.SkippedCases
	if run.FailedCases == 0 && run.SkippedCases == 0 && accounted == run.TotalCases {
		return
	}
	ratio := float64(run.CompletedCases) / float64(run.TotalCases)
	reason := fmt.Sprintf(
		"case evidence incomplete: completed=%d failed=%d skipped=%d total=%d",
		run.CompletedCases, run.FailedCases, run.SkippedCases, run.TotalCases,
	)
	rule := types.EvaluationGateRuleResult{
		Metric: "case_completion", Status: types.EvaluationGateStatusInconclusive,
		Reason: reason, CandidateMean: ratio, SampleCount: run.TotalCases, Confidence: 1,
	}
	gate.Rules = append(gate.Rules, rule)
	gate.Metrics = append(gate.Metrics, rule)
	gate.Reasons = append(gate.Reasons, reason)
	gate.Reason = strings.Join(gate.Reasons, "; ")
	if gate.Status != types.EvaluationGateStatusFail {
		gate.Status = types.EvaluationGateStatusInconclusive
	}
}

func applyEvaluationJudgeEvidenceGate(run *types.EvaluationRun, observations int, gate *types.EvaluationGateResult) {
	if run == nil || gate == nil || observations >= run.CompletedCases {
		return
	}
	reason := fmt.Sprintf(
		"judge evidence incomplete or unstable: %d observations for %d completed cases",
		observations, run.CompletedCases,
	)
	rule := types.EvaluationGateRuleResult{
		Metric: "judge_evidence", Status: types.EvaluationGateStatusInconclusive,
		Reason: reason, CandidateMean: float64(observations), SampleCount: run.CompletedCases, Confidence: 1,
	}
	gate.Rules = append(gate.Rules, rule)
	gate.Metrics = append(gate.Metrics, rule)
	gate.Reasons = append(gate.Reasons, reason)
	gate.Reason = strings.Join(gate.Reasons, "; ")
	if gate.Status != types.EvaluationGateStatusFail {
		gate.Status = types.EvaluationGateStatusInconclusive
	}
}

func pairEvaluationMetricSamples(
	candidateValues []*types.EvaluationMetricValue,
	candidateCases []*types.EvaluationCase,
	baselineValues []*types.EvaluationMetricValue,
	baselineCases []*types.EvaluationCase,
) (map[string][]float64, map[string][]float64) {
	index := func(values []*types.EvaluationMetricValue, cases []*types.EvaluationCase) map[string]map[string]float64 {
		caseKeys := make(map[string]string, len(cases))
		for _, item := range cases {
			if item != nil {
				caseKeys[item.ID] = item.CaseKey
			}
		}
		result := map[string]map[string]float64{}
		for _, value := range values {
			if value == nil || value.CaseID == "" || value.Value == nil {
				continue
			}
			key := caseKeys[value.CaseID]
			if key == "" {
				continue
			}
			if result[value.MetricName] == nil {
				result[value.MetricName] = map[string]float64{}
			}
			result[value.MetricName][key] = *value.Value
		}
		return result
	}
	candidateIndex := index(candidateValues, candidateCases)
	baselineIndex := index(baselineValues, baselineCases)
	candidate, baseline := map[string][]float64{}, map[string][]float64{}
	for metric, candidateByCase := range candidateIndex {
		baselineByCase := baselineIndex[metric]
		keys := make([]string, 0, len(candidateByCase))
		for key := range candidateByCase {
			if _, paired := baselineByCase[key]; paired {
				keys = append(keys, key)
			}
		}
		sort.Strings(keys)
		for _, key := range keys {
			candidate[metric] = append(candidate[metric], candidateByCase[key])
			baseline[metric] = append(baseline[metric], baselineByCase[key])
		}
	}
	return candidate, baseline
}

func (e *EvaluationService) CompareRuns(ctx context.Context, request types.EvaluationCompareRequest) (*types.EvaluationCompareResult, error) {
	tenantID := types.MustTenantIDFromContext(ctx)
	if request.BaselineRunID == "" || request.CandidateRunID == "" {
		return nil, errors.New("baseline_run_id and candidate_run_id are required")
	}
	baselineRun, err := e.evaluationRepository.GetRun(ctx, tenantID, request.BaselineRunID)
	if err != nil {
		return nil, err
	}
	candidateRun, err := e.evaluationRepository.GetRun(ctx, tenantID, request.CandidateRunID)
	if err != nil {
		return nil, err
	}
	if !baselineRun.Status.Terminal() || !candidateRun.Status.Terminal() {
		return nil, errors.New("both runs must be terminal before comparison")
	}
	baseMetrics, err := e.evaluationRepository.ListMetricValues(ctx, tenantID, baselineRun.ID, "")
	if err != nil {
		return nil, err
	}
	candidateMetrics, err := e.evaluationRepository.ListMetricValues(ctx, tenantID, candidateRun.ID, "")
	if err != nil {
		return nil, err
	}
	base := map[string]*types.EvaluationMetricValue{}
	for _, metric := range baseMetrics {
		if metric.CaseID == "" {
			base[metric.MetricName] = metric
		}
	}
	var config types.EvaluationBenchmarkConfig
	if err := json.Unmarshal(candidateRun.ConfigSnapshot, &config); err != nil {
		return nil, fmt.Errorf("decode candidate benchmark config: %w", err)
	}
	candidateSamples := map[string][]float64{}
	judgeCaseObservations := 0
	for _, metric := range candidateMetrics {
		if metric.CaseID != "" && metric.Value != nil {
			candidateSamples[metric.MetricName] = append(candidateSamples[metric.MetricName], *metric.Value)
			if metric.MetricName == "judge_overall" {
				judgeCaseObservations++
			}
		}
	}
	for _, metric := range candidateMetrics {
		if metric.CaseID == "" && metric.Value != nil && len(candidateSamples[metric.MetricName]) == 0 {
			candidateSamples[metric.MetricName] = []float64{*metric.Value}
		}
	}
	gate, err := e.evaluateRunGateAgainst(ctx, tenantID, candidateRun.ID, baselineRun.ID, config, candidateSamples)
	if err != nil {
		return nil, err
	}
	applyEvaluationCompletenessGate(candidateRun, &gate)
	if config.Judge != nil {
		applyEvaluationJudgeEvidenceGate(candidateRun, judgeCaseObservations, &gate)
	}
	result := &types.EvaluationCompareResult{BaselineRunID: baselineRun.ID, CandidateRunID: candidateRun.ID, GateStatus: gate.Status}
	result.Status = gate.Status
	result.Gate = gate
	gateByMetric := make(map[string]types.EvaluationGateRuleResult, len(result.Gate.Rules))
	for _, rule := range result.Gate.Rules {
		gateByMetric[rule.Metric] = rule
	}
	for _, metric := range candidateMetrics {
		if metric.CaseID != "" {
			continue
		}
		delta := types.EvaluationMetricDelta{MetricName: metric.MetricName, MetricVersion: metric.MetricVersion, Comparator: metric.Comparator, CandidateValue: metric.Value, GateStatus: types.EvaluationGateStatusNotEvaluated}
		if previous := base[metric.MetricName]; previous != nil {
			delta.BaselineValue = previous.Value
			if previous.Value != nil && metric.Value != nil {
				value := *metric.Value - *previous.Value
				delta.Delta = &value
			}
		}
		if rule, found := gateByMetric[metric.MetricName]; found {
			delta.GateStatus = rule.Status
			delta.Reason = rule.Reason
			delta.CILow = rule.RegressionLow
			delta.CIHigh = rule.RegressionHigh
			delta.PairedCases = rule.SampleCount
		}
		result.Metrics = append(result.Metrics, delta)
	}
	baselineCases, err := e.evaluationRepository.ListCases(ctx, tenantID, baselineRun.ID)
	if err != nil {
		return nil, err
	}
	candidateCases, err := e.evaluationRepository.ListCases(ctx, tenantID, candidateRun.ID)
	if err != nil {
		return nil, err
	}
	result.WorstCases = evaluationWorstCases(baseMetrics, baselineCases, candidateMetrics, candidateCases)
	result.FingerprintDifferences = evaluationSnapshotDifferences(baselineRun, candidateRun)
	sort.Slice(result.Metrics, func(i, j int) bool { return result.Metrics[i].MetricName < result.Metrics[j].MetricName })
	return result, nil
}

func evaluationWorstCases(
	baselineMetrics []*types.EvaluationMetricValue,
	baselineCases []*types.EvaluationCase,
	candidateMetrics []*types.EvaluationMetricValue,
	candidateCases []*types.EvaluationCase,
) []types.EvaluationWorstCase {
	caseIndex := func(cases []*types.EvaluationCase) (map[string]string, map[string]*types.EvaluationCase) {
		idToKey := make(map[string]string, len(cases))
		byKey := make(map[string]*types.EvaluationCase, len(cases))
		for _, item := range cases {
			if item != nil {
				idToKey[item.ID], byKey[item.CaseKey] = item.CaseKey, item
			}
		}
		return idToKey, byKey
	}
	metricIndex := func(values []*types.EvaluationMetricValue, idToKey map[string]string) map[string]map[string]*types.EvaluationMetricValue {
		result := map[string]map[string]*types.EvaluationMetricValue{}
		for _, value := range values {
			if value == nil || value.CaseID == "" || value.Value == nil || idToKey[value.CaseID] == "" {
				continue
			}
			if result[value.MetricName] == nil {
				result[value.MetricName] = map[string]*types.EvaluationMetricValue{}
			}
			result[value.MetricName][idToKey[value.CaseID]] = value
		}
		return result
	}
	baselineIDToKey, _ := caseIndex(baselineCases)
	candidateIDToKey, candidateByKey := caseIndex(candidateCases)
	baseline := metricIndex(baselineMetrics, baselineIDToKey)
	candidate := metricIndex(candidateMetrics, candidateIDToKey)
	result := []types.EvaluationWorstCase{}
	for metricName, candidateByCase := range candidate {
		for key, current := range candidateByCase {
			previous := baseline[metricName][key]
			if previous == nil {
				continue
			}
			regression := *previous.Value - *current.Value
			if current.Comparator == types.EvaluationMetricLowerIsBetter {
				regression = *current.Value - *previous.Value
			}
			if regression <= 0 {
				continue
			}
			item := candidateByKey[key]
			result = append(result, types.EvaluationWorstCase{
				ID: item.ID, CaseKey: key, Question: item.Question, Classification: "regressed",
				MetricName: metricName, BaselineValue: *previous.Value,
				CandidateValue: *current.Value, Regression: regression,
			})
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].MetricName != result[j].MetricName {
			return result[i].MetricName < result[j].MetricName
		}
		if result[i].Regression != result[j].Regression {
			return result[i].Regression > result[j].Regression
		}
		return result[i].CaseKey < result[j].CaseKey
	})
	// Deltas with different units cannot be ranked against one another. Keep
	// bounded worst examples per metric so latency cannot hide answer failures.
	counts := map[string]int{}
	bounded := make([]types.EvaluationWorstCase, 0)
	for _, item := range result {
		if counts[item.MetricName] < 5 {
			bounded = append(bounded, item)
			counts[item.MetricName]++
		}
	}
	return bounded
}

func evaluationSnapshotDifferences(baseline, candidate *types.EvaluationRun) []types.EvaluationSnapshotDifference {
	fields := []struct {
		key             string
		baseline, value any
	}{
		{"dataset_hash", baseline.DatasetHash, candidate.DatasetHash},
		{"fixture_hash", baseline.FixtureHash, candidate.FixtureHash},
		{"config_fingerprint", baseline.ConfigFingerprint, candidate.ConfigFingerprint},
		{"code_commit", baseline.CodeCommit, candidate.CodeCommit},
		{"image_digest", baseline.ImageDigest, candidate.ImageDigest},
		{"model_snapshot", string(baseline.ModelSnapshot), string(candidate.ModelSnapshot)},
		{"price_snapshot", string(baseline.PriceSnapshot), string(candidate.PriceSnapshot)},
	}
	result := []types.EvaluationSnapshotDifference{}
	for _, field := range fields {
		if fmt.Sprint(field.baseline) != fmt.Sprint(field.value) {
			result = append(result, types.EvaluationSnapshotDifference{Key: field.key, Baseline: field.baseline, Candidate: field.value})
		}
	}
	return result
}

func (e *EvaluationService) RecoverRuns(ctx context.Context) error {
	tenants, err := e.tenantService.ListTenants(ctx)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	var joined error
	for _, tenant := range tenants {
		if tenant == nil {
			continue
		}
		// Retire expired resources before enqueueing recovery tasks. A fast
		// worker therefore observes released_at and cannot race the sweeper by
		// deleting the same old KB while preparing its replacement.
		expired, err := e.evaluationRepository.ListExpiredTemporaryResources(ctx, tenant.ID, now, 200)
		if err != nil {
			joined = errors.Join(joined, err)
			continue
		}
		scoped := context.WithValue(ctx, types.TenantIDContextKey, tenant.ID)
		scoped = context.WithValue(scoped, types.TenantInfoContextKey, tenant)
		for _, run := range expired {
			if run.TemporaryKnowledgeBaseID != "" {
				if err := e.knowledgeBaseService.DeleteKnowledgeBase(scoped, run.TemporaryKnowledgeBaseID); err == nil {
					_ = e.evaluationRepository.MarkTemporaryResourceReleased(scoped, tenant.ID, run.ID, now)
				}
			}
		}
		runs, err := e.evaluationRepository.ListRecoverableRuns(ctx, tenant.ID, now, 200)
		if err != nil {
			joined = errors.Join(joined, err)
			continue
		}
		for _, run := range runs {
			if err := e.enqueueEvaluationRun(run); err != nil {
				joined = errors.Join(joined, err)
			}
		}
	}
	return joined
}

type evaluationFixtureIndex struct {
	byID    map[string]int
	byChunk map[int]int
}

func evaluationRetrievedFixtureIDs(managed *types.ChatManage, index evaluationFixtureIndex) []string {
	source := managed.RerankResult
	if len(source) == 0 {
		source = managed.SearchResult
	}
	reverse := map[int]string{}
	for id, ordinal := range index.byID {
		reverse[ordinal] = id
	}
	seen := map[string]bool{}
	result := []string{}
	for _, item := range source {
		if item == nil {
			continue
		}
		ordinal, ok := index.byChunk[evaluationPassageID(item)]
		if !ok {
			continue
		}
		id := reverse[ordinal]
		if id != "" && !seen[id] {
			result = append(result, id)
			seen[id] = true
		}
	}
	return result
}
