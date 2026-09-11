package evalcmd

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	sdk "github.com/Tencent/WeKnora/client"
	"gopkg.in/yaml.v3"
)

const (
	maxConfigBytes      = 1 << 20
	maxDatasetBytes     = 32 << 20
	maxFixtureBytes     = 256 << 20
	maxDatasetCases     = 10_000
	maxJSONLRecordBytes = 1 << 20
	maxChunkSize        = 1 << 20
	maxRetrievalTopK    = 1_000
	maxGenerationTokens = 32_768
	maxJudgeRepeats     = 10
)

// BenchmarkBundle is the verified, self-contained representation of a local
// benchmark. Paths never leave the CLI; only decoded records and hashes are
// sent to the server.
type BenchmarkBundle struct {
	Config            sdk.EvaluationBenchmarkConfig
	Cases             []sdk.EvaluationInputCase
	Fixtures          []sdk.EvaluationFixture
	DatasetHash       string
	FixtureHash       string
	ConfigFingerprint string
	ConfigPath        string
}

func loadBenchmarkBundle(configPath string) (*BenchmarkBundle, error) {
	absConfig, err := filepath.Abs(configPath)
	if err != nil {
		return nil, fmt.Errorf("resolve benchmark config: %w", err)
	}
	configBytes, err := readRegularFile(absConfig, maxConfigBytes)
	if err != nil {
		return nil, fmt.Errorf("read benchmark config: %w", err)
	}
	var config sdk.EvaluationBenchmarkConfig
	decoder := yaml.NewDecoder(bytes.NewReader(configBytes))
	decoder.KnownFields(true)
	if err := decoder.Decode(&config); err != nil {
		return nil, fmt.Errorf("decode benchmark config: %w", err)
	}
	applyConfigDefaults(&config)
	if err := validateConfig(config); err != nil {
		return nil, err
	}

	baseDir := filepath.Dir(absConfig)
	datasetPath, err := resolveBundlePath(baseDir, config.Dataset.Path)
	if err != nil {
		return nil, fmt.Errorf("dataset.path: %w", err)
	}
	datasetBytes, err := readRegularFile(datasetPath, maxDatasetBytes)
	if err != nil {
		return nil, fmt.Errorf("read dataset: %w", err)
	}
	datasetHash := sha256Hex(datasetBytes)
	if !hashMatches(config.Dataset.SHA256, datasetHash) {
		return nil, fmt.Errorf("dataset sha256 mismatch: config=%s actual=%s", config.Dataset.SHA256, datasetHash)
	}
	cases, err := decodeDatasetJSONL(datasetBytes)
	if err != nil {
		return nil, err
	}

	fixturePath, err := resolveBundlePath(baseDir, config.KnowledgeBase.Fixtures)
	if err != nil {
		return nil, fmt.Errorf("knowledgeBase.fixtures: %w", err)
	}
	fixtures, fixtureHash, err := loadFixtures(fixturePath)
	if err != nil {
		return nil, err
	}
	if config.KnowledgeBase.FixtureSHA256 != "" && !hashMatches(config.KnowledgeBase.FixtureSHA256, fixtureHash) {
		return nil, fmt.Errorf("fixture sha256 mismatch: config=%s actual=%s", config.KnowledgeBase.FixtureSHA256, fixtureHash)
	}
	if err := validateReferences(cases, fixtures); err != nil {
		return nil, err
	}

	canonical, err := json.Marshal(config)
	if err != nil {
		return nil, fmt.Errorf("canonicalize benchmark config: %w", err)
	}
	fingerprint := sha256Hex(canonical)
	return &BenchmarkBundle{
		Config:            config,
		Cases:             cases,
		Fixtures:          fixtures,
		DatasetHash:       datasetHash,
		FixtureHash:       fixtureHash,
		ConfigFingerprint: fingerprint,
		ConfigPath:        absConfig,
	}, nil
}

func applyConfigDefaults(config *sdk.EvaluationBenchmarkConfig) {
	if config.Version == 0 {
		config.Version = sdk.EvaluationBenchmarkConfigVersion
	}
	if strings.TrimSpace(config.Dataset.Format) == "" {
		config.Dataset.Format = "jsonl"
	}
	if config.Seed == 0 {
		config.Seed = 2026
	}
	if config.Judge != nil && config.Judge.Repeats == 0 {
		config.Judge.Repeats = 1
	}
	if config.Compare != nil {
		if config.Compare.BootstrapSamples == 0 {
			config.Compare.BootstrapSamples = 10_000
		}
		if config.Compare.ConfidenceLevel == 0 {
			config.Compare.ConfidenceLevel = 0.95
		}
		if config.Compare.MinPairedCases == 0 {
			config.Compare.MinPairedCases = 30
		}
	}
}

