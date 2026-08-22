// Package evalcmd implements the reproducible EvalOps command tree.
package evalcmd

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/Tencent/WeKnora/cli/internal/cmdutil"
	"github.com/Tencent/WeKnora/cli/internal/iostreams"
	"github.com/Tencent/WeKnora/cli/internal/output"
	sdk "github.com/Tencent/WeKnora/client"
)

// Service is the narrow SDK surface shared by EvalOps subcommands.
type Service interface {
	CreateEvaluationRun(context.Context, *sdk.EvaluationRunRequest) (*sdk.EvaluationRun, error)
	ListEvaluationRuns(context.Context, sdk.EvaluationRunListOptions) (*sdk.EvaluationRunList, error)
	GetEvaluationRun(context.Context, string) (*sdk.EvaluationRunDetail, error)
	ListEvaluationCases(context.Context, string, int, int) (*sdk.EvaluationCaseList, error)
	GetEvaluationCase(context.Context, string, string) (*sdk.EvaluationCaseDetail, error)
	CompareEvaluationRuns(context.Context, string, string) (*sdk.EvaluationRunComparison, error)
	RunWikiPromptCacheExperiment(context.Context, *sdk.WikiPromptCacheExperimentRequest) (*sdk.WikiPromptCacheExperimentReport, error)
	CancelEvaluationRun(context.Context, string) (*sdk.EvaluationRun, error)
}

// NewCmd constructs `weknora eval`.
func NewCmd(factory *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "eval",
		Short: "Run and inspect reproducible RAG evaluations",
		Long: `Create durable, resumable evaluation runs from a versioned benchmark.yaml,
inspect case and stage evidence, compare a candidate to a baseline, and enforce
confidence-aware quality gates in CI.`,
	}
	cmd.AddCommand(newRunCmd(factory))
	cmd.AddCommand(newListCmd(factory))
	cmd.AddCommand(newViewCmd(factory))
	cmd.AddCommand(newCompareCmd(factory))
	cmd.AddCommand(newGateCmd(factory))
	cmd.AddCommand(newCancelCmd(factory))
	cmd.AddCommand(newWikiCacheABCmd(factory))
	return cmd
}

func formatOptions(command *cobra.Command) (*cmdutil.FormatOptions, error) {
	options, err := cmdutil.CheckFormatFlag(command)
	if err != nil {
		return nil, err
	}
	options.ResolveDefault(iostreams.IO.IsStdoutTTY())
	return options, nil
}

type listOptions struct {
	Status string
	Limit  int
	Offset int
}

func newListCmd(factory *cmdutil.Factory) *cobra.Command {
	options := &listOptions{Limit: 30}
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List evaluation runs",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			format, err := formatOptions(command)
			if err != nil {
				return err
			}
			if options.Limit < 1 || options.Limit > 1000 || options.Offset < 0 {
				return cmdutil.NewError(cmdutil.CodeInputInvalidArgument, "--limit must be in 1..1000 and --offset cannot be negative")
			}
			if options.Status != "" && !validRunStatus(options.Status) {
				return cmdutil.NewError(cmdutil.CodeInputInvalidArgument, "--status must be queued, preparing, running, cancelling, cancelled, succeeded, or failed")
			}
			client, err := factory.Client()
			if err != nil {
				return err
			}
			result, err := client.ListEvaluationRuns(command.Context(), sdk.EvaluationRunListOptions{Status: options.Status, Limit: options.Limit, Offset: options.Offset})
			if err != nil {
				return cmdutil.WrapHTTP(err, "list evaluation runs")
			}
			if result.Items == nil {
				result.Items = []sdk.EvaluationRun{}
			}
			if format.WantsJSON() {
				return format.Emit(iostreams.IO.Out, result.Items, &output.Meta{Count: output.IntPtr(len(result.Items)), TotalCount: output.IntPtr(result.Total), HasMore: options.Offset+len(result.Items) < result.Total})
			}
			return renderRunList(result.Items)
		},
	}
	cmd.Flags().StringVar(&options.Status, "status", "", "Filter by execution status")
	cmd.Flags().IntVarP(&options.Limit, "limit", "L", options.Limit, "Maximum runs to return (1..1000)")
	cmd.Flags().IntVar(&options.Offset, "offset", 0, "Zero-based result offset")
	cmdutil.AddFormatFlag(cmd, "id", "name", "status", "gate_status", "total_cases", "completed_cases", "created_at")
	cmdutil.SetAgentHelp(cmd, cmdutil.AgentHelp{
		UsedFor:  "list durable evaluation runs with execution and gate status",
		Examples: []string{"weknora eval list", "weknora eval list --status failed --format json"},
		Output:   "envelope.data is an array of run records; meta.total_count and meta.has_more describe pagination",
	})
	return cmd
}

