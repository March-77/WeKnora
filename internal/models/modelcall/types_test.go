package modelcall

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func TestPriceSnapshotEstimateUsesIntegerNanosAndCoverage(t *testing.T) {
	snapshot := PriceSnapshot{
		Version:  "v7",
		Currency: "USD",
		Rates: []PriceRate{
			{Meter: MeterRequest, UnitNanos: 5, PerUnits: 1},
			{Meter: MeterInputUncachedToken, UnitNanos: 100_000_000, PerUnits: 1_000_000},
			{Meter: MeterCacheReadToken, UnitNanos: 10_000_000, PerUnits: 1_000_000},
		},
	}
	event := Event{Descriptor: Descriptor{CallType: CallTypeChat}, Usage: Usage{PromptTokens: 1_000, CacheReadTokens: 400}}
	cost, coverage, err := snapshot.Estimate(event.Quantities())
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	// request=5, uncached=600*100 nanos, cache-read=400*10 nanos.
	if cost != 64_005 {
		t.Fatalf("cost=%d, want 64005", cost)
	}
	if coverage != PriceCoverageComplete {
		t.Fatalf("coverage=%s, want complete", coverage)
	}

	partial, coverage, err := (PriceSnapshot{
		Version: "v1", Currency: "USD",
		Rates: []PriceRate{{Meter: MeterRequest, UnitNanos: 1, PerUnits: 1}},
	}).Estimate(map[Meter]int64{MeterRequest: 1, MeterImage: 1})
	if err != nil || partial != 1 || coverage != PriceCoveragePartial {
		t.Fatalf("partial estimate=(%d,%s,%v)", partial, coverage, err)
	}
}

func TestEmbeddingQuantitiesDoNotPriceFullApplicationCacheHit(t *testing.T) {
	fullHit := Event{
		Descriptor: Descriptor{CallType: CallTypeEmbedding},
		Usage:      Usage{EmbeddingTokens: 0}, AppCacheHits: 3, AppCacheMisses: 0,
	}
	if quantities := fullHit.Quantities(); quantities[MeterRequest] != 0 || quantities[MeterEmbeddingToken] != 0 {
		t.Fatalf("full-hit quantities=%v", quantities)
	}
	zeroCost, coverage, err := (PriceSnapshot{
		Version: "v1", Currency: "USD",
		Rates: []PriceRate{{Meter: MeterRequest, UnitNanos: 5, PerUnits: 1}},
	}).Estimate(fullHit.Quantities())
	if err != nil || zeroCost != 0 || coverage != PriceCoverageComplete {
		t.Fatalf("full-hit estimate=(%d,%s,%v)", zeroCost, coverage, err)
	}
	partial := fullHit
	partial.AppCacheMisses = 1
	partial.Usage.EmbeddingTokens = 7
	if quantities := partial.Quantities(); quantities[MeterRequest] != 1 || quantities[MeterEmbeddingToken] != 7 {
		t.Fatalf("partial-hit quantities=%v", quantities)
	}
}

func TestPriceSnapshotRejectsInvalidAndOverflow(t *testing.T) {
	_, _, err := (PriceSnapshot{
		Version: "v", Currency: "USD",
		Rates: []PriceRate{{Meter: MeterRequest, UnitNanos: -1, PerUnits: 1}},
	}).Estimate(map[Meter]int64{MeterRequest: 1})
	if !errors.Is(err, ErrInvalidPrice) {
		t.Fatalf("err=%v, want ErrInvalidPrice", err)
	}

	_, _, err = (PriceSnapshot{
		Version: "v", Currency: "USD",
		Rates: []PriceRate{{Meter: MeterRequest, UnitNanos: math.MaxInt64, PerUnits: 1}},
	}).Estimate(map[Meter]int64{MeterRequest: 2})
	if !errors.Is(err, ErrCostOverflow) {
		t.Fatalf("err=%v, want ErrCostOverflow", err)
	}
}

func TestConfigFingerprintIsStableAndDoesNotExposeURLSecrets(t *testing.T) {
	identity := ConfigIdentity{
		Provider:      " OpenAI ",
		BaseURL:       "HTTPS://user:password@Example.COM/v1/?api_key=secret#fragment",
		Model:         "text-embedding-3-small",
		Dimensions:    1536,
		SemanticFlags: []string{"truncate=511", "normalization=identity-v1"},
	}
	first := identity.Fingerprint()
	identity.SemanticFlags[0], identity.SemanticFlags[1] = identity.SemanticFlags[1], identity.SemanticFlags[0]
	second := identity.Fingerprint()
	if first != second {
		t.Fatalf("fingerprint changed with flag order: %s != %s", first, second)
	}
	if len(first) != 64 {
		t.Fatalf("fingerprint length=%d", len(first))
	}
	for _, secret := range []string{"password", "api_key", "secret", "example.com"} {
		if strings.Contains(first, secret) {
			t.Fatalf("fingerprint leaked %q", secret)
		}
	}
}
