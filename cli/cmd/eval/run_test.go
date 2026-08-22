package evalcmd

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/cli/internal/cmdutil"
	"github.com/Tencent/WeKnora/cli/internal/iostreams"
	sdk "github.com/Tencent/WeKnora/client"
)

type fakeRunService struct {
	run    sdk.EvaluationRun
	detail sdk.EvaluationRunDetail
	cases  []sdk.EvaluationCase
}

func (f *fakeRunService) CreateEvaluationRun(context.Context, *sdk.EvaluationRunRequest) (*sdk.EvaluationRun, error) {
	run := f.run
	return &run, nil
}
func (f *fakeRunService) GetEvaluationRun(context.Context, string) (*sdk.EvaluationRunDetail, error) {
	detail := f.detail
	return &detail, nil
}
func (f *fakeRunService) ListEvaluationCases(context.Context, string, int, int) (*sdk.EvaluationCaseList, error) {
	return &sdk.EvaluationCaseList{Items: f.cases, Total: len(f.cases)}, nil
}

func TestExecuteRunWritesEvidenceBeforeReturningGateFailure(t *testing.T) {
	out, _ := iostreams.SetForTest(t)
	output := filepath.Join(t.TempDir(), "evidence")
	run := sdk.EvaluationRun{ID: "run-fail", Name: "degraded", Status: sdk.EvaluationRunQueued, TotalCases: 1}
	metric := "mrr"
	service := &fakeRunService{
		run: run,
		detail: sdk.EvaluationRunDetail{
			Run:  sdk.EvaluationRun{ID: run.ID, Name: run.Name, Status: sdk.EvaluationRunSucceeded, GateStatus: sdk.EvaluationGateFail, TotalCases: 1, CompletedCases: 1},
			Gate: sdk.EvaluationGate{Status: sdk.EvaluationGateFail, Metrics: []sdk.EvaluationGateMetric{{Metric: metric, Status: sdk.EvaluationGateFail, Reason: "confirmed regression"}}},
		},
		cases: []sdk.EvaluationCase{{ID: "case-1", CaseKey: "q1", Status: "succeeded"}},
	}
	bundle := &BenchmarkBundle{
		ConfigPath: "benchmark.yaml", DatasetHash: strings.Repeat("a", 64), FixtureHash: strings.Repeat("b", 64),
		ConfigFingerprint: strings.Repeat("c", 64), Config: sdk.EvaluationBenchmarkConfig{Version: 1, Name: "degraded"},
	}
	err := executeRun(context.Background(), &runOptions{Wait: true, Output: output, Timeout: time.Second, PollInterval: time.Millisecond}, &cmdutil.FormatOptions{Mode: cmdutil.FormatJSON}, bundle, service)
	var commandError *cmdutil.Error
	if !errors.As(err, &commandError) || commandError.Code != cmdutil.CodeOperationFailed {
		t.Fatalf("error=%v, want operation.failed", err)
	}
	for _, name := range []string{"run.json", "gate.json", "cases.jsonl", "junit.xml", "summary.md", "provenance.json", "benchmark.resolved.json", "manifest.json"} {
		if _, statErr := os.Stat(filepath.Join(output, name)); statErr != nil {
			t.Fatalf("artifact %s missing before gate error: %v", name, statErr)
		}
	}
	junit, err := os.ReadFile(filepath.Join(output, "junit.xml"))
	if err != nil || !strings.Contains(string(junit), `name="quality-gate"`) || !strings.Contains(string(junit), `failures="1"`) {
		t.Fatalf("junit does not expose gate failure: %v\n%s", err, junit)
	}
	if !strings.Contains(out.String(), `"gate"`) {
		t.Fatalf("stdout did not emit evidence envelope: %s", out.String())
	}
}

func TestArtifactManifestChecksumsEveryEvidenceFile(t *testing.T) {
	directory := t.TempDir()
	bundle := &BenchmarkBundle{DatasetHash: strings.Repeat("d", 64), FixtureHash: strings.Repeat("e", 64), ConfigFingerprint: strings.Repeat("f", 64)}
	result, err := writeAcceptanceArtifacts(directory, bundle, &sdk.EvaluationRunDetail{
		Run:  sdk.EvaluationRun{ID: "run-1", Name: "smoke", Status: sdk.EvaluationRunSucceeded},
		Gate: sdk.EvaluationGate{Status: sdk.EvaluationGatePass},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	manifestBytes, err := os.ReadFile(filepath.Join(result.Directory, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest artifactManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Files) != 7 {
		t.Fatalf("manifest files=%d, want 7", len(manifest.Files))
	}
	for _, file := range manifest.Files {
		data, err := os.ReadFile(filepath.Join(result.Directory, file.Path))
		if err != nil {
			t.Fatal(err)
		}
		if got := sha256Hex(data); got != file.SHA256 || len(data) != file.Bytes {
			t.Fatalf("manifest mismatch for %s", file.Path)
		}
	}
}
