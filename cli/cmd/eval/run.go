package evalcmd

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Tencent/WeKnora/cli/internal/cmdutil"
	"github.com/Tencent/WeKnora/cli/internal/iostreams"
	sdk "github.com/Tencent/WeKnora/client"
)

type runOptions struct {
	ConfigPath   string
	Wait         bool
	Output       string
	Timeout      time.Duration
	PollInterval time.Duration
	Baseline     string
	DryRun       bool
}

type runCommandService interface {
	CreateEvaluationRun(context.Context, *sdk.EvaluationRunRequest) (*sdk.EvaluationRun, error)
	GetEvaluationRun(context.Context, string) (*sdk.EvaluationRunDetail, error)
	ListEvaluationCases(context.Context, string, int, int) (*sdk.EvaluationCaseList, error)
}

type RunResult struct {
	Run       sdk.EvaluationRun      `json:"run"`
	Metrics   []sdk.EvaluationMetric `json:"metrics,omitempty"`
	Gate      *sdk.EvaluationGate    `json:"gate,omitempty"`
	Artifacts *ArtifactResult        `json:"artifacts,omitempty"`
}

func newRunCmd(factory *cmdutil.Factory) *cobra.Command {
	options := &runOptions{
		ConfigPath:   "benchmark.yaml",
		Output:       "artifacts/eval",
		Timeout:      30 * time.Minute,
		PollInterval: 2 * time.Second,
	}
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Create a durable evaluation from benchmark.yaml",
		Long: `Validate and hash a local benchmark bundle, submit its decoded records to
the server, optionally wait for the durable worker to finish, and atomically
write JSON, JSONL, JUnit, Markdown, and provenance artifacts.`,
		Example: "  weknora eval run --config benchmark.yaml --wait --output artifacts/eval",
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			format, err := formatOptions(command)
			if err != nil {
				return err
			}
			if strings.TrimSpace(options.ConfigPath) == "" {
				return cmdutil.NewError(cmdutil.CodeInputMissingFlag, "--config cannot be empty")
			}
			if options.Timeout <= 0 || options.PollInterval < 100*time.Millisecond {
				return cmdutil.NewError(cmdutil.CodeInputInvalidArgument, "--timeout must be positive and --poll-interval at least 100ms")
			}
			if handled, err := cmdutil.HandleDryRun(command, options.DryRun, cmdutil.DryRunPlan{
				Action: "eval.run",
				Args: map[string]any{
					"config": options.ConfigPath, "wait": options.Wait, "output": options.Output,
					"baseline": options.Baseline,
				},
			}); handled {
				return err
			}
			bundle, err := loadBenchmarkBundle(options.ConfigPath)
			if err != nil {
				return cmdutil.Wrapf(cmdutil.CodeInputInvalidArgument, err, "validate benchmark bundle")
			}
			client, err := factory.Client()
			if err != nil {
				return err
			}
			return executeRun(command.Context(), options, format, bundle, client)
		},
	}
	cmd.Flags().StringVarP(&options.ConfigPath, "config", "c", options.ConfigPath, "Versioned benchmark YAML")
	cmd.Flags().BoolVar(&options.Wait, "wait", false, "Wait for completion and write acceptance artifacts")
	cmd.Flags().StringVarP(&options.Output, "output", "o", options.Output, "Artifact output directory")
	cmd.Flags().DurationVar(&options.Timeout, "timeout", options.Timeout, "Maximum wait duration")
	cmd.Flags().DurationVar(&options.PollInterval, "poll-interval", options.PollInterval, "Status polling interval")
	cmd.Flags().StringVar(&options.Baseline, "baseline", "", "Override compare.baselineRunId")
	cmdutil.AddFormatFlag(cmd, "run", "metrics", "gate", "artifacts")
	cmdutil.AddDryRunFlag(cmd, &options.DryRun)
	cmdutil.SetAgentHelp(cmd, cmdutil.AgentHelp{
		UsedFor: "run a reproducible RAG benchmark and enforce its persisted quality gate in CI",
		Examples: []string{
			"weknora eval run --config benchmark.yaml --wait --output artifacts/eval",
			"weknora eval run --config benchmark.yaml --baseline <run-id> --wait --format json",
		},
		Output: "envelope.data contains run, metrics, gate, and the checksummed artifact manifest; a failed gate exits non-zero only after artifacts are written",
	})
	return cmd
}

