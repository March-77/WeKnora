// Package wikiab provides a provider-neutral A/B harness for Wiki prompt-cache
// experiments. Both variants use ChatStream, so TTFT is measured on the same
// interface. Cache hits are accepted only from provider-reported usage.
package wikiab

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/Tencent/WeKnora/internal/types"
)

type Variant struct {
	Name              string
	CaseKey           string
	PrefixFingerprint string
	Messages          []chat.Message
	Options           *chat.ChatOptions
}

type Measurement = types.WikiPromptCacheMeasurement
type VariantSummary = types.WikiPromptCacheVariantSummary
type Report = types.WikiPromptCacheExperimentReport

type PairedCase struct {
	CaseKey              string
	LegacyRenderedPrompt string
	PageLocal            string
}

type ExperimentConfig struct {
	Repetitions int
	Price       modelcall.PriceSnapshot
}

func Run(ctx context.Context, model chat.Chat, variants []Variant, repetitions int) (Report, error) {
	return RunWithConfig(ctx, model, variants, ExperimentConfig{Repetitions: repetitions})
}

func RunWithConfig(ctx context.Context, model chat.Chat, variants []Variant, config ExperimentConfig) (Report, error) {
	if model == nil || len(variants) < 2 || config.Repetitions < 2 {
		return Report{}, errors.New("wiki A/B requires a model, two variants, and at least two repetitions")
	}
	report := Report{
		ModelID: model.GetModelID(), PriceVersion: config.Price.Version, Currency: config.Price.Currency,
		Repetitions: config.Repetitions, CaseCount: 1, StartedAt: time.Now().UTC(),
		Measurements: make([]Measurement, 0, len(variants)*config.Repetitions),
	}
	// Alternate order to avoid systematically giving one variant every warm
	// position while preserving deterministic, reproducible scheduling.
	for repetition := 0; repetition < config.Repetitions; repetition++ {
		for position := range variants {
			index := position
			if repetition%2 == 1 {
				index = len(variants) - 1 - position
			}
			measurement, err := measure(ctx, model, variants[index], repetition, config.Price)
			if err != nil {
				return report, err
			}
			report.Measurements = append(report.Measurements, measurement)
		}
	}
	finalize(&report)
	report.CompletedAt = time.Now().UTC()
	return report, nil
}

// RunPairedWithConfig executes a fixed set of page cases against both prompt
// orderings. The stable variant shares systemRules+sharedContext across every
// case while each legacy prompt and pageLocal payload remains page-specific.
// Variant order alternates deterministically to avoid one side always owning
// the first cold request in a pair.
func RunPairedWithConfig(
	ctx context.Context,
	model chat.Chat,
	systemRules, sharedContext string,
	cases []PairedCase,
	options *chat.ChatOptions,
	config ExperimentConfig,
) (Report, error) {
	if model == nil || len(cases) < 2 || config.Repetitions < 2 {
		return Report{}, errors.New("wiki paired A/B requires a model, at least two cases, and at least two repetitions")
	}
	report := Report{
		ModelID: model.GetModelID(), PriceVersion: config.Price.Version, Currency: config.Price.Currency,
		Repetitions: config.Repetitions, CaseCount: len(cases), StartedAt: time.Now().UTC(),
		Measurements: make([]Measurement, 0, len(cases)*config.Repetitions*2),
	}
	for repetition := 0; repetition < config.Repetitions; repetition++ {
		for caseIndex, item := range cases {
			variants := []Variant{
				LegacyVariant(item.LegacyRenderedPrompt, options),
				StablePrefixVariant(systemRules, sharedContext, item.PageLocal, options),
			}
			for index := range variants {
				variants[index].CaseKey = item.CaseKey
			}
			if (repetition+caseIndex)%2 == 1 {
				variants[0], variants[1] = variants[1], variants[0]
			}
			for _, variant := range variants {
				measurement, err := measure(ctx, model, variant, repetition, config.Price)
				if err != nil {
					return report, err
				}
				report.Measurements = append(report.Measurements, measurement)
			}
		}
	}
	finalize(&report)
	report.CompletedAt = time.Now().UTC()
	return report, nil
}

