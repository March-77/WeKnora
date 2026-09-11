package types

import (
	"math"
	"strings"
	"testing"
)

func validEvaluationConfigForTest() EvaluationBenchmarkConfig {
	return EvaluationBenchmarkConfig{
		Version: EvaluationBenchmarkConfigVersion,
		Name:    "bounded",
		Dataset: EvaluationDatasetConfig{Path: "dataset.jsonl", SHA256: strings.Repeat("a", 64)},
		KnowledgeBase: EvaluationKnowledgeBaseConfig{
			Fixtures: "fixtures.jsonl",
			Chunking: EvaluationChunkingConfig{Size: 512, Overlap: 64},
		},
		Retrieval:  EvaluationRetrievalConfig{TopK: 10},
		Generation: EvaluationGenerationConfig{ModelRef: "chat", Temperature: 0},
		Metrics:    []string{"answer.rouge_l"},
	}
}

func TestEvaluationAnswerScoringVersionIsExplicit(t *testing.T) {
	c := validEvaluationConfigForTest()
	c.ApplyDefaults()
	if c.AnswerScoringVersion != "" {
		t.Fatal("legacy default silently changed")
	}
	for _, version := range []string{"", "v1", "v2"} {
		c.AnswerScoringVersion = version
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
	}
	c.AnswerScoringVersion = "future"
	if c.Validate() == nil {
		t.Fatal("unknown scorer accepted")
	}
}

func TestEvaluationQualityProtocolValidation(t *testing.T) {
	c := validEvaluationConfigForTest()
	c.QualityProtocol = "public-quality-v2"
	c.AnswerScoringVersion = "v1"
	if c.Validate() == nil {
		t.Fatal("quality protocol accepted legacy answer scores")
	}
	c.AnswerScoringVersion = "v2"
	c.Compare = &EvaluationCompareConfig{BootstrapSamples: 10000, ConfidenceLevel: .95, MinPairedCases: 24}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.QualityProtocol = "unknown"
	if c.Validate() == nil {
		t.Fatal("unknown quality protocol accepted")
	}
}

func TestEvaluationBenchmarkConfigDefaultsJudgeRepeats(t *testing.T) {
	config := validEvaluationConfigForTest()
	config.Judge = &EvaluationJudgeConfig{ModelRef: "judge", PromptVersion: "v1"}
	config.ApplyDefaults()
	if config.Judge.Repeats != 1 {
		t.Fatalf("judge repeats = %d, want 1", config.Judge.Repeats)
	}
	if err := config.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestEvaluationBenchmarkConfigRejectsUnboundedModelWork(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*EvaluationBenchmarkConfig)
	}{
		{"retrieval top k", func(c *EvaluationBenchmarkConfig) { c.Retrieval.TopK = EvaluationMaxRetrievalTopK + 1 }},
		{"generation max tokens", func(c *EvaluationBenchmarkConfig) { c.Generation.MaxTokens = EvaluationMaxGenerationTokens + 1 }},
		{"generation temperature", func(c *EvaluationBenchmarkConfig) { c.Generation.Temperature = math.Inf(1) }},
		{"judge repeats", func(c *EvaluationBenchmarkConfig) {
			c.Judge = &EvaluationJudgeConfig{ModelRef: "judge", PromptVersion: "v1", Repeats: EvaluationMaxJudgeRepeats + 1}
		}},
		{"rerank top k", func(c *EvaluationBenchmarkConfig) {
			c.Retrieval.Rerank = true
			c.Retrieval.RerankTopK = c.Retrieval.TopK + 1
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			config := validEvaluationConfigForTest()
			test.mutate(&config)
			if err := config.Validate(); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}
