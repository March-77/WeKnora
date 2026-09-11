package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRunWikiPromptCacheExperimentContract(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/api/v1/evaluation/experiments/wiki-prompt-cache" {
			t.Fatalf("request=%s %s", request.Method, request.URL.Path)
		}
		var body WikiPromptCacheExperimentRequest
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.ModelID != "model-a" || len(body.Cases) != 2 {
			t.Fatalf("body=%+v", body)
		}
		writer.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(writer).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"model_id": "model-a", "input_fingerprint": "digest", "repetitions": 2,
				"case_count": 2, "total_calls": 8, "measurements": []any{map[string]any{"generated_answer": "retained stream output", "finish_reason": "stop"}}, "variants": []any{},
				"conclusion": "inconclusive: provider did not report cache accounting for both variants",
			},
		})
	}))
	defer server.Close()

	api := NewClient(server.URL, WithAPIKey("test"))
	report, err := api.RunWikiPromptCacheExperiment(context.Background(), &WikiPromptCacheExperimentRequest{
		ModelID: "model-a", SystemRules: "rules", SharedContext: "shared", Repetitions: 2,
		Cases: []WikiPromptCacheExperimentCase{
			{CaseKey: "a", LegacyRenderedPrompt: "legacy-a", PageLocal: "page-a"},
			{CaseKey: "b", LegacyRenderedPrompt: "legacy-b", PageLocal: "page-b"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.ModelID != "model-a" || report.InputFingerprint != "digest" || report.TotalCalls != 8 {
		t.Fatalf("report=%+v", report)
	}
	if len(report.Measurements) != 1 || report.Measurements[0].GeneratedAnswer != "retained stream output" || report.Measurements[0].FinishReason != "stop" {
		t.Fatal("client discarded stream answer evidence")
	}
}
