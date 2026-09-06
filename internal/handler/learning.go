package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service/learning"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
)

const maxLearningJSONBytes = 64 << 10

// LearningHandler exposes only the authenticated caller's Learning Graph.
// Tenant and subject identifiers never appear in request DTOs or path params.
type LearningHandler struct {
	service   interfaces.LearningService
	kbService interfaces.KnowledgeBaseService
	wiki      interfaces.WikiPageService
}

func NewLearningHandler(
	service interfaces.LearningService,
	kbService interfaces.KnowledgeBaseService,
	wiki interfaces.WikiPageService,
) *LearningHandler {
	return &LearningHandler{service: service, kbService: kbService, wiki: wiki}
}

func (h *LearningHandler) validateLearningKB(c *gin.Context) (string, bool) {
	kbID := strings.TrimSpace(secutils.SanitizeForLog(c.Param("kb_id")))
	if kbID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "knowledge base ID is required"})
		return "", false
	}
	kb, err := h.kbService.GetKnowledgeBaseByID(c.Request.Context(), kbID)
	if err != nil || kb == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "knowledge base not found"})
		return "", false
	}
	if !kb.IsWikiEnabled() {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Learning Graph requires a Wiki-enabled knowledge base"})
		return "", false
	}
	return kbID, true
}

type learningProfileResponse struct {
	KnowledgeBaseID  string                     `json:"knowledge_base_id"`
	AlgorithmVersion string                     `json:"algorithm_version"`
	States           []*types.LearningNodeState `json:"states"`
	Summary          learningProfileSummary     `json:"summary"`
	UpdatedAt        time.Time                  `json:"updated_at"`
}

type learningProfileSummary struct {
	Unknown           int     `json:"unknown"`
	Learning          int     `json:"learning"`
	Mastered          int     `json:"mastered"`
	BlindSpot         int     `json:"blind_spot"`
	Total             int     `json:"total"`
	Mapped            int     `json:"mapped"`
	Unmapped          int     `json:"unmapped_evidence"`
	AverageMastery    float64 `json:"average_mastery"`
	AverageConfidence float64 `json:"average_confidence"`
}

func profileResponse(kbID string, view *types.LearningProfileView) learningProfileResponse {
	response := learningProfileResponse{KnowledgeBaseID: kbID, States: []*types.LearningNodeState{}}
	if view == nil {
		return response
	}
	if view.States != nil {
		response.States = view.States
	}
	response.Summary = learningProfileSummary{
		Unknown:           view.Summary.UnknownCount,
		Learning:          view.Summary.LearningCount,
		Mastered:          view.Summary.MasteredCount,
		BlindSpot:         view.Summary.BlindSpotCount,
		Total:             view.Summary.TotalNodes,
		Mapped:            view.Summary.MappedNodes,
		Unmapped:          view.Summary.UnmappedEvidence,
		AverageMastery:    view.Summary.AverageMastery,
		AverageConfidence: view.Summary.AverageConfidence,
	}
	if view.Profile != nil {
		response.AlgorithmVersion = view.Profile.AlgorithmVersion
		response.UpdatedAt = view.Profile.UpdatedAt
	}
	if response.AlgorithmVersion == "" {
		response.AlgorithmVersion = learning.AlgorithmVersion
	}
	return response
}

// GetProfile returns all live Wiki nodes. Nodes without evidence are explicit
// unknown states rather than absent rows, which makes a new-user graph honest.
func (h *LearningHandler) GetProfile(c *gin.Context) {
	kbID, ok := h.validateLearningKB(c)
	if !ok {
		return
	}
	view, err := h.service.GetProfile(c.Request.Context(), kbID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, profileResponse(kbID, view))
}

func (h *LearningHandler) ListEvidence(c *gin.Context) {
	kbID, ok := h.validateLearningKB(c)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	list, err := h.service.ListEvidence(
		c.Request.Context(), kbID, strings.TrimSpace(c.Query("node_slug")), limit, offset,
	)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data": list.Data, "total": list.Total, "limit": list.Limit, "offset": list.Offset,
	})
}