func renderRunList(runs []sdk.EvaluationRun) error {
	if len(runs) == 0 {
		fmt.Fprintln(iostreams.IO.Out, "(no evaluation runs)")
		return nil
	}
	w := tabwriter.NewWriter(iostreams.IO.Out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tSTATUS\tGATE\tPROGRESS\tCREATED")
	for _, run := range runs {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d%%\t%s\n", run.ID, run.Name, run.Status, run.GateStatus, run.Progress(), run.CreatedAt.Format(time.RFC3339))
	}
	return w.Flush()
}

type viewOptions struct {
	Cases bool
	Limit int
}

func newViewCmd(factory *cmdutil.Factory) *cobra.Command {
	options := &viewOptions{Limit: 1000}
	cmd := &cobra.Command{
		Use:   "view <run-id>",
		Short: "View run metrics, gate evidence, and optionally cases",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			format, err := formatOptions(command)
			if err != nil {
				return err
			}
			if strings.TrimSpace(args[0]) == "" || options.Limit < 1 || options.Limit > 10_000 {
				return cmdutil.NewError(cmdutil.CodeInputInvalidArgument, "run-id is required and --limit must be in 1..10000")
			}
			client, err := factory.Client()
			if err != nil {
				return err
			}
			detail, err := client.GetEvaluationRun(command.Context(), args[0])
			if err != nil {
				return cmdutil.WrapHTTP(err, "get evaluation run")
			}
			result := struct {
				*sdk.EvaluationRunDetail
				Cases []sdk.EvaluationCase `json:"cases,omitempty"`
			}{EvaluationRunDetail: detail}
			if options.Cases {
				cases, err := client.ListEvaluationCases(command.Context(), args[0], options.Limit, 0)
				if err != nil {
					return cmdutil.WrapHTTP(err, "list evaluation cases")
				}
				result.Cases = cases.Items
			}
			if format.WantsJSON() {
				return format.Emit(iostreams.IO.Out, result, nil)
			}
			return renderRunDetail(detail, result.Cases)
		},
	}
	cmd.Flags().BoolVar(&options.Cases, "cases", false, "Include case rows")
	cmd.Flags().IntVarP(&options.Limit, "limit", "L", options.Limit, "Maximum cases when --cases is set")
	cmdutil.AddFormatFlag(cmd, "run", "metrics", "gate", "cases")
	cmdutil.SetAgentHelp(cmd, cmdutil.AgentHelp{
		UsedFor:       "inspect a run's reproducibility snapshot, metrics, gate evidence, and optional case rows",
		RequiredFlags: []string{"<run-id> (positional)"},
		Examples:      []string{"weknora eval view <run-id>", "weknora eval view <run-id> --cases --format json"},
		Output:        "envelope.data contains run, metrics, gate, and cases when --cases is set",
	})
	return cmd
}

