package chat

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/stretchr/testify/require"
)

func TestEvaluationRequestTraceRequiresOptInAndCaseScope(t *testing.T) {
	ctx := modelcall.WithEvalScope(context.Background(), "run", "case")
	t.Setenv("WEKNORA_EVALOPS_REQUEST_TRACE", "false")
	require.Same(t, ctx, withEvaluationRequestTrace(ctx, "model"))
	t.Setenv("WEKNORA_EVALOPS_REQUEST_TRACE", "true")
	require.Nil(t, httptrace.ContextClientTrace(withEvaluationRequestTrace(context.Background(), "model")))
	require.NotNil(t, httptrace.ContextClientTrace(withEvaluationRequestTrace(ctx, "model")))
}

func TestEvaluationRequestTraceDistinguishesSentFromResponse(t *testing.T) {
	t.Setenv("WEKNORA_EVALOPS_REQUEST_TRACE", "true")
	release := make(chan struct{})
	entered := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	wrote, first := make(chan struct{}, 1), make(chan struct{}, 1)
	ctx := httptrace.WithClientTrace(modelcall.WithEvalScope(context.Background(), "run", "case"), &httptrace.ClientTrace{
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				wrote <- struct{}{}
			}
		},
		GotFirstResponseByte: func() { first <- struct{}{} },
	})
	request, err := http.NewRequestWithContext(withEvaluationRequestTrace(ctx, "test-only"), "GET", server.URL, nil)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() {
		response, err := server.Client().Do(request)
		if err == nil {
			_, err = io.Copy(io.Discard, response.Body)
			response.Body.Close()
		}
		done <- err
	}()
	<-entered
	<-wrote
	select {
	case <-first:
		t.Error("response observed before test server released it")
	default:
	}
	close(release)
	require.NoError(t, <-done)
	<-first
}