func measure(
	ctx context.Context, model chat.Chat, variant Variant, repetition int, price modelcall.PriceSnapshot,
) (Measurement, error) {
	started := time.Now()
	prefix := variant.PrefixFingerprint
	if prefix == "" {
		prefix = chat.PromptPrefixFingerprint(variant.Messages, variant.Options)
	}
	modelCtx := types.WithLLMCallMetadata(ctx, "wiki_prompt_cache_ab_"+variant.Name, prefix)
	stream, err := model.ChatStream(modelCtx, variant.Messages, variant.Options)
	if err != nil {
		return Measurement{}, err
	}
	if stream == nil {
		return Measurement{}, errors.New("wiki A/B model returned nil stream")
	}
	measurement := Measurement{
		CaseKey: variant.CaseKey, Variant: variant.Name, Repetition: repetition,
		PrefixFingerprint: prefix, CostStatus: "unpriced",
	}
	var usage *types.TokenUsage
	var first time.Duration
	streamFailed := false
	var answer strings.Builder
	for response := range stream {
		if response.ResponseType == types.ResponseTypeError {
			streamFailed = true
		}
		if first == 0 && response.Content != "" {
			first = time.Since(started)
		}
		if response.Usage != nil {
			usage = response.Usage
		}
		answer.WriteString(response.Content)
		if response.FinishReason != "" {
			measurement.FinishReason = response.FinishReason
		}
	}
	measurement.GeneratedAnswer = answer.String()
	if streamFailed {
		return Measurement{}, errors.New("wiki A/B model stream reported an error")
	}
	measurement.DurationMS = time.Since(started).Milliseconds()
	if first > 0 {
		value := first.Milliseconds()
		measurement.FirstTokenMS = &value
	}
	if usage == nil {
		measurement.CacheStatus = types.PromptCacheStatusUnreported
		return measurement, nil
	}
	measurement.UsageReported = true
	measurement.PromptTokens = usage.PromptTokens
	measurement.CompletionTokens = usage.CompletionTokens
	measurement.CacheReadTokens = usage.CacheReadTokens
	measurement.CacheWriteTokens = usage.CacheWriteTokens
	measurement.CacheStatus = usage.CacheStatus
	event := modelcall.Event{Descriptor: modelcall.Descriptor{CallType: modelcall.CallTypeChat}, Usage: modelcall.Usage{
		PromptTokens: int64(usage.PromptTokens), CompletionTokens: int64(usage.CompletionTokens),
		CacheReadTokens: int64(usage.CacheReadTokens), CacheWriteTokens: int64(usage.CacheWriteTokens),
	}}
	if cost, coverage, estimateErr := price.Estimate(event.Quantities()); estimateErr == nil && coverage != modelcall.PriceCoverageUnpriced {
		measurement.EstimatedCostNanos = &cost
		measurement.CostStatus = string(coverage)
	}
	return measurement, nil
}

func summarize(measurements []Measurement) []VariantSummary {
	byVariant := map[string][]Measurement{}
	for _, measurement := range measurements {
		byVariant[measurement.Variant] = append(byVariant[measurement.Variant], measurement)
	}
	names := make([]string, 0, len(byVariant))
	for name := range byVariant {
		names = append(names, name)
	}
	sort.Strings(names)
	result := make([]VariantSummary, 0, len(names))
	for _, name := range names {
		summary := VariantSummary{Variant: name, Runs: len(byVariant[name])}
		prefixes := map[string]struct{}{}
		firstTokenCount, firstTokenTotal := 0, int64(0)
		for _, measurement := range byVariant[name] {
			prefixes[measurement.PrefixFingerprint] = struct{}{}
			summary.CacheReadTokens += int64(measurement.CacheReadTokens)
			summary.CacheWriteTokens += int64(measurement.CacheWriteTokens)
			summary.AverageDurationMS += float64(measurement.DurationMS)
			if measurement.FirstTokenMS != nil {
				firstTokenCount++
				firstTokenTotal += *measurement.FirstTokenMS
			}
			switch measurement.CacheStatus {
			case types.PromptCacheStatusHit:
				summary.ProviderCacheHits++
				summary.ProviderCacheKnown++
			case types.PromptCacheStatusMiss:
				summary.ProviderCacheKnown++
			}
			if measurement.EstimatedCostNanos != nil {
				summary.EstimatedCostNanos += *measurement.EstimatedCostNanos
				summary.PricedMeasurements++
			}
		}
		summary.UniquePrefixes = len(prefixes)
		summary.AverageDurationMS /= float64(summary.Runs)
		if firstTokenCount > 0 {
			value := float64(firstTokenTotal) / float64(firstTokenCount)
			summary.AverageFirstTokenMS = &value
		}
		if summary.ProviderCacheKnown > 0 {
			value := float64(summary.ProviderCacheHits) / float64(summary.ProviderCacheKnown)
			summary.CacheHitRate = &value
		}
		result = append(result, summary)
	}
	return result
}

func finalize(report *Report) {
	report.TotalCalls = len(report.Measurements)
	report.Variants = summarize(report.Measurements)
	known, hits := 0, 0
	for _, summary := range report.Variants {
		known += summary.ProviderCacheKnown
		hits += summary.ProviderCacheHits
	}
	if known > 0 {
		rate := float64(hits) / float64(known)
		report.CacheHitRate = &rate
	}
	if len(report.Variants) == 2 && report.Variants[0].CacheHitRate != nil && report.Variants[1].CacheHitRate != nil {
		delta := (*report.Variants[1].CacheHitRate - *report.Variants[0].CacheHitRate) * 100
		report.CacheHitRateDeltaPP = &delta
		report.Conclusion = "provider-reported A/B cache comparison available"
	} else {
		report.Conclusion = "inconclusive: provider did not report cache accounting for both variants"
	}
}

// StablePrefixVariant mirrors production Wiki page updates: invariant policy
// lives in system, shared source context leads the user message, and page-local
// fields follow. This maximizes byte-identical prefix length across a batch.
func StablePrefixVariant(systemRules, sharedContext, pageLocal string, options *chat.ChatOptions) Variant {
	return Variant{Name: "stable_prefix", PrefixFingerprint: chat.FingerprintPromptPrefix(systemRules, sharedContext), Messages: []chat.Message{
		{Role: "system", Content: systemRules},
		{Role: "user", Content: sharedContext + pageLocal},
	}, Options: options}
}

func LegacyVariant(legacyRenderedPrompt string, options *chat.ChatOptions) Variant {
	return Variant{
		Name: "legacy_monolith", PrefixFingerprint: chat.FingerprintPromptPrefix(legacyRenderedPrompt),
		Messages: []chat.Message{{Role: "user", Content: legacyRenderedPrompt}}, Options: options,
	}
}