func renderRunDetail(detail *sdk.EvaluationRunDetail, cases []sdk.EvaluationCase) error {
	run := detail.Run
	fmt.Fprintf(iostreams.IO.Out, "Run:      %s (%s)\nStatus:   %s\nGate:     %s\nProgress: %d/%d (%d%%)\nDataset:  %s\nConfig:   %s\n", run.Name, run.ID, run.Status, run.GateStatus, run.CompletedCases+run.FailedCases+run.SkippedCases, run.TotalCases, run.Progress(), run.DatasetHash, run.ConfigFingerprint)
	if run.ErrorMessage != "" {
		fmt.Fprintf(iostreams.IO.Out, "Error:    %s: %s\n", run.ErrorCode, run.ErrorMessage)
	}
	if len(detail.Metrics) > 0 {
		fmt.Fprintln(iostreams.IO.Out, "\nMetrics:")
		w := tabwriter.NewWriter(iostreams.IO.Out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "CATEGORY\tMETRIC\tVALUE\tSAMPLES\tCI")
		for _, metric := range detail.Metrics {
			value := "n/a"
			if metric.Value != nil {
				value = fmt.Sprintf("%.6g", *metric.Value)
			}
			interval := ""
			if metric.CILow != nil && metric.CIHigh != nil {
				interval = fmt.Sprintf("[%.6g, %.6g]", *metric.CILow, *metric.CIHigh)
			}
			fmt.Fprintf(w, "%s\t%s\t%s %s\t%d\t%s\n", metric.Category, metric.MetricName, value, metric.Unit, metric.SampleCount, interval)
		}
		if err := w.Flush(); err != nil {
			return err
		}
	}
	if len(cases) > 0 {
		fmt.Fprintf(iostreams.IO.Out, "\nCases: %d\n", len(cases))
	}
	return nil
}

type compareOptions struct {
	Baseline string
}

func newCompareCmd(factory *cmdutil.Factory) *cobra.Command {
	options := &compareOptions{}
	cmd := &cobra.Command{
		Use:   "compare <candidate-run-id>",
		Short: "Compare a candidate run against a paired baseline",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			format, err := formatOptions(command)
			if err != nil {
				return err
			}
			if strings.TrimSpace(options.Baseline) == "" {
				return cmdutil.NewError(cmdutil.CodeInputMissingFlag, "--baseline is required")
			}
			client, err := factory.Client()
			if err != nil {
				return err
			}
			result, err := client.CompareEvaluationRuns(command.Context(), options.Baseline, args[0])
			if err != nil {
				return cmdutil.WrapHTTP(err, "compare evaluation runs")
			}
			if format.WantsJSON() {
				return format.Emit(iostreams.IO.Out, result, nil)
			}
			return renderComparison(result)
		},
	}
	cmd.Flags().StringVar(&options.Baseline, "baseline", "", "Baseline run ID (required)")
	cmdutil.AddFormatFlag(cmd, "baseline_run_id", "candidate_run_id", "gate", "metrics")
	cmdutil.SetAgentHelp(cmd, cmdutil.AgentHelp{
		UsedFor:       "compare paired case metrics for a candidate and baseline with confidence-aware gate evidence",
		RequiredFlags: []string{"<candidate-run-id> (positional)", "--baseline"},
		Examples:      []string{"weknora eval compare <candidate-run-id> --baseline <baseline-run-id>"},
		Output:        "envelope.data contains baseline_run_id, candidate_run_id, gate, and per-metric deltas with confidence intervals",
	})
	return cmd
}

