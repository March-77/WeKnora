package wikiab

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/Tencent/WeKnora/internal/types"
)

func TestFrozenLegacyWikiPromptHash(t *testing.T) {
	digest := sha256.Sum256([]byte(LegacyWikiPageModifyPrompt))
	if got := hex.EncodeToString(digest[:]); got != LegacyWikiPageModifyPromptSHA256 {
		t.Fatalf("legacy prompt changed: got %s want %s", got, LegacyWikiPageModifyPromptSHA256)
	}
}

type fakeStreamChat struct{ calls int }

func (f *fakeStreamChat) Chat(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
	return nil, nil
}
func (f *fakeStreamChat) GetModelName() string { return "fake" }
func (f *fakeStreamChat) GetModelID() string   { return "fake" }
func (f *fakeStreamChat) ChatStream(_ context.Context, _ []chat.Message, _ *chat.ChatOptions) (<-chan types.StreamResponse, error) {
	f.calls++
	channel := make(chan types.StreamResponse, 2)
	status := types.PromptCacheStatusMiss
	read := 0
	if f.calls > 2 {
		status = types.PromptCacheStatusHit
		read = 80
	}
	channel <- types.StreamResponse{Content: "token", Usage: &types.TokenUsage{PromptTokens: 100, CacheReadTokens: read, CacheStatus: status, CacheReported: true}}
	close(channel)
	return channel, nil
}
func TestRunUsesReportedCacheEvidence(t *testing.T) {
	model := &fakeStreamChat{}
	report, err := Run(context.Background(), model, []Variant{LegacyVariant("legacy", nil), StablePrefixVariant("rules", "shared", "page", nil)}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if report.CacheHitRate == nil || *report.CacheHitRate != .5 {
		t.Fatalf("report=%+v", report)
	}
	if report.Conclusion == "" {
		t.Fatal("missing conclusion")
	}
}
func TestRunIsInconclusiveWithoutProviderUsage(t *testing.T) {
	model := &unreportedChat{}
	report, err := Run(context.Background(), model, []Variant{LegacyVariant("a", nil), LegacyVariant("b", nil)}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if report.CacheHitRate != nil || !strings.HasPrefix(report.Conclusion, "inconclusive") {
		t.Fatalf("report=%+v", report)
	}
}

func TestRunRejectsStreamErrorEvent(t *testing.T) {
	_, err := Run(context.Background(), &streamErrorChat{}, []Variant{
		LegacyVariant("a", nil), StablePrefixVariant("rules", "shared", "page", nil),
	}, 2)
	if err == nil {
		t.Fatal("stream error event must fail the experiment")
	}
}

func TestRunReportsPerVariantDeltaAndCost(t *testing.T) {
	report, err := RunWithConfig(context.Background(), &variantAwareChat{}, []Variant{
		LegacyVariant("legacy", nil), StablePrefixVariant("rules", "shared", "page", nil),
	}, ExperimentConfig{Repetitions: 2, Price: modelcall.PriceSnapshot{
		Version: "test-v1", Currency: "USD",
		Rates: []modelcall.PriceRate{{Meter: modelcall.MeterRequest, UnitNanos: 5, PerUnits: 1}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if report.CacheHitRateDeltaPP == nil || *report.CacheHitRateDeltaPP != 100 {
		t.Fatalf("delta=%v report=%+v", report.CacheHitRateDeltaPP, report)
	}
	if len(report.Variants) != 2 || report.Variants[1].Variant != "stable_prefix" || report.Variants[1].EstimatedCostNanos != 10 {
		t.Fatalf("variant summaries=%+v", report.Variants)
	}
}

func TestRunPairedUsesOneStablePrefixAcrossFixedPageSet(t *testing.T) {
	report, err := RunPairedWithConfig(context.Background(), &variantAwareChat{}, "rules", "shared", []PairedCase{
		{CaseKey: "a", LegacyRenderedPrompt: "legacy-a-shared", PageLocal: "page-a"},
		{CaseKey: "b", LegacyRenderedPrompt: "legacy-b-shared", PageLocal: "page-b"},
	}, nil, ExperimentConfig{Repetitions: 2})
	if err != nil {
		t.Fatal(err)
	}
	if report.CaseCount != 2 || report.Repetitions != 2 || len(report.Measurements) != 8 {
		t.Fatalf("unexpected paired report: %+v", report)
	}
	if len(report.Variants) != 2 || report.Variants[0].Variant != "legacy_monolith" || report.Variants[0].UniquePrefixes != 2 {
		t.Fatalf("legacy prefix evidence=%+v", report.Variants)
	}
	if report.Variants[1].Variant != "stable_prefix" || report.Variants[1].UniquePrefixes != 1 {
		t.Fatalf("stable prefix evidence=%+v", report.Variants)
	}
	for _, measurement := range report.Measurements {
		if measurement.GeneratedAnswer != "token" {
			t.Fatalf("raw answer evidence missing: %+v", measurement)
		}
		if measurement.CaseKey == "" || len(measurement.PrefixFingerprint) != 16 {
			t.Fatalf("measurement lacks bounded evidence: %+v", measurement)
		}
	}
}

type unreportedChat struct{ fakeStreamChat }

func (*unreportedChat) ChatStream(context.Context, []chat.Message, *chat.ChatOptions) (<-chan types.StreamResponse, error) {
	channel := make(chan types.StreamResponse, 1)
	channel <- types.StreamResponse{Content: "token"}
	close(channel)
	return channel, nil
}

type streamErrorChat struct{ fakeStreamChat }

func (*streamErrorChat) ChatStream(context.Context, []chat.Message, *chat.ChatOptions) (<-chan types.StreamResponse, error) {
	channel := make(chan types.StreamResponse, 1)
	channel <- types.StreamResponse{ResponseType: types.ResponseTypeError}
	close(channel)
	return channel, nil
}

type variantAwareChat struct{ fakeStreamChat }

func (*variantAwareChat) ChatStream(_ context.Context, messages []chat.Message, _ *chat.ChatOptions) (<-chan types.StreamResponse, error) {
	status := types.PromptCacheStatusMiss
	cacheRead := 0
	if len(messages) > 0 && messages[0].Role == "system" {
		status, cacheRead = types.PromptCacheStatusHit, 80
	}
	channel := make(chan types.StreamResponse, 1)
	channel <- types.StreamResponse{Content: "token", Usage: &types.TokenUsage{
		PromptTokens: 100, CompletionTokens: 10, CacheReadTokens: cacheRead,
		CacheStatus: status, CacheReported: true,
	}}
	close(channel)
	return channel, nil
}