func executeRun(ctx context.Context, options *runOptions, format *cmdutil.FormatOptions, bundle *BenchmarkBundle, service runCommandService) error {
	baseline := options.Baseline
	if baseline == "" && bundle.Config.Compare != nil {
		baseline = bundle.Config.Compare.BaselineRunID
	}
	run, err := service.CreateEvaluationRun(ctx, &sdk.EvaluationRunRequest{
		Config:        bundle.Config,
		DatasetCases:  bundle.Cases,
		Fixtures:      bundle.Fixtures,
		DatasetHash:   bundle.DatasetHash,
		FixtureHash:   bundle.FixtureHash,
		BaselineRunID: baseline,
	})
	if err != nil {
		return cmdutil.WrapHTTP(err, "create evaluation run")
	}
	result := RunResult{Run: *run}
	if options.Wait && strings.TrimSpace(options.Output) != "" {
		if _, err := writeRunReceipt(options.Output, bundle, run); err != nil {
			return cmdutil.Wrapf(cmdutil.CodeLocalFileIO, err, "write run receipt before waiting")
		}
	}
	if !options.Wait {
		if strings.TrimSpace(options.Output) != "" {
			artifacts, artifactErr := writeRunReceipt(options.Output, bundle, run)
			if artifactErr != nil {
				return cmdutil.Wrapf(cmdutil.CodeLocalFileIO, artifactErr, "write evaluation receipt")
			}
			result.Artifacts = artifacts
		}
		return emitRunResult(format, result)
	}

	waitCtx, cancel := context.WithTimeout(ctx, options.Timeout)
	defer cancel()
	detail, err := waitForRun(waitCtx, service, run.ID, options.PollInterval)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return cmdutil.NewError(cmdutil.CodeOperationTimeout, fmt.Sprintf("evaluation run %s did not finish within %s", run.ID, options.Timeout))
		}
		if errors.Is(err, context.Canceled) {
			return cmdutil.NewError(cmdutil.CodeOperationCancelled, fmt.Sprintf("waiting for evaluation run %s was cancelled", run.ID))
		}
		return cmdutil.WrapHTTP(err, "wait for evaluation run")
	}
	cases, err := collectEvaluationCases(ctx, service, run.ID, detail.Run.TotalCases)
	if err != nil {
		return cmdutil.WrapHTTP(err, "list completed evaluation cases")
	}
	artifacts, err := writeAcceptanceArtifacts(options.Output, bundle, detail, cases)
	if err != nil {
		return cmdutil.Wrapf(cmdutil.CodeLocalFileIO, err, "write evaluation artifacts")
	}
	result = RunResult{Run: detail.Run, Metrics: detail.Metrics, Gate: &detail.Gate, Artifacts: artifacts}
	if err := emitRunResult(format, result); err != nil {
		return err
	}

	switch detail.Run.Status {
	case sdk.EvaluationRunFailed:
		return cmdutil.NewError(cmdutil.CodeOperationFailed, "evaluation execution failed; artifacts were written").WithSilent()
	case sdk.EvaluationRunCancelled:
		return cmdutil.NewError(cmdutil.CodeOperationCancelled, "evaluation was cancelled; artifacts were written").WithSilent()
	}
	failInconclusive := bundle.Config.Compare != nil && bundle.Config.Compare.FailOnInconclusive
	if detail.Gate.Status == sdk.EvaluationGateFail || (failInconclusive && detail.Gate.Status == sdk.EvaluationGateInconclusive) {
		return cmdutil.NewError(cmdutil.CodeOperationFailed, "evaluation quality gate did not pass; artifacts were written").WithSilent()
	}
	return nil
}

func waitForRun(ctx context.Context, service runCommandService, runID string, interval time.Duration) (*sdk.EvaluationRunDetail, error) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		detail, err := service.GetEvaluationRun(ctx, runID)
		if err != nil {
			return nil, err
		}
		if detail.Run.Status.Terminal() {
			return detail, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

func emitRunResult(format *cmdutil.FormatOptions, result RunResult) error {
	if format.WantsJSON() {
		return format.Emit(iostreams.IO.Out, result, nil)
	}
	fmt.Fprintf(iostreams.IO.Out, "Run:      %s\nStatus:   %s\nProgress: %d%%\n", result.Run.ID, result.Run.Status, result.Run.Progress())
	if result.Gate != nil {
		fmt.Fprintf(iostreams.IO.Out, "Gate:     %s\n", result.Gate.Status)
	}
	if result.Artifacts != nil {
		fmt.Fprintf(iostreams.IO.Out, "Artifacts: %s\nManifest:  %s\n", result.Artifacts.Directory, filepath.Join(result.Artifacts.Directory, "manifest.json"))
	}
	return nil
}

func collectEvaluationCases(ctx context.Context, service runCommandService, runID string, expected int) ([]sdk.EvaluationCase, error) {
	cases := []sdk.EvaluationCase{}
	seen := map[string]bool{}
	for {
		page, err := service.ListEvaluationCases(ctx, runID, 200, len(cases))
		if err != nil {
			return nil, err
		}
		if page == nil {
			return nil, errors.New("server returned no case page")
		}
		for _, item := range page.Items {
			if seen[item.ID] {
				return nil, fmt.Errorf("duplicate case %s while paginating", item.ID)
			}
			seen[item.ID] = true
			cases = append(cases, item)
		}
		if len(cases) == page.Total {
			break
		}
		if len(page.Items) == 0 || len(cases) > maxDatasetCases || len(cases) > page.Total {
			return nil, errors.New("incomplete or inconsistent case pagination")
		}
	}
	if expected != len(cases) {
		return nil, fmt.Errorf("case evidence incomplete: got %d, expected %d", len(cases), expected)
	}
	return cases, nil
}
