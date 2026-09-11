package evalcmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/Tencent/WeKnora/client"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func validConfig(datasetHash string) string {
	return fmt.Sprintf(`version: 1
name: smoke
budget:
  maxCalls: 100
  maxInputBytes: 1048576
  maxOutputTokens: 512
dataset:
  path: dataset.jsonl
  sha256: %s
knowledgeBase:
  fixtures: fixtures.jsonl
  chunking:
    size: 512
    overlap: 64
retrieval:
  topK: 5
  keyword: true
  rerank: false
generation:
  modelRef: model-chat
  temperature: 0
metrics:
  - retrieval.mrr
  - answer.rouge_l
thresholds:
  retrieval.mrr:
    min: 0.5
    comparator: higher_is_better
`, datasetHash)
}

func TestLoadBenchmarkBundle(t *testing.T) {
	dir := t.TempDir()
	dataset := `{"case_key":"q1","question":"What is EvalOps?","expected_answer":"Evaluation operations","relevant_passage_ids":["p1"]}` + "\n"
	fixtures := `{"id":"p1","content":"EvalOps makes evaluation reproducible."}` + "\n"
	writeTestFile(t, filepath.Join(dir, "dataset.jsonl"), dataset)
	writeTestFile(t, filepath.Join(dir, "fixtures.jsonl"), fixtures)
	writeTestFile(t, filepath.Join(dir, "benchmark.yaml"), validConfig(sha256Hex([]byte(dataset))))

	bundle, err := loadBenchmarkBundle(filepath.Join(dir, "benchmark.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle.Cases) != 1 || len(bundle.Fixtures) != 1 {
		t.Fatalf("unexpected bundle size: %d cases, %d fixtures", len(bundle.Cases), len(bundle.Fixtures))
	}
	if bundle.Config.Seed != 2026 || len(bundle.ConfigFingerprint) != 64 {
		t.Fatalf("defaults/fingerprint missing: %#v", bundle)
	}
}

func TestAnswerScoringVersionRoundTrip(t *testing.T) {
	dir := t.TempDir()
	dataset := `{"case_key":"q1","question":"q","expected_answer":"10","relevant_passage_ids":["p1"]}` + "\n"
	writeTestFile(t, filepath.Join(dir, "dataset.jsonl"), dataset)
	writeTestFile(t, filepath.Join(dir, "fixtures.jsonl"), `{"id":"p1","content":"10"}`+"\n")
	path := filepath.Join(dir, "benchmark.yaml")
	writeTestFile(t, path, validConfig(sha256Hex([]byte(dataset)))+"\nanswerScoringVersion: v2\n")
	bundle, err := loadBenchmarkBundle(path)
	if err != nil {
		t.Fatal(err)
	}
	if bundle.Config.AnswerScoringVersion != "v2" {
		t.Fatal("scoring version lost")
	}
	writeTestFile(t, path, validConfig(sha256Hex([]byte(dataset)))+"\nanswerScoringVersion: v9\n")
	if _, err := loadBenchmarkBundle(path); err == nil {
		t.Fatal("unknown scoring version accepted")
	}
}

func TestQualityProtocolBundleRoundTrip(t *testing.T) {
	dir := t.TempDir()
	dataset := `{"case_key":"q","question":"q","relevant_passage_ids":["p"]}` + "\n"
	writeTestFile(t, filepath.Join(dir, "dataset.jsonl"), dataset)
	writeTestFile(t, filepath.Join(dir, "fixtures.jsonl"), `{"id":"p","content":"evidence"}`+"\n")
	path := filepath.Join(dir, "benchmark.yaml")
	config := validConfig(sha256Hex([]byte(dataset))) + "\nqualityProtocol: public-quality-v2\nanswerScoringVersion: v2\ncompare:\n  minPairedCases: 24\n"
	writeTestFile(t, path, config)
	bundle, err := loadBenchmarkBundle(path)
	if err != nil {
		t.Fatal(err)
	}
	if bundle.Config.QualityProtocol != "public-quality-v2" {
		t.Fatal("quality protocol lost in bundle")
	}
	writeTestFile(t, path, strings.Replace(config, "answerScoringVersion: v2", "answerScoringVersion: v1", 1))
	if _, err := loadBenchmarkBundle(path); err == nil {
		t.Fatal("legacy score version accepted under new protocol")
	}
}

func TestApplyConfigDefaultsNormalizesJudgeRepeats(t *testing.T) {
	config := validConfigForValidationTest()
	config.Judge = &sdk.EvaluationJudgeConfig{ModelRef: "judge", PromptVersion: "v1"}
	applyConfigDefaults(&config)
	if config.Judge.Repeats != 1 {
		t.Fatalf("judge repeats = %d, want 1", config.Judge.Repeats)
	}
	if err := validateConfig(config); err != nil {
		t.Fatal(err)
	}
}

func TestValidateConfigRejectsUnboundedModelWork(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*sdk.EvaluationBenchmarkConfig)
	}{
		{"retrieval top k", func(c *sdk.EvaluationBenchmarkConfig) { c.Retrieval.TopK = maxRetrievalTopK + 1 }},
		{"generation max tokens", func(c *sdk.EvaluationBenchmarkConfig) { c.Generation.MaxTokens = maxGenerationTokens + 1 }},
		{"judge repeats", func(c *sdk.EvaluationBenchmarkConfig) {
			c.Judge = &sdk.EvaluationJudgeConfig{ModelRef: "judge", PromptVersion: "v1", Repeats: maxJudgeRepeats + 1}
		}},
		{"rerank top k", func(c *sdk.EvaluationBenchmarkConfig) {
			c.Retrieval.Rerank = true
			c.Retrieval.RerankTopK = c.Retrieval.TopK + 1
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			config := validConfigForValidationTest()
			test.mutate(&config)
			if err := validateConfig(config); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func validConfigForValidationTest() sdk.EvaluationBenchmarkConfig {
	return sdk.EvaluationBenchmarkConfig{
		Budget:  &sdk.EvaluationBudget{MaxCalls: 100, MaxInputBytes: 1048576, MaxOutputTokens: 512},
		Version: sdk.EvaluationBenchmarkConfigVersion,
		Name:    "bounded",
		Dataset: sdk.EvaluationDatasetConfig{Path: "dataset.jsonl", SHA256: strings.Repeat("a", 64), Format: "jsonl"},
		KnowledgeBase: sdk.EvaluationKnowledgeBaseConfig{
			Fixtures: "fixtures.jsonl",
			Chunking: sdk.EvaluationChunkingConfig{Size: 512, Overlap: 64},
		},
		Retrieval:  sdk.EvaluationRetrievalConfig{TopK: 10},
		Generation: sdk.EvaluationGenerationConfig{ModelRef: "chat", Temperature: 0},
		Metrics:    []string{"answer.rouge_l"},
	}
}

func TestCommittedSmokeBundlesAreValid(t *testing.T) {
	for _, name := range []string{"benchmark.yaml", "benchmark.degraded.yaml"} {
		bundle, err := loadBenchmarkBundle(filepath.Join("..", "..", "..", "benchmarks", "evalops-smoke", name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(bundle.Cases) != 3 || len(bundle.Fixtures) != 3 {
			t.Fatalf("%s: got %d cases and %d fixtures", name, len(bundle.Cases), len(bundle.Fixtures))
		}
	}
}

func TestLoadBenchmarkBundleRejectsHashMismatchBeforeNetwork(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "dataset.jsonl"), `{"case_key":"q1","question":"q"}`+"\n")
	writeTestFile(t, filepath.Join(dir, "fixtures.jsonl"), `{"id":"p1","content":"c"}`+"\n")
	writeTestFile(t, filepath.Join(dir, "benchmark.yaml"), validConfig(strings.Repeat("0", 64)))

	_, err := loadBenchmarkBundle(filepath.Join(dir, "benchmark.yaml"))
	if err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("error = %v, want hash mismatch", err)
	}
}

func TestResolveBundlePathRejectsTraversalAndAbsolute(t *testing.T) {
	for _, path := range []string{"", "../dataset.jsonl", "/tmp/dataset.jsonl", `\tmp\dataset.jsonl`, `..\dataset.jsonl`, `C:\data\dataset.jsonl`, `C:dataset.jsonl`, `\\server\share\dataset.jsonl`, "dataset.jsonl:stream"} {
		if _, err := resolveBundlePath(t.TempDir(), path); err == nil {
			t.Fatalf("path %q was accepted", path)
		}
	}
}

func TestResolveBundlePathAcceptsPortableNestedPaths(t *testing.T) {
	dir := t.TempDir()
	for _, path := range []string{"data/dataset.jsonl", `data\dataset.jsonl`} {
		got, err := resolveBundlePath(dir, path)
		if err != nil || got != filepath.Join(dir, "data", "dataset.jsonl") {
			t.Fatalf("path %q: got %q, error %v", path, got, err)
		}
	}
}

func TestDecodeDatasetRejectsDuplicateKeys(t *testing.T) {
	data := []byte("{\"case_key\":\"same\",\"question\":\"a\"}\n{\"case_key\":\"same\",\"question\":\"b\"}\n")
	_, err := decodeDatasetJSONL(data)
	if err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("error = %v, want duplicate", err)
	}
}

func TestValidateReferencesRejectsUnknownFixture(t *testing.T) {
	_, err := loadUnknownReferenceFixture(t)
	if err == nil || !strings.Contains(err.Error(), "unknown fixture") {
		t.Fatalf("error = %v, want unknown fixture", err)
	}
}

func loadUnknownReferenceFixture(t *testing.T) (*BenchmarkBundle, error) {
	t.Helper()
	dir := t.TempDir()
	dataset := `{"case_key":"q1","question":"q","relevant_passage_ids":["missing"]}` + "\n"
	writeTestFile(t, filepath.Join(dir, "dataset.jsonl"), dataset)
	writeTestFile(t, filepath.Join(dir, "fixtures.jsonl"), `{"id":"present","content":"c"}`+"\n")
	writeTestFile(t, filepath.Join(dir, "benchmark.yaml"), validConfig(sha256Hex([]byte(dataset))))
	return loadBenchmarkBundle(filepath.Join(dir, "benchmark.yaml"))
}