func renderComparison(result *sdk.EvaluationRunComparison) error {
	fmt.Fprintf(iostreams.IO.Out, "Baseline:  %s\nCandidate: %s\nGate:      %s\n", result.BaselineRunID, result.CandidateRunID, result.Gate.Status)
	w := tabwriter.NewWriter(iostreams.IO.Out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "METRIC\tSTATUS\tCANDIDATE\tBASELINE\tDELTA\tREASON")
	for _, metric := range result.Metrics {
		baseline, candidate, regression := "n/a", "n/a", "n/a"
		if metric.BaselineValue != nil {
			baseline = fmt.Sprintf("%.6g", *metric.BaselineValue)
		}
		if metric.CandidateValue != nil {
			candidate = fmt.Sprintf("%.6g", *metric.CandidateValue)
		}
		if metric.Delta != nil {
			regression = fmt.Sprintf("%.6g", *metric.Delta)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", metric.MetricName, metric.GateStatus, candidate, baseline, regression, metric.Reason)
	}
	return w.Flush()
}

type gateOptions struct {
	FailOnInconclusive bool
}

func newGateCmd(factory *cmdutil.Factory) *cobra.Command {
	options := &gateOptions{}
	cmd := &cobra.Command{
		Use:   "gate <run-id>",
		Short: "Enforce the persisted, authoritative gate decision",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			format, err := formatOptions(command)
			if err != nil {
				return err
			}
			client, err := factory.Client()
			if err != nil {
				return err
			}
			detail, err := client.GetEvaluationRun(command.Context(), args[0])
			if err != nil {
				return cmdutil.WrapHTTP(err, "get evaluation gate")
			}
			result := struct {
				RunID string             `json:"run_id"`
				Gate  sdk.EvaluationGate `json:"gate"`
			}{RunID: args[0], Gate: detail.Gate}
			if format.WantsJSON() {
				if err := format.Emit(iostreams.IO.Out, result, nil); err != nil {
					return err
				}
			} else {
				fmt.Fprintf(iostreams.IO.Out, "Run:  %s\nGate: %s\n", args[0], detail.Gate.Status)
			}
			if detail.Gate.Status == sdk.EvaluationGateFail || (options.FailOnInconclusive && detail.Gate.Status == sdk.EvaluationGateInconclusive) {
				return cmdutil.NewError(cmdutil.CodeOperationFailed, "evaluation gate did not pass").WithSilent()
			}
			if detail.Gate.Status == sdk.EvaluationGateNotEvaluated {
				return cmdutil.NewError(cmdutil.CodeOperationFailed, "evaluation gate has not been evaluated").WithSilent()
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&options.FailOnInconclusive, "fail-on-inconclusive", false, "Return non-zero when evidence is insufficient")
	cmdutil.AddFormatFlag(cmd, "run_id", "gate")
	cmdutil.SetAgentHelp(cmd, cmdutil.AgentHelp{
		UsedFor:       "enforce the server-persisted authoritative quality-gate decision in CI",
		RequiredFlags: []string{"<run-id> (positional)"},
		Examples:      []string{"weknora eval gate <run-id>", "weknora eval gate <run-id> --fail-on-inconclusive"},
		Output:        "envelope.data contains run_id and gate; fail/inconclusive policy returns non-zero after emitting evidence",
	})
	return cmd
}

func newCancelCmd(factory *cmdutil.Factory) *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "cancel <run-id>",
		Short: "Request cooperative cancellation of a queued or running evaluation",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			format, err := formatOptions(command)
			if err != nil {
				return err
			}
			if handled, err := cmdutil.HandleDryRun(command, dryRun, cmdutil.DryRunPlan{
				Action: "eval.cancel",
				Args:   map[string]any{"run_id": args[0]},
			}); handled {
				return err
			}
			client, err := factory.Client()
			if err != nil {
				return err
			}
			run, err := client.CancelEvaluationRun(command.Context(), args[0])
			if err != nil {
				return cmdutil.WrapHTTP(err, "cancel evaluation run")
			}
			if format.WantsJSON() {
				return format.Emit(iostreams.IO.Out, run, nil)
			}
			fmt.Fprintf(iostreams.IO.Out, "Cancellation requested for %s (status: %s)\n", run.ID, run.Status)
			return nil
		},
	}
	cmdutil.AddFormatFlag(cmd, "id", "status", "cancel_requested_at")
	cmdutil.AddDryRunFlag(cmd, &dryRun)
	cmdutil.SetAgentHelp(cmd, cmdutil.AgentHelp{
		UsedFor:       "cooperatively stop a queued or running evaluation while preserving completed evidence",
		RequiredFlags: []string{"<run-id> (positional)"},
		Examples:      []string{"weknora eval cancel <run-id>", "weknora eval cancel <run-id> --dry-run"},
		Output:        "envelope.data is the run after its cancellation request is durably recorded",
	})
	return cmd
}

func validRunStatus(status string) bool {
	switch sdk.EvaluationRunStatus(status) {
	case sdk.EvaluationRunQueued, sdk.EvaluationRunPreparing, sdk.EvaluationRunRunning,
		sdk.EvaluationRunCancelling, sdk.EvaluationRunCancelled, sdk.EvaluationRunSucceeded, sdk.EvaluationRunFailed:
		return true
	default:
		return false
	}
}
