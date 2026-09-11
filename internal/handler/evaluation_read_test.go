package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type evaluationReadProbe struct {
	interfaces.EvaluationService
	err error
}

func (p evaluationReadProbe) GetRunDetail(context.Context, string) (*types.EvaluationRunDetail, error) {
	return nil, p.err
}
func (p evaluationReadProbe) GetCaseDetail(context.Context, string, string) (*types.EvaluationCaseDetail, error) {
	return nil, p.err
}

func TestEvaluationScopedReadMissingIsNotFound(t *testing.T) {
	for _, item := range []struct {
		name   string
		err    error
		status int
	}{
		{"missing", gorm.ErrRecordNotFound, http.StatusNotFound},
		{"wrapped", fmt.Errorf("scoped lookup: %w", gorm.ErrRecordNotFound), http.StatusNotFound},
		{"database", fmt.Errorf("database unavailable"), http.StatusInternalServerError},
	} {
		for _, kind := range []string{"run", "case"} {
			t.Run(item.name+"/"+kind, func(t *testing.T) {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
				h := NewEvaluationHandler(evaluationReadProbe{err: item.err}, nil, nil)
				if kind == "run" {
					h.GetRun(c)
				} else {
					h.GetCase(c)
				}
				require.Len(t, c.Errors, 1)
				err, ok := c.Errors.Last().Err.(*apperrors.AppError)
				require.True(t, ok)
				require.Equal(t, item.status, err.HTTPCode)
				if item.status == http.StatusNotFound {
					require.Equal(t, "evaluation resource not found", err.Message)
				}
			})
		}
	}
}