func validateConfig(config sdk.EvaluationBenchmarkConfig) error {
	if config.AnswerScoringVersion != "" && config.AnswerScoringVersion != "v1" && config.AnswerScoringVersion != "v2" {
		return errors.New("answerScoringVersion must be v1 or v2")
	}
	if config.QualityProtocol != "" && config.QualityProtocol != "public-quality-v2" {
		return errors.New("unsupported qualityProtocol")
	}
	if config.QualityProtocol == "public-quality-v2" && (config.AnswerScoringVersion != "v2" || config.Compare == nil) {
		return errors.New("public-quality-v2 requires answerScoringVersion v2 and compare")
	}
	b := config.Budget
	if b == nil || b.MaxCalls <= 0 || b.MaxCalls > 10_000_000 || b.MaxInputBytes <= 0 || b.MaxInputBytes > 256<<20 || b.MaxOutputTokens <= 0 || b.MaxOutputTokens > 32768 {
		return errors.New("budget requires finite positive maxCalls, maxInputBytes and maxOutputTokens")
	}
	if b.MaxCostNanos < 0 || b.PerCallCostNanos < 0 || b.PerCallCostNanos > b.MaxCostNanos || b.AllowPaid && (b.PerCallCostNanos == 0 || b.MaxCostNanos == 0 || strings.TrimSpace(b.Currency) == "") {
		return errors.New("paid budget requires reviewed currency and positive per-call/total cost bounds")
	}
	if config.CorpusScope != "" && config.CorpusScope != "pooled" && config.CorpusScope != "case" {
		return errors.New("corpusScope must be pooled or case")
	}
	if len(config.EmbeddingCacheNamespace) > 128 {
		return errors.New("embeddingCacheNamespace exceeds 128 bytes")
	}
	if config.Version != sdk.EvaluationBenchmarkConfigVersion {
		return fmt.Errorf("unsupported benchmark version %d", config.Version)
	}
	if strings.TrimSpace(config.Name) == "" {
		return errors.New("benchmark name is required")
	}
	if strings.TrimSpace(config.Dataset.Path) == "" || !validSHA256(config.Dataset.SHA256) {
		return errors.New("dataset.path and a 64-character dataset.sha256 are required")
	}
	if config.Dataset.Format != "jsonl" {
		return fmt.Errorf("unsupported dataset format %q; only jsonl is accepted", config.Dataset.Format)
	}
	if strings.TrimSpace(config.KnowledgeBase.Fixtures) == "" {
		return errors.New("knowledgeBase.fixtures is required")
	}
	if config.KnowledgeBase.FixtureSHA256 != "" && !validSHA256(config.KnowledgeBase.FixtureSHA256) {
		return errors.New("knowledgeBase.fixtureSha256 must be 64 hexadecimal characters")
	}
	if config.KnowledgeBase.Chunking.Size <= 0 || config.KnowledgeBase.Chunking.Size > maxChunkSize || config.KnowledgeBase.Chunking.Overlap < 0 || config.KnowledgeBase.Chunking.Overlap >= config.KnowledgeBase.Chunking.Size {
		return fmt.Errorf("chunking requires size in 1..%d and 0 <= overlap < size", maxChunkSize)
	}
	if config.Retrieval.TopK <= 0 || config.Retrieval.TopK > maxRetrievalTopK {
		return fmt.Errorf("retrieval.topK must be in 1..%d", maxRetrievalTopK)
	}
	if config.Retrieval.Rerank && (config.Retrieval.RerankTopK <= 0 || config.Retrieval.RerankTopK > config.Retrieval.TopK) {
		return errors.New("rerankTopK must be positive and no greater than topK when rerank is enabled")
	}
	if strings.TrimSpace(config.Generation.ModelRef) == "" {
		return errors.New("generation.modelRef is required")
	}
	if !validTemperature(config.Generation.Temperature) {
		return errors.New("generation.temperature must be finite and in 0..2")
	}
	if config.Generation.MaxTokens < 0 || config.Generation.MaxTokens > maxGenerationTokens {
		return fmt.Errorf("generation.maxTokens must be in 0..%d", maxGenerationTokens)
	}
	if len(config.Metrics) == 0 {
		return errors.New("at least one metric is required")
	}
	metrics := make(map[string]struct{}, len(config.Metrics))
	for _, metric := range config.Metrics {
		metric = strings.TrimSpace(metric)
		if metric == "" {
			return errors.New("metric names cannot be empty")
		}
		if _, exists := metrics[metric]; exists {
			return fmt.Errorf("duplicate metric %q", metric)
		}
		metrics[metric] = struct{}{}
	}
	for metric, threshold := range config.Thresholds {
		if _, exists := metrics[metric]; !exists {
			return fmt.Errorf("threshold references unselected metric %q", metric)
		}
		if threshold.Min == nil && threshold.Max == nil && threshold.MaxRegression == nil {
			return fmt.Errorf("threshold %q has no rule", metric)
		}
		if threshold.MaxRegression != nil && *threshold.MaxRegression < 0 {
			return fmt.Errorf("threshold %q maxRegression cannot be negative", metric)
		}
		for _, value := range []*float64{threshold.Min, threshold.Max, threshold.MaxRegression} {
			if value != nil && (math.IsNaN(*value) || math.IsInf(*value, 0)) {
				return fmt.Errorf("threshold %q values must be finite", metric)
			}
		}
		if threshold.Comparator != "" && threshold.Comparator != "higher_is_better" && threshold.Comparator != "lower_is_better" {
			return fmt.Errorf("threshold %q comparator must be higher_is_better or lower_is_better", metric)
		}
	}
	if config.Judge != nil {
		if strings.TrimSpace(config.Judge.ModelRef) == "" || strings.TrimSpace(config.Judge.PromptVersion) == "" {
			return errors.New("judge.modelRef and judge.promptVersion are required")
		}
		if !validTemperature(config.Judge.Temperature) {
			return errors.New("judge.temperature must be finite and in 0..2")
		}
		if config.Judge.Repeats <= 0 || config.Judge.Repeats > maxJudgeRepeats {
			return fmt.Errorf("judge.repeats must be in 1..%d", maxJudgeRepeats)
		}
	}
	if config.Compare != nil {
		if config.Compare.BootstrapSamples <= 0 || config.Compare.BootstrapSamples > 100_000 || config.Compare.MinPairedCases <= 0 || math.IsNaN(config.Compare.ConfidenceLevel) || math.IsInf(config.Compare.ConfidenceLevel, 0) || config.Compare.ConfidenceLevel <= 0 || config.Compare.ConfidenceLevel >= 1 {
			return errors.New("compare requires bootstrapSamples in 1..100000, positive minPairedCases, and 0 < confidenceLevel < 1")
		}
	}
	return nil
}

