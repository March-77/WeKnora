package evalcmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/Tencent/WeKnora/cli/internal/cmdutil"
	"github.com/Tencent/WeKnora/cli/internal/iostreams"
	sdk "github.com/Tencent/WeKnora/client"
)

const maxWikiABRequestBytes = 4 << 20

type wikiCacheABOptions struct {
	RequestPath string
	OutputPath  string
}

func newWikiCacheABCmd(factory *cmdutil.Factory) *cobra.Command {
	options := &wikiCacheABOptions{}
	cmd := &cobra.Command{
		Use:   "wiki-cache-ab",
		Short: "Run a fixed-page-set Wiki prompt-cache A/B experiment",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			format, err := formatOptions(command)
			if err != nil {
				return err
			}
			request, err := loadWikiCacheABRequest(options.RequestPath)
			if err != nil {
				return cmdutil.Wrapf(cmdutil.CodeInputInvalidArgument, err, "load wiki prompt-cache experiment request")
			}
			api, err := factory.Client()
			if err != nil {
				return err
			}
			report, err := api.RunWikiPromptCacheExperiment(command.Context(), request)
			if err != nil {
				return cmdutil.WrapHTTP(err, "run wiki prompt-cache experiment")
			}
			if strings.TrimSpace(options.OutputPath) != "" {
				encoded, marshalErr := json.MarshalIndent(report, "", "  ")
				if marshalErr != nil {
					return cmdutil.Wrapf(cmdutil.CodeOperationFailed, marshalErr, "encode wiki prompt-cache report")
				}
				absolute, pathErr := filepath.Abs(options.OutputPath)
				if pathErr != nil {
					return cmdutil.Wrapf(cmdutil.CodeLocalFileIO, pathErr, "resolve report output path")
				}
				if mkdirErr := os.MkdirAll(filepath.Dir(absolute), 0o700); mkdirErr != nil {
					return cmdutil.Wrapf(cmdutil.CodeLocalFileIO, mkdirErr, "create report output directory")
				}
				if writeErr := atomicWrite(absolute, append(encoded, '\n'), 0o600); writeErr != nil {
					return cmdutil.Wrapf(cmdutil.CodeLocalFileIO, writeErr, "write wiki prompt-cache report")
				}
				if !format.WantsJSON() {
					fmt.Fprintf(iostreams.IO.Out, "Wiki prompt-cache A/B report written to %s\n", absolute)
					return renderWikiCacheABSummary(report)
				}
			}
			if format.WantsJSON() {
				return format.Emit(iostreams.IO.Out, report, nil)
			}
			return renderWikiCacheABSummary(report)
		},
	}
	cmd.Flags().StringVar(&options.RequestPath, "request", "", "Strict JSON experiment request file (required)")
	cmd.Flags().StringVarP(&options.OutputPath, "output", "o", "", "Atomically write the raw JSON report to this path")
	_ = cmd.MarkFlagRequired("request")
	cmdutil.AddFormatFlag(cmd, "model_id", "repetitions", "case_count", "variants", "measurements", "conclusion")
	cmdutil.SetAgentHelp(cmd, cmdutil.AgentHelp{
		UsedFor:       "run the legacy-vs-stable Wiki prompt ordering on an identical fixed page set using provider-reported cache evidence",
		RequiredFlags: []string{"--request"},
		Examples:      []string{"weknora eval wiki-cache-ab --request wiki-cache-ab.json --output artifacts/wiki-cache-ab.json"},
		Output:        "envelope.data contains raw per-case measurements and per-variant cache, TTFT, latency, cost, and prefix statistics",
	})
	return cmd
}

func loadWikiCacheABRequest(path string) (*sdk.WikiPromptCacheExperimentRequest, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("--request is required")
	}
	data, err := readRegularFile(path, maxWikiABRequestBytes)
	if err != nil {
		return nil, err
	}
	var request sdk.WikiPromptCacheExperimentRequest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return nil, fmt.Errorf("decode strict JSON: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("request must contain exactly one JSON object")
		}
		return nil, fmt.Errorf("decode trailing JSON: %w", err)
	}
	if strings.TrimSpace(request.ModelID) == "" || strings.TrimSpace(request.SystemRules) == "" || strings.TrimSpace(request.SharedContext) == "" {
		return nil, fmt.Errorf("model_id, system_rules, and shared_context are required")
	}
	if request.Repetitions < 2 || request.Repetitions > 10 || len(request.Cases) < 2 || len(request.Cases) > 25 {
		return nil, fmt.Errorf("request requires 2..25 cases and 2..10 repetitions")
	}
	seen := make(map[string]struct{}, len(request.Cases))
	for index, item := range request.Cases {
		key := strings.TrimSpace(item.CaseKey)
		if key == "" || strings.TrimSpace(item.LegacyRenderedPrompt) == "" || strings.TrimSpace(item.PageLocal) == "" {
			return nil, fmt.Errorf("cases[%d] requires case_key, legacy_rendered_prompt, and page_local", index)
		}
		if _, duplicate := seen[key]; duplicate {
			return nil, fmt.Errorf("duplicate case_key %q", key)
		}
		seen[key] = struct{}{}
	}
	return &request, nil
}

func renderWikiCacheABSummary(report *sdk.WikiPromptCacheExperimentReport) error {
	fmt.Fprintf(iostreams.IO.Out, "Model: %s\nCases: %d\nRepetitions: %d\nConclusion: %s\n", report.ModelID, report.CaseCount, report.Repetitions, report.Conclusion)
	w := tabwriter.NewWriter(iostreams.IO.Out, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(w, "VARIANT\tRUNS\tPREFIXES\tCACHE HITS/KNOWN\tCACHE READ TOKENS\tAVG TTFT MS\tCOST NANOS"); err != nil {
		return err
	}
	for _, variant := range report.Variants {
		ttft := "n/a"
		if variant.AverageFirstTokenMS != nil {
			ttft = fmt.Sprintf("%.2f", *variant.AverageFirstTokenMS)
		}
		if _, err := fmt.Fprintf(w, "%s\t%d\t%d\t%d/%d\t%d\t%s\t%d\n", variant.Variant, variant.Runs, variant.UniquePrefixes, variant.ProviderCacheHits, variant.ProviderCacheKnown, variant.CacheReadTokens, ttft, variant.EstimatedCostNanos); err != nil {
			return err
		}
	}
	return w.Flush()
}
