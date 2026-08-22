// Command wiki-prompt-cache-fixture renders the frozen legacy template and
// current stable-prefix template against the same deterministic page set.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/template"

	"github.com/Tencent/WeKnora/internal/agent"
	"github.com/Tencent/WeKnora/internal/evalops/wikiab"
	"github.com/Tencent/WeKnora/internal/types"
)

type page struct {
	Key, Slug, Title, NewContent string
}

func main() {
	modelID := flag.String("model", "", "tenant-scoped saved chat model ID")
	repetitions := flag.Int("repetitions", 3, "paired repetitions (2..10)")
	flag.Parse()
	if strings.TrimSpace(*modelID) == "" {
		fmt.Fprintln(os.Stderr, "--model is required")
		os.Exit(2)
	}
	request, err := renderRequest(*modelID, *repetitions)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(request); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func renderRequest(modelID string, repetitions int) (*types.WikiPromptCacheExperimentRequest, error) {
	const sharedSource = `<document><title>EvalOps implementation notes</title><context>Engineering evidence for reproducible RAG evaluation and confidence-aware quality gates.</context></document>`
	pages := []page{
		{Key: "evalops", Slug: "concept/evalops", Title: "EvalOps", NewContent: "EvalOps persists immutable benchmark inputs, stage attempts, metrics, and provenance. The same CLI runs locally and in CI."},
		{Key: "quality-gate", Slug: "concept/quality-gate", Title: "Quality Gate", NewContent: "A quality gate combines absolute thresholds with paired bootstrap regression evidence. Insufficient samples remain inconclusive."},
		{Key: "model-ledger", Slug: "concept/model-call-ledger", Title: "Model Call Ledger", NewContent: "The model call ledger records payload-free usage, provider cache accounting, latency, outcomes, and immutable price snapshots."},
	}
	legacyTemplate, err := template.New("legacy").Parse(wikiab.LegacyWikiPageModifyPrompt)
	if err != nil {
		return nil, fmt.Errorf("parse frozen legacy template: %w", err)
	}
	stableTemplate, err := template.New("stable").Parse(agent.WikiPageModifyUserPrompt)
	if err != nil {
		return nil, fmt.Errorf("parse stable template: %w", err)
	}
	request := &types.WikiPromptCacheExperimentRequest{
		ModelID: modelID, SystemRules: agent.WikiPageModifySystemPrompt,
		Repetitions: repetitions, Temperature: 0, Seed: 2026, MaxTokens: 768,
		Cases: make([]types.WikiPromptCacheExperimentCase, 0, len(pages)),
	}
	for _, item := range pages {
		values := map[string]any{
			"PageSlug": item.Slug, "PageTitle": item.Title, "PageType": "concept",
			"ExistingContent": "(New page)", "HasAdditions": true,
			"SharedSourceContexts": sharedSource, "NewContent": item.NewContent,
			"AvailableSlugs": "concept/evalops, concept/quality-gate, concept/model-call-ledger",
			"Language":       "English",
		}
		legacy, err := execute(legacyTemplate, values)
		if err != nil {
			return nil, fmt.Errorf("render legacy case %s: %w", item.Key, err)
		}
		stable, err := execute(stableTemplate, values)
		if err != nil {
			return nil, fmt.Errorf("render stable case %s: %w", item.Key, err)
		}
		marker := "\n<page_metadata>\n"
		index := strings.Index(stable, marker)
		if index < 0 {
			return nil, fmt.Errorf("stable case %s has no page boundary", item.Key)
		}
		prefix, local := stable[:index], stable[index:]
		if request.SharedContext == "" {
			request.SharedContext = prefix
		} else if request.SharedContext != prefix {
			return nil, fmt.Errorf("stable shared prefix changed for case %s", item.Key)
		}
		request.Cases = append(request.Cases, types.WikiPromptCacheExperimentCase{
			CaseKey: item.Key, LegacyRenderedPrompt: legacy, PageLocal: local,
		})
	}
	return request, nil
}

func execute(tmpl *template.Template, values map[string]any) (string, error) {
	var output bytes.Buffer
	if err := tmpl.Execute(&output, values); err != nil {
		return "", err
	}
	return output.String(), nil
}
