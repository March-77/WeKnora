package chat

import (
	"context"
	"net/http/httptrace"
	"os"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/google/uuid"
)

// Opt-in transport evidence for the isolated recovery experiment. A successful
// WroteRequest proves bytes left the HTTP transport, not provider acceptance or
// billing. It deliberately records no URL, headers, body or credentials.
func withEvaluationRequestTrace(ctx context.Context, model string) context.Context {
	scope := modelcall.EvalScopeFromContext(ctx)
	if os.Getenv("WEKNORA_EVALOPS_REQUEST_TRACE") != "true" || scope.RunID == "" || scope.CaseID == "" {
		return ctx
	}
	id := uuid.NewString()
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			logger.Infof(ctx, "[EvalOps Transport] event=wrote_request run_id=%s case_id=%s request_id=%s model=%s successful=%t at=%s",
				scope.RunID, scope.CaseID, id, model, info.Err == nil, time.Now().UTC().Format(time.RFC3339Nano))
		},
		GotFirstResponseByte: func() {
			logger.Infof(ctx, "[EvalOps Transport] event=first_response_byte run_id=%s case_id=%s request_id=%s model=%s at=%s",
				scope.RunID, scope.CaseID, id, model, time.Now().UTC().Format(time.RFC3339Nano))
		},
	})
}