func (h *LearningHandler) RecordEvidence(c *gin.Context) {
	kbID, ok := h.validateLearningKB(c)
	if !ok {
		return
	}
	var input types.LearningEvidenceInput
	if err := decodeLearningJSON(c, &input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid evidence payload"})
		return
	}
	result, err := h.service.RecordEvidence(c.Request.Context(), kbID, input)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, result)
}

func (h *LearningHandler) DeleteEvidence(c *gin.Context) {
	kbID, ok := h.validateLearningKB(c)
	if !ok {
		return
	}
	state, err := h.service.DeleteEvidence(c.Request.Context(), kbID, strings.TrimSpace(c.Param("id")))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "state": state})
}

func (h *LearningHandler) Sync(c *gin.Context) {
	kbID, ok := h.validateLearningKB(c)
	if !ok {
		return
	}
	result, err := h.service.SyncFromMemory(c.Request.Context(), kbID)
	if err != nil {
		h.fail(c, err)
		return
	}
	view, err := h.service.GetProfile(c.Request.Context(), kbID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"imported":   result.Imported,
		"skipped":    result.Skipped,
		"unmapped":   result.Unmapped,
		"recomputed": result.Recomputed,
		"profile":    profileResponse(kbID, view),
	})
}

func (h *LearningHandler) Recompute(c *gin.Context) {
	kbID, ok := h.validateLearningKB(c)
	if !ok {
		return
	}
	view, err := h.service.Recompute(c.Request.Context(), kbID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, profileResponse(kbID, view))
}

func (h *LearningHandler) Recommendations(c *gin.Context) {
	kbID, ok := h.validateLearningKB(c)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "5"))
	items, err := h.service.Recommendations(c.Request.Context(), kbID, limit)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": items})
}

type learningFeedbackRequest struct {
	Action string `json:"action" binding:"required"`
}

func (h *LearningHandler) Feedback(c *gin.Context) {
	kbID, ok := h.validateLearningKB(c)
	if !ok {
		return
	}
	var request learningFeedbackRequest
	if err := decodeLearningJSON(c, &request); err != nil || strings.TrimSpace(request.Action) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "action is required"})
		return
	}
	result, err := h.service.Feedback(
		c.Request.Context(), kbID, strings.TrimSpace(c.Param("id")), request.Action,
	)
	if err != nil {
		h.fail(c, err)
		return
	}
	view, err := h.service.GetProfile(c.Request.Context(), kbID)
	if err != nil {
		h.fail(c, err)
		return
	}
	var state *types.LearningNodeState
	for _, candidate := range view.States {
		if result.Recommendation != nil && candidate.NodeSlug == result.Recommendation.NodeSlug {
			state = candidate
			break
		}
	}
	recommendations, err := h.service.Recommendations(c.Request.Context(), kbID, 5)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"recommendation":  result.Recommendation,
		"state":           state,
		"recommendations": recommendations,
		"state_revision":  result.StateRevision,
	})
}

type learningStartSessionRequest struct {
	NodeSlug string `json:"node_slug" binding:"required"`
}

func (h *LearningHandler) StartSession(c *gin.Context) {
	kbID, ok := h.validateLearningKB(c)
	if !ok {
		return
	}
	var request learningStartSessionRequest
	if err := decodeLearningJSON(c, &request); err != nil || strings.TrimSpace(request.NodeSlug) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "node_slug is required"})
		return
	}
	session, err := h.service.StartSession(c.Request.Context(), kbID, request.NodeSlug)
	if err != nil {
		h.fail(c, err)
		return
	}
	response := h.sessionResponse(c, kbID, session)
	c.JSON(http.StatusCreated, gin.H{"data": response})
}

type learningCompleteSessionRequest struct {
	Explanation string          `json:"explanation"`
	Answers     map[string]*int `json:"answers,omitempty"`
}

