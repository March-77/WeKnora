package handler

import (
	stderrors "errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// EvaluationHandler handles evaluation related HTTP requests
type EvaluationHandler struct {
	evaluationService interfaces.EvaluationService // Service for evaluation operations
	modelCallQuery    interfaces.ModelCallQueryService
	modelCallRecorder interfaces.ModelCallRecorder
}

const (
	evaluationRunRequestBodyLimit = 280 << 20
	wikiABRequestBodyLimit        = 5 << 20
)

// NewEvaluationHandler creates a new EvaluationHandler instance
func NewEvaluationHandler(
	evaluationService interfaces.EvaluationService,
	modelCallQuery interfaces.ModelCallQueryService,
	modelCallRecorder interfaces.ModelCallRecorder,
) *EvaluationHandler {
	return &EvaluationHandler{
		evaluationService: evaluationService,
		modelCallQuery:    modelCallQuery,
		modelCallRecorder: modelCallRecorder,
	}
}

// EvaluationRequest contains parameters for evaluation request
type EvaluationRequest struct {
	DatasetID       string `json:"dataset_id"`        // ID of dataset to evaluate
	KnowledgeBaseID string `json:"knowledge_base_id"` // ID of knowledge base to use
	ChatModelID     string `json:"chat_id"`           // ID of chat model to use
	RerankModelID   string `json:"rerank_id"`         // ID of rerank model to use
}

// Evaluation godoc
// @Summary      执行评估
// @Description  对知识库进行评估测试
// @Tags         评估
// @Accept       json
// @Produce      json
// @Param        request  body      EvaluationRequest  true  "评估请求参数"
// @Success      200      {object}  map[string]interface{}  "评估任务"
// @Failure      400      {object}  errors.AppError         "请求参数错误"
// @Security     Bearer
// @Security     ApiKeyAuth
// @Router       /evaluation/ [post]
func (e *EvaluationHandler) Evaluation(c *gin.Context) {
	ctx := c.Request.Context()

	logger.Info(ctx, "Start processing evaluation request")

	var request EvaluationRequest
	if err := c.ShouldBind(&request); err != nil {
		logger.Error(ctx, "Failed to parse request parameters", err)
		c.Error(errors.NewBadRequestError("Invalid request parameters").WithDetails(err.Error()))
		return
	}

	tenantID, exists := c.Get(string(types.TenantIDContextKey))
	if !exists {
		logger.Error(ctx, "Failed to get tenant ID")
		c.Error(errors.NewUnauthorizedError("Unauthorized"))
		return
	}

	logger.Infof(ctx, "Executing evaluation, tenant: %v, dataset: %s, knowledge_base: %s, chat: %s, rerank: %s",
		tenantID,
		secutils.SanitizeForLog(request.DatasetID),
		secutils.SanitizeForLog(request.KnowledgeBaseID),
		secutils.SanitizeForLog(request.ChatModelID),
		secutils.SanitizeForLog(request.RerankModelID),
	)

	task, err := e.evaluationService.Evaluation(ctx,
		request.DatasetID,
		request.KnowledgeBaseID,
		request.ChatModelID,
		request.RerankModelID,
	)
	if err != nil {
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}

	logger.Infof(ctx, "Evaluation task created successfully")
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    task,
	})
}

// GetEvaluationRequest contains parameters for getting evaluation result
type GetEvaluationRequest struct {
	TaskID string `form:"task_id" binding:"required"` // ID of evaluation task
}

// GetEvaluationResult godoc
// @Summary      获取评估结果
// @Description  根据任务ID获取评估结果
// @Tags         评估
// @Accept       json
// @Produce      json
// @Param        task_id  query     string  true  "评估任务ID"
// @Success      200      {object}  map[string]interface{}  "评估结果"
// @Failure      400      {object}  errors.AppError         "请求参数错误"
// @Security     Bearer
// @Security     ApiKeyAuth
// @Router       /evaluation/ [get]
func (e *EvaluationHandler) GetEvaluationResult(c *gin.Context) {
	ctx := c.Request.Context()

	logger.Info(ctx, "Start retrieving evaluation result")

	var request GetEvaluationRequest
	if err := c.ShouldBind(&request); err != nil {
		logger.Error(ctx, "Failed to parse request parameters", err)
		c.Error(errors.NewBadRequestError("Invalid request parameters").WithDetails(err.Error()))
		return
	}

	result, err := e.evaluationService.EvaluationResult(ctx, request.TaskID)
	if err != nil {
		logger.ErrorWithFields(ctx, err, nil)
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}

	logger.Info(ctx, "Retrieved evaluation result successfully")
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    result,
	})
}

func (e *EvaluationHandler) CreateRun(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, evaluationRunRequestBodyLimit)
	var request types.EvaluationCreateRunRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.Error(errors.NewBadRequestError("invalid evaluation bundle").WithDetails(err.Error()))
		return
	}
	run, err := e.evaluationService.CreateRun(c.Request.Context(), &request)
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"success": true, "data": run})
}

