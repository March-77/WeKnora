package evalcmd

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	sdk "github.com/Tencent/WeKnora/client"
)

type ArtifactFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int    `json:"bytes"`
}

type ArtifactResult struct {
	Directory string         `json:"directory"`
	Files     []ArtifactFile `json:"files"`
}

type artifactManifest struct {
	Version           int            `json:"version"`
	RunID             string         `json:"run_id"`
	DatasetHash       string         `json:"dataset_hash"`
	FixtureHash       string         `json:"fixture_hash"`
	ConfigFingerprint string         `json:"config_fingerprint"`
	Files             []ArtifactFile `json:"files"`
}

func writeRunReceipt(outputDir string, bundle *BenchmarkBundle, run *sdk.EvaluationRun) (*ArtifactResult, error) {
	directory, err := prepareArtifactDirectory(outputDir)
	if err != nil {
		return nil, err
	}
	runJSON, err := json.MarshalIndent(run, "", "  ")
	if err != nil {
		return nil, err
	}
	configJSON, err := json.MarshalIndent(bundle.Config, "", "  ")
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{
		"run.json":                append(runJSON, '\n'),
		"benchmark.resolved.json": append(configJSON, '\n'),
	}
	return writeArtifactSet(directory, run.ID, bundle, files)
}

func writeAcceptanceArtifacts(outputDir string, bundle *BenchmarkBundle, detail *sdk.EvaluationRunDetail, cases []sdk.EvaluationCase) (*ArtifactResult, error) {
	directory, err := prepareArtifactDirectory(outputDir)
	if err != nil {
		return nil, err
	}
	runJSON, err := json.MarshalIndent(detail, "", "  ")
	if err != nil {
		return nil, err
	}
	gateJSON, err := json.MarshalIndent(detail.Gate, "", "  ")
	if err != nil {
		return nil, err
	}
	configJSON, err := json.MarshalIndent(bundle.Config, "", "  ")
	if err != nil {
		return nil, err
	}
	provenance := map[string]any{
		"schema_version":     1,
		"run_id":             detail.Run.ID,
		"dataset_hash":       bundle.DatasetHash,
		"fixture_hash":       bundle.FixtureHash,
		"config_fingerprint": bundle.ConfigFingerprint,
		"server_fingerprint": detail.Run.ConfigFingerprint,
		"config_file":        filepath.Base(bundle.ConfigPath),
		"code_commit":        detail.Run.CodeCommit,
		"image_digest":       detail.Run.ImageDigest,
		"prompt_version":     detail.Run.PromptVersion,
		"parser_version":     detail.Run.ParserVersion,
		"random_seed":        detail.Run.RandomSeed,
		"model_snapshot":     detail.Run.ModelSnapshot,
		"price_snapshot":     detail.Run.PriceSnapshot,
	}
	provenanceJSON, err := json.MarshalIndent(provenance, "", "  ")
	if err != nil {
		return nil, err
	}
	casesJSONL, err := marshalCasesJSONL(cases)
	if err != nil {
		return nil, err
	}
	junit, err := marshalJUnit(detail, cases)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{
		"run.json":                append(runJSON, '\n'),
		"gate.json":               append(gateJSON, '\n'),
		"cases.jsonl":             casesJSONL,
		"junit.xml":               junit,
		"summary.md":              []byte(renderSummaryMarkdown(bundle, detail, cases)),
		"provenance.json":         append(provenanceJSON, '\n'),
		"benchmark.resolved.json": append(configJSON, '\n'),
	}
	return writeArtifactSet(directory, detail.Run.ID, bundle, files)
}

func prepareArtifactDirectory(outputDir string) (string, error) {
	if strings.TrimSpace(outputDir) == "" {
		return "", fmt.Errorf("artifact output directory cannot be empty")
	}
	abs, err := filepath.Abs(outputDir)
	if err != nil {
		return "", err
	}
	if info, statErr := os.Lstat(abs); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return "", fmt.Errorf("artifact output must be a directory and cannot be a symlink")
		}
	} else if !os.IsNotExist(statErr) {
		return "", statErr
	} else if err := os.MkdirAll(abs, 0o750); err != nil {
		return "", err
	}
	return abs, nil
}