func validTemperature(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 && value <= 2
}

func decodeDatasetJSONL(data []byte) ([]sdk.EvaluationInputCase, error) {
	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(make([]byte, 64*1024), maxJSONLRecordBytes)
	cases := make([]sdk.EvaluationInputCase, 0)
	seen := make(map[string]struct{})
	for lineNumber := 1; lines.Scan(); lineNumber++ {
		line := bytes.TrimSpace(lines.Bytes())
		if len(line) == 0 {
			continue
		}
		var item sdk.EvaluationInputCase
		decoder := json.NewDecoder(bytes.NewReader(line))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&item); err != nil {
			return nil, fmt.Errorf("dataset line %d: %w", lineNumber, err)
		}
		item.CaseKey = strings.TrimSpace(item.CaseKey)
		item.Question = strings.TrimSpace(item.Question)
		if item.CaseKey == "" || item.Question == "" {
			return nil, fmt.Errorf("dataset line %d: caseKey and question are required", lineNumber)
		}
		if _, duplicate := seen[item.CaseKey]; duplicate {
			return nil, fmt.Errorf("dataset line %d: duplicate caseKey %q", lineNumber, item.CaseKey)
		}
		seen[item.CaseKey] = struct{}{}
		cases = append(cases, item)
		if len(cases) > maxDatasetCases {
			return nil, fmt.Errorf("dataset exceeds the %d-case limit", maxDatasetCases)
		}
	}
	if err := lines.Err(); err != nil {
		return nil, fmt.Errorf("scan dataset: %w", err)
	}
	if len(cases) == 0 {
		return nil, errors.New("dataset contains no cases")
	}
	return cases, nil
}

type fixtureManifestEntry struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int    `json:"size"`
}