func (e *EvaluationHandler) ListRuns(c *gin.Context) {
	limit := boundedInt(c.Query("limit"), 100, 1, 200)
	offset := boundedInt(c.Query("offset"), 0, 0, 1_000_000)
	opts := types.EvaluationRunListOptions{Limit: limit, Offset: offset}
	if value := strings.TrimSpace(c.Query("status")); value != "" {
		status := types.EvaluationRunStatus(value)
		if !status.Valid() {
			c.Error(errors.NewBadRequestError("invalid run status"))
			return
		}
		opts.Statuses = []types.EvaluationRunStatus{status}
	}
	runs, err := e.evaluationService.ListRuns(c.Request.Context(), opts)
	if err != nil {
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}
	total, err := e.evaluationService.CountRuns(c.Request.Context(), opts)
	if err != nil {
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": runs, "total": total}})
}

func (e *EvaluationHandler) GetRun(c *gin.Context) {
	detail, err := e.evaluationService.GetRunDetail(c.Request.Context(), c.Param("id"))
	if err != nil {
		c.Error(evaluationReadError(err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": detail})
}

func (e *EvaluationHandler) ListCases(c *gin.Context) {
	items, err := e.evaluationService.ListCases(c.Request.Context(), c.Param("id"))
	if err != nil {
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}
	filtered := make([]*types.EvaluationCase, 0, len(items))
	status, classification, query := c.Query("status"), c.Query("classification"), strings.ToLower(strings.TrimSpace(c.Query("q")))
	for _, item := range items {
		if status != "" && string(item.Status) != status {
			continue
		}
		if classification != "" && item.Classification != classification {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(item.Question+" "+item.CaseKey), query) {
			continue
		}
		filtered = append(filtered, item)
	}
	total := len(filtered)
	offset := boundedInt(c.Query("offset"), 0, 0, total)
	limit := boundedInt(c.Query("limit"), 50, 1, 200)
	end := min(offset+limit, total)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": filtered[offset:end], "total": total}})
}

func (e *EvaluationHandler) GetCase(c *gin.Context) {
	detail, err := e.evaluationService.GetCaseDetail(c.Request.Context(), c.Param("id"), c.Param("caseId"))
	if err != nil {
		c.Error(evaluationReadError(err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": detail})
}

// Tenant-scoped misses must not be reported as server failures. The same
// response covers absent and other-tenant identities without disclosing either.
func evaluationReadError(err error) *errors.AppError {
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return errors.NewNotFoundError("evaluation resource not found")
	}
	return errors.NewInternalServerError(err.Error())
}

func (e *EvaluationHandler) CompareRuns(c *gin.Context) {
	result, err := e.evaluationService.CompareRuns(c.Request.Context(), types.EvaluationCompareRequest{BaselineRunID: c.Query("baseline_run_id"), CandidateRunID: c.Query("candidate_run_id")})
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}

func (e *EvaluationHandler) RunWikiPromptCacheExperiment(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, wikiABRequestBodyLimit)
	var request types.WikiPromptCacheExperimentRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.Error(errors.NewBadRequestError("invalid wiki prompt-cache A/B request").WithDetails(err.Error()))
		return
	}
	report, err := e.evaluationService.RunWikiPromptCacheExperiment(c.Request.Context(), &request)
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": report})
}

func (e *EvaluationHandler) CancelRun(c *gin.Context) {
	run, err := e.evaluationService.CancelRun(c.Request.Context(), c.Param("id"))
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": run})
}

func (e *EvaluationHandler) ListModelCalls(c *gin.Context) {
	filter, err := modelCallFilter(c)
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	rows, err := e.modelCallQuery.List(c.Request.Context(), types.MustTenantIDFromContext(c.Request.Context()), filter)
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	total, err := e.modelCallQuery.Count(c.Request.Context(), types.MustTenantIDFromContext(c.Request.Context()), filter)
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": rows, "total": total}})
}

func (e *EvaluationHandler) ModelCallSummary(c *gin.Context) {
	filter, err := modelCallFilter(c)
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	rows, err := e.modelCallQuery.Summary(c.Request.Context(), types.MustTenantIDFromContext(c.Request.Context()), filter, types.ModelCallSummaryNone)
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	total, failed, known, hits := int64(0), int64(0), int64(0), int64(0)
	promptTokens, completionTokens, totalTokens := int64(0), int64(0), int64(0)
	embeddingTokens := int64(0)
	costByCurrency := map[string]int64{}
	unpriced, providerRequests := int64(0), int64(0)
	p95 := int64(0)
	byModel := make([]types.ModelCallSummary, 0, len(rows))
	for _, row := range rows {
		unpriced += row.UnpricedCalls
		providerRequests += row.ProviderRequests
		total += row.Calls
		failed += row.Errors
		known += row.ProviderCacheKnown
		hits += row.ProviderCacheHits
		promptTokens += row.PromptTokens
		completionTokens += row.CompletionTokens
		totalTokens += row.TotalTokens
		embeddingTokens += row.EmbeddingTokens
		if row.Currency != "" {
			costByCurrency[row.Currency] += row.EstimatedCostNanos
		}
		if row.DurationP95MS > p95 {
			p95 = row.DurationP95MS
		}
		byModel = append(byModel, row)
	}
	var hitRate any
	if known > 0 {
		hitRate = float64(hits) / float64(known)
	}
	var costNanos any
	var estimatedCost any
	currency := ""
	if len(costByCurrency) == 1 && unpriced == 0 {
		for unit, value := range costByCurrency {
			currency, costNanos, estimatedCost = unit, value, float64(value)/1e9
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"total_calls": total, "success_calls": total - failed, "failed_calls": failed,
		"unpriced_calls": unpriced, "provider_requests": providerRequests,
		"error_rate": safeRatio(failed, total), "cache_hit_rate": hitRate, "cache_supported_calls": known,
		"prompt_tokens": promptTokens, "completion_tokens": completionTokens, "total_tokens": totalTokens,
		"embedding_tokens":     embeddingTokens,
		"estimated_cost_nanos": costNanos, "estimated_cost": estimatedCost, "currency": currency,
		"cost_by_currency_nanos": costByCurrency, "p95_latency_ms": p95, "by_model": byModel,
	}})
}

func (e *EvaluationHandler) ModelCallTimeSeries(c *gin.Context) {
	filter, err := modelCallFilter(c)
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	bucket := types.ModelCallSummaryBucket(c.DefaultQuery("bucket", string(types.ModelCallSummaryHour)))
	rows, err := e.modelCallQuery.Summary(c.Request.Context(), types.MustTenantIDFromContext(c.Request.Context()), filter, bucket)
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": rows, "points": rows, "bucket": bucket}})
}

func (e *EvaluationHandler) CreateModelPrice(c *gin.Context) {
	var price types.ModelPriceVersion
	if err := c.ShouldBindJSON(&price); err != nil {
		c.Error(errors.NewBadRequestError("invalid model price version").WithDetails(err.Error()))
		return
	}
	tenantID := types.MustTenantIDFromContext(c.Request.Context())
	if err := e.modelCallQuery.CreatePriceVersion(c.Request.Context(), tenantID, &price); err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": &price})
}

func (e *EvaluationHandler) ListModelPrices(c *gin.Context) {
	modelID := strings.TrimSpace(c.Query("model_id"))
	versions, err := e.modelCallQuery.ListPriceVersions(
		c.Request.Context(), types.MustTenantIDFromContext(c.Request.Context()), modelID,
	)
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": versions, "total": len(versions)}})
}

func (e *EvaluationHandler) ModelCallRecorderHealth(c *gin.Context) {
	if e.modelCallRecorder == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "data": gin.H{"status": "unavailable"}})
		return
	}
	stats := e.modelCallRecorder.Stats()
	status := "ok"
	if stats.DroppedQueueFull+stats.DroppedDBError > 0 || stats.LastError != "" {
		status = "degraded"
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"status": status, "stats": stats}})
}

