package handler

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestLearningDeletedWikiReturnsNotFound(t *testing.T) {
	response := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(response)
	(&LearningHandler{}).fail(ctx, fmt.Errorf("load source page: %w", repository.ErrWikiPageNotFound))
	require.Equal(t, http.StatusNotFound, response.Code)
	require.NotContains(t, response.Body.String(), "load source")
}

func learningJSONContext(t *testing.T, body string) *gin.Context {
	t.Helper()
	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Request = httptest.NewRequest("POST", "/learning", strings.NewReader(body))
	context.Request.Header.Set("Content-Type", "application/json")
	return context
}

func TestLearningJSONRejectsCallerControlledScopeAndScoreFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, forbidden := range []string{
		"tenant_id", "subject_id", "user_id", "weight", "direction",
		"mapping_score", "mapping_method", "profile_generation",
	} {
		t.Run(forbidden, func(t *testing.T) {
			body := `{"evidence_type":"document_view","node_slug":"concept/vector","` + forbidden + `":1}`
			var input types.LearningEvidenceInput
			err := decodeLearningJSON(learningJSONContext(t, body), &input)
			require.Error(t, err)
			require.Contains(t, err.Error(), "unknown field")
		})
	}
}

func TestLearningJSONAcceptsOnlyOneBoundedValue(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var input types.LearningEvidenceInput
	require.NoError(t, decodeLearningJSON(
		learningJSONContext(t, `{"evidence_type":"document_view","node_slug":"concept/vector"}`), &input,
	))
	require.Equal(t, types.LearningEvidenceTypeDocumentView, input.EvidenceType)

	var trailing types.LearningEvidenceInput
	require.Error(t, decodeLearningJSON(
		learningJSONContext(t, `{"evidence_type":"document_view"} {"evidence_type":"document_view"}`), &trailing,
	))

	var oversized types.LearningEvidenceInput
	largeBody := `{"evidence_type":"document_view","details":"` + strings.Repeat("x", maxLearningJSONBytes) + `"}`
	require.Error(t, decodeLearningJSON(learningJSONContext(t, largeBody), &oversized))
}
