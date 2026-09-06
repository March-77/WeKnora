package embedding

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/stretchr/testify/require"
)

func TestCloudEmbeddingResponseContract(t *testing.T) {
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	for _, invalid := range []bool{false, true} {
		t.Run(map[bool]string{false: "reported1024", true: "rejectDimension"}[invalid], func(t *testing.T) {
			dimensions := 1024
			if invalid {
				dimensions = 1023
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"model": "BAAI/bge-m3", "usage": map[string]int{"prompt_tokens": 37}, "data": []any{map[string]any{"embedding": make([]float32, dimensions), "index": 0}}})
			}))
			defer server.Close()
			e, err := NewOpenAIEmbedder("test-key", server.URL, "BAAI/bge-m3", 8192, 1024, "embedding", nil)
			require.NoError(t, err)
			ctx, observation := modelcall.WithCacheObservation(context.Background())
			vectors, err := e.BatchEmbed(ctx, []string{"evidence"})
			require.Equal(t, int64(37), observation.EmbeddingReportedTokens.Load())
			if invalid {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.Len(t, vectors[0], 1024)
			}
		})
	}
}

type failingCloudTransport struct{ calls int }

func (f *failingCloudTransport) RoundTrip(*http.Request) (*http.Response, error) {
	f.calls++
	return nil, errors.New("controlled network failure")
}

func TestEvaluationEmbeddingDoesNotRetryUnderReservation(t *testing.T) {
	transport := &failingCloudTransport{}
	e := &OpenAIEmbedder{baseURL: "https://api.siliconflow.cn/v1", httpClient: &http.Client{Transport: transport}, maxRetries: 3}
	ctx := modelcall.WithEvalScope(context.Background(), "run", "case")
	_, err := e.doRequestWithRetry(ctx, []byte(`{}`))
	require.Error(t, err)
	require.Equal(t, 1, transport.calls)
}