func modelCallFilter(c *gin.Context) (types.ModelCallFilter, error) {
	outcome := strings.TrimSpace(c.Query("status"))
	if outcome == "failed" {
		outcome = "error"
	}
	cacheStatus := strings.TrimSpace(c.Query("cache_status"))
	if cacheStatus == "unknown" {
		cacheStatus = "unreported"
	}
	filter := types.ModelCallFilter{
		ModelID: c.Query("model"), Provider: c.Query("provider"), Purpose: c.Query("purpose"),
		Outcome: outcome, CacheStatus: cacheStatus, RunID: c.Query("run_id"),
		RequestID: c.Query("request_id"), Limit: boundedInt(c.Query("limit"), 50, 1, 200),
		Offset: boundedInt(c.Query("offset"), 0, 0, 1_000_000),
	}
	var err error
	if value := c.Query("start_time"); value != "" {
		filter.From, err = time.Parse(time.RFC3339, value)
		if err != nil {
			return filter, errors.NewBadRequestError("start_time must be RFC3339")
		}
	}
	if value := c.Query("end_time"); value != "" {
		filter.To, err = time.Parse(time.RFC3339, value)
		if err != nil {
			return filter, errors.NewBadRequestError("end_time must be RFC3339")
		}
	}
	return filter, nil
}

func boundedInt(value string, fallback, minimum, maximum int) int {
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	if parsed < minimum {
		return minimum
	}
	if parsed > maximum {
		return maximum
	}
	return parsed
}
func safeRatio(a, b int64) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}