func (h *LearningHandler) CompleteSession(c *gin.Context) {
	kbID, ok := h.validateLearningKB(c)
	if !ok {
		return
	}
	var request learningCompleteSessionRequest
	if err := decodeLearningJSON(c, &request); err != nil || (strings.TrimSpace(request.Explanation) == "" && len(request.Answers) == 0) || (request.Explanation != "" && len(request.Answers) != 0) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "provide explanation or answers"})
		return
	}
	if len(request.Answers) > 0 {
		data, _ := json.Marshal(request.Answers)
		request.Explanation = string(data)
	}
	result, err := h.service.CompleteSession(
		c.Request.Context(), kbID, strings.TrimSpace(c.Param("id")), request.Explanation,
	)
	if err != nil {
		h.fail(c, err)
		return
	}
	var rubric learning.RubricResult
	if result.Session != nil && len(result.Session.Rubric) > 0 {
		_ = json.Unmarshal(result.Session.Rubric, &rubric)
	}
	recommendations, err := h.service.Recommendations(c.Request.Context(), kbID, 5)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"session":         h.sessionResponse(c, kbID, result.Session),
		"state":           result.State,
		"evidence":        result.Evidence,
		"rubric":          rubric,
		"recommendations": recommendations,
	}})
}

// decodeLearningJSON deliberately rejects unknown fields. In particular,
// tenant_id, subject_id, scoring weights, mapping scores and generations can
// never be smuggled into a caller-scoped write DTO and silently mistaken for
// accepted API surface.
func decodeLearningJSON(c *gin.Context, destination interface{}) error {
	if c == nil || c.Request == nil || c.Request.Body == nil {
		return errors.New("missing request body")
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxLearningJSONBytes)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	var trailing interface{}
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("multiple JSON values are not allowed")
		}
		return err
	}
	return nil
}

func (h *LearningHandler) sessionResponse(c *gin.Context, kbID string, session *types.LearningSession) gin.H {
	if session == nil {
		return gin.H{}
	}
	title := session.NodeSlug
	sourceRefs := []string{}
	if page, err := h.wiki.GetPageBySlug(c.Request.Context(), kbID, session.NodeSlug); err == nil && page != nil {
		title = page.Title
		sourceRefs = append(sourceRefs, page.SourceRefs...)
	}
	return gin.H{
		"id":               session.ID,
		"node_slug":        session.NodeSlug,
		"node_title":       title,
		"material_excerpt": session.SourceMaterial,
		"source_refs":      sourceRefs,
		"quiz":             learning.PublicQuiz(session),
		"key_points":       []string(session.KeyPoints),
		"prompt":           fmt.Sprintf("请用自己的话解释“%s”，并覆盖下列关键要点。系统只按版本化要点 rubric 计算覆盖率。", title),
		"status":           session.Status,
		"created_at":       session.CreatedAt,
		"completed_at":     session.CompletedAt,
	}
}

func (h *LearningHandler) Export(c *gin.Context) {
	kbID, ok := h.validateLearningKB(c)
	if !ok {
		return
	}
	export, err := h.service.Export(c.Request.Context(), kbID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=learning-graph-%s.json", kbID))
	c.JSON(http.StatusOK, export)
}

func (h *LearningHandler) Clear(c *gin.Context) {
	kbID, ok := h.validateLearningKB(c)
	if !ok {
		return
	}
	result, err := h.service.Clear(c.Request.Context(), kbID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "removed": result})
}

func (h *LearningHandler) fail(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	message := "Learning Graph request failed"
	switch {
	case errors.Is(err, interfaces.ErrInvalidLearningScope):
		status, message = http.StatusUnauthorized, "authenticated learning scope is required"
	case errors.Is(err, learning.ErrInvalidEvidence),
		errors.Is(err, learning.ErrUnsupportedEvidence),
		errors.Is(err, learning.ErrInvalidFeedback):
		status, message = http.StatusBadRequest, err.Error()
	case errors.Is(err, learning.ErrLearningObjectNotFound), errors.Is(err, repository.ErrWikiPageNotFound):
		status, message = http.StatusNotFound, "learning object not found"
	case errors.Is(err, interfaces.ErrLearningEvidenceTombstoned),
		errors.Is(err, interfaces.ErrLearningGenerationStale),
		errors.Is(err, learning.ErrSessionAlreadyClosed):
		status, message = http.StatusConflict, err.Error()
	}
	c.JSON(status, gin.H{"error": message})
}