func writeArtifactSet(directory, runID string, bundle *BenchmarkBundle, files map[string][]byte) (*ArtifactResult, error) {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	result := &ArtifactResult{Directory: directory, Files: make([]ArtifactFile, 0, len(files)+1)}
	for _, name := range names {
		data := files[name]
		if err := atomicWrite(filepath.Join(directory, name), data, 0o600); err != nil {
			return nil, err
		}
		result.Files = append(result.Files, ArtifactFile{Path: name, SHA256: sha256Hex(data), Bytes: len(data)})
	}
	manifest := artifactManifest{
		Version:           1,
		RunID:             runID,
		DatasetHash:       bundle.DatasetHash,
		FixtureHash:       bundle.FixtureHash,
		ConfigFingerprint: bundle.ConfigFingerprint,
		Files:             append([]ArtifactFile(nil), result.Files...),
	}
	manifestJSON, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	manifestJSON = append(manifestJSON, '\n')
	if err := atomicWrite(filepath.Join(directory, "manifest.json"), manifestJSON, 0o600); err != nil {
		return nil, err
	}
	result.Files = append(result.Files, ArtifactFile{Path: "manifest.json", SHA256: sha256Hex(manifestJSON), Bytes: len(manifestJSON)})
	return result, nil
}

func atomicWrite(path string, data []byte, mode os.FileMode) (returnErr error) {
	directory := filepath.Dir(path)
	temporary, err := os.CreateTemp(directory, ".evalops-*")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer func() {
		_ = temporary.Close()
		if returnErr != nil {
			_ = os.Remove(temporaryPath)
		}
	}()
	if err := temporary.Chmod(mode); err != nil {
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		return err
	}
	if err := temporary.Sync(); err != nil {
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryPath, path)
}

func marshalCasesJSONL(cases []sdk.EvaluationCase) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	for _, item := range cases {
		if err := encoder.Encode(item); err != nil {
			return nil, err
		}
	}
	return buffer.Bytes(), nil
}

type junitSuites struct {
	XMLName  xml.Name     `xml:"testsuites"`
	Name     string       `xml:"name,attr"`
	Tests    int          `xml:"tests,attr"`
	Failures int          `xml:"failures,attr"`
	Skipped  int          `xml:"skipped,attr"`
	Time     string       `xml:"time,attr"`
	Suites   []junitSuite `xml:"testsuite"`
}

type junitSuite struct {
	Name      string      `xml:"name,attr"`
	Tests     int         `xml:"tests,attr"`
	Failures  int         `xml:"failures,attr"`
	Skipped   int         `xml:"skipped,attr"`
	Time      string      `xml:"time,attr"`
	TestCases []junitCase `xml:"testcase"`
}

type junitCase struct {
	Name      string        `xml:"name,attr"`
	ClassName string        `xml:"classname,attr"`
	Time      string        `xml:"time,attr"`
	Failure   *junitFailure `xml:"failure,omitempty"`
	Skipped   *junitSkipped `xml:"skipped,omitempty"`
}

type junitFailure struct {
	Message string `xml:"message,attr"`
	Type    string `xml:"type,attr,omitempty"`
	Body    string `xml:",chardata"`
}

type junitSkipped struct {
	Message string `xml:"message,attr,omitempty"`
}

func marshalJUnit(detail *sdk.EvaluationRunDetail, cases []sdk.EvaluationCase) ([]byte, error) {
	suite := junitSuite{Name: detail.Run.Name, TestCases: make([]junitCase, 0, len(cases)+1)}
	var totalDuration time.Duration
	for _, item := range cases {
		duration := time.Duration(0)
		if item.StartedAt != nil && item.CompletedAt != nil && item.CompletedAt.After(*item.StartedAt) {
			duration = item.CompletedAt.Sub(*item.StartedAt)
		}
		totalDuration += duration
		testCase := junitCase{Name: item.CaseKey, ClassName: "weknora.eval.case", Time: seconds(duration)}
		switch item.Status {
		case "failed":
			suite.Failures++
			testCase.Failure = &junitFailure{Message: item.ErrorMessage, Type: item.ErrorCode, Body: item.Classification}
		case "cancelled", "skipped":
			suite.Skipped++
			testCase.Skipped = &junitSkipped{Message: item.Status}
		}
		suite.TestCases = append(suite.TestCases, testCase)
	}
	gateCase := junitCase{Name: "quality-gate", ClassName: "weknora.eval.gate"}
	if detail.Gate.Status == sdk.EvaluationGateFail {
		suite.Failures++
		gateCase.Failure = &junitFailure{Message: "quality gate failed", Type: "quality_gate", Body: gateFailureSummary(detail.Gate)}
	} else if detail.Gate.Status == sdk.EvaluationGateInconclusive || detail.Gate.Status == sdk.EvaluationGateNotEvaluated {
		suite.Skipped++
		gateCase.Skipped = &junitSkipped{Message: string(detail.Gate.Status)}
	}
	suite.TestCases = append(suite.TestCases, gateCase)
	suite.Tests = len(suite.TestCases)
	suite.Time = seconds(totalDuration)
	suites := junitSuites{Name: "WeKnora EvalOps", Tests: suite.Tests, Failures: suite.Failures, Skipped: suite.Skipped, Time: suite.Time, Suites: []junitSuite{suite}}
	data, err := xml.MarshalIndent(suites, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), append(data, '\n')...), nil
}