func loadFixtures(path string) ([]sdk.EvaluationFixture, string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, "", fmt.Errorf("inspect fixtures: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, "", errors.New("fixture path cannot be a symlink")
	}
	if !info.IsDir() {
		data, err := readRegularFile(path, maxFixtureBytes)
		if err != nil {
			return nil, "", fmt.Errorf("read fixtures: %w", err)
		}
		fixtures, err := decodeFixtureFile(filepath.Base(path), data)
		return fixtures, sha256Hex(data), err
	}

	var manifest []fixtureManifestEntry
	var fixtures []sdk.EvaluationFixture
	total := int64(0)
	err = filepath.WalkDir(path, func(candidate string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("fixture bundle contains symlink %s", candidate)
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("fixture bundle contains non-regular file %s", candidate)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		if total > maxFixtureBytes {
			return fmt.Errorf("fixture bundle exceeds %d bytes", maxFixtureBytes)
		}
		data, err := readRegularFile(candidate, maxFixtureBytes)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(path, candidate)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		decoded, err := decodeFixtureFile(relative, data)
		if err != nil {
			return err
		}
		fixtures = append(fixtures, decoded...)
		manifest = append(manifest, fixtureManifestEntry{Path: relative, SHA256: sha256Hex(data), Size: len(data)})
		return nil
	})
	if err != nil {
		return nil, "", fmt.Errorf("load fixture bundle: %w", err)
	}
	sort.Slice(manifest, func(i, j int) bool { return manifest[i].Path < manifest[j].Path })
	sort.Slice(fixtures, func(i, j int) bool { return fixtures[i].ID < fixtures[j].ID })
	manifestJSON, err := json.Marshal(manifest)
	if err != nil {
		return nil, "", err
	}
	if len(fixtures) == 0 {
		return nil, "", errors.New("fixture bundle contains no regular files")
	}
	if err := rejectDuplicateFixtures(fixtures); err != nil {
		return nil, "", err
	}
	return fixtures, sha256Hex(manifestJSON), nil
}

func decodeFixtureFile(name string, data []byte) ([]sdk.EvaluationFixture, error) {
	if strings.EqualFold(filepath.Ext(name), ".jsonl") {
		scanner := bufio.NewScanner(bytes.NewReader(data))
		scanner.Buffer(make([]byte, 64*1024), maxJSONLRecordBytes)
		fixtures := make([]sdk.EvaluationFixture, 0)
		for lineNumber := 1; scanner.Scan(); lineNumber++ {
			line := bytes.TrimSpace(scanner.Bytes())
			if len(line) == 0 {
				continue
			}
			var fixture sdk.EvaluationFixture
			decoder := json.NewDecoder(bytes.NewReader(line))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&fixture); err != nil {
				return nil, fmt.Errorf("fixture %s line %d: %w", name, lineNumber, err)
			}
			fixture.ID = strings.TrimSpace(fixture.ID)
			if fixture.ID == "" || strings.TrimSpace(fixture.Content) == "" {
				return nil, fmt.Errorf("fixture %s line %d: id and content are required", name, lineNumber)
			}
			fixtures = append(fixtures, fixture)
		}
		if err := scanner.Err(); err != nil {
			return nil, err
		}
		if err := rejectDuplicateFixtures(fixtures); err != nil {
			return nil, err
		}
		return fixtures, nil
	}
	content := strings.TrimSpace(string(data))
	if content == "" {
		return nil, fmt.Errorf("fixture %s is empty", name)
	}
	return []sdk.EvaluationFixture{{ID: filepath.ToSlash(name), Content: content}}, nil
}

func rejectDuplicateFixtures(fixtures []sdk.EvaluationFixture) error {
	seen := make(map[string]struct{}, len(fixtures))
	for _, fixture := range fixtures {
		if _, duplicate := seen[fixture.ID]; duplicate {
			return fmt.Errorf("duplicate fixture id %q", fixture.ID)
		}
		seen[fixture.ID] = struct{}{}
	}
	return nil
}

func validateReferences(cases []sdk.EvaluationInputCase, fixtures []sdk.EvaluationFixture) error {
	known := make(map[string]struct{}, len(fixtures))
	for _, fixture := range fixtures {
		known[fixture.ID] = struct{}{}
	}
	for _, item := range cases {
		for _, fixtureID := range item.RelevantPassageIDs {
			if _, exists := known[fixtureID]; !exists {
				return fmt.Errorf("case %q references unknown fixture %q", item.CaseKey, fixtureID)
			}
		}
	}
	return nil
}

func resolveBundlePath(baseDir, relative string) (string, error) {
	// Benchmark bundles are portable across hosts. Windows rooted paths such
	// as /tmp/file have no drive and IsAbs alone does not reject them there.
	relative = strings.ReplaceAll(relative, `\`, "/")
	if !filepath.IsLocal(relative) || strings.Contains(relative, ":") {
		return "", errors.New("path must be portable and relative to the benchmark directory")
	}
	clean := filepath.Clean(relative)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("path must stay inside the benchmark directory")
	}
	baseAbs, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	candidate, err := filepath.Abs(filepath.Join(baseAbs, clean))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(baseAbs, candidate)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("path escapes the benchmark directory")
	}
	return candidate, nil
}

func readRegularFile(path string, maxBytes int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, errors.New("path must be a regular file and cannot be a symlink")
	}
	if info.Size() > maxBytes {
		return nil, fmt.Errorf("file exceeds %d bytes", maxBytes)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, maxBytes+1))
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func validSHA256(value string) bool {
	value = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(value)), "sha256:")
	if len(value) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func hashMatches(expected, actual string) bool {
	expected = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(expected)), "sha256:")
	return expected == strings.ToLower(actual)
}