func seconds(duration time.Duration) string {
	return fmt.Sprintf("%.3f", duration.Seconds())
}

func gateFailureSummary(gate sdk.EvaluationGate) string {
	var reasons []string
	for _, metric := range gate.Metrics {
		if metric.Status == sdk.EvaluationGateFail {
			reasons = append(reasons, metric.Metric+": "+metric.Reason)
		}
	}
	return strings.Join(reasons, "; ")
}

func renderSummaryMarkdown(bundle *BenchmarkBundle, detail *sdk.EvaluationRunDetail, cases []sdk.EvaluationCase) string {
	run := detail.Run
	var builder strings.Builder
	builder.WriteString("# EvalOps Run Summary\n\n")
	fmt.Fprintf(&builder, "- Run: `%s`\n- Name: %s\n- Execution: **%s**\n- Gate: **%s**\n- Cases: %d total, %d completed, %d failed, %d skipped\n- Dataset SHA-256: `%s`\n- Fixture SHA-256: `%s`\n- Config fingerprint: `%s`\n- Commit: `%s`\n- Image: `%s`\n\n", run.ID, markdownCell(run.Name), run.Status, detail.Gate.Status, run.TotalCases, run.CompletedCases, run.FailedCases, run.SkippedCases, bundle.DatasetHash, bundle.FixtureHash, run.ConfigFingerprint, run.CodeCommit, run.ImageDigest)
	builder.WriteString("## Metrics\n\n| Category | Metric | Value | Samples | 95% CI |\n|---|---|---:|---:|---|\n")
	for _, metric := range detail.Metrics {
		value, interval := "n/a", ""
		if metric.Value != nil {
			value = fmt.Sprintf("%.6g %s", *metric.Value, metric.Unit)
		}
		if metric.CILow != nil && metric.CIHigh != nil {
			interval = fmt.Sprintf("[%.6g, %.6g]", *metric.CILow, *metric.CIHigh)
		}
		fmt.Fprintf(&builder, "| %s | `%s` | %s | %d | %s |\n", markdownCell(metric.Category), markdownCell(metric.MetricName), markdownCell(value), metric.SampleCount, markdownCell(interval))
	}
	builder.WriteString("\n## Gate Evidence\n\n| Metric | Decision | Candidate | Baseline | Regression CI | Reason |\n|---|---|---:|---:|---|---|\n")
	for _, metric := range detail.Gate.Metrics {
		baseline, interval := "n/a", "n/a"
		if metric.BaselineMean != nil {
			baseline = fmt.Sprintf("%.6g", *metric.BaselineMean)
		}
		if metric.RegressionLow != nil && metric.RegressionHigh != nil {
			interval = fmt.Sprintf("[%.6g, %.6g]", *metric.RegressionLow, *metric.RegressionHigh)
		}
		fmt.Fprintf(&builder, "| `%s` | **%s** | %.6g | %s | %s | %s |\n", markdownCell(metric.Metric), metric.Status, metric.CandidateMean, baseline, interval, markdownCell(metric.Reason))
	}
	fmt.Fprintf(&builder, "\nCase evidence is available in `cases.jsonl` (%d rows); the complete machine-readable result is in `run.json`.\n", len(cases))
	return builder.String()
}

func markdownCell(value string) string {
	value = strings.ReplaceAll(value, "|", "\\|")
	value = strings.ReplaceAll(value, "\n", " ")
	value = strings.ReplaceAll(value, "\r", " ")
	return value
}
