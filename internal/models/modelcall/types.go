// Package modelcall defines the provider-neutral, payload-free event contract
// used by model clients and the EvalOps persistence layer.  It deliberately
// contains no prompt, document, image, audio, response, or credential fields:
// callers can account for a model invocation without creating a second copy of
// sensitive model traffic.
package modelcall

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math"
	"math/big"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Recorder is fail-open for ordinary traffic. Evaluation implementations may
// persist synchronously and flag incomplete evidence through the context.
type Recorder interface {
	Record(ctx context.Context, event Event)
}

// RecorderFunc adapts a function to Recorder and is convenient in wrappers and
// tests.
type RecorderFunc func(context.Context, Event)

func (f RecorderFunc) Record(ctx context.Context, event Event) {
	if f != nil {
		f(ctx, event)
	}
}

// CallType identifies the logical model interface, not a provider endpoint.
type CallType string

const (
	CallTypeChat      CallType = "chat"
	CallTypeEmbedding CallType = "embedding"
	CallTypeRerank    CallType = "rerank"
	CallTypeVLM       CallType = "vlm"
	CallTypeASR       CallType = "asr"
)

// UsageSource keeps estimates and unavailable usage from being presented as
// provider-reported billing data.
type UsageSource string

const (
	UsageSourceReported  UsageSource = "reported"
	UsageSourceEstimated UsageSource = "estimated"
	UsageSourceUnknown   UsageSource = "unknown"
)

// CacheStatus is provider prompt-cache status. Application embedding-cache
// hits/misses are separate counters on Event because a batch can partially hit.
type CacheStatus string

const (
	CacheStatusUnsupported CacheStatus = "unsupported"
	CacheStatusUnreported  CacheStatus = "unreported"
	CacheStatusMiss        CacheStatus = "miss"
	CacheStatusHit         CacheStatus = "hit"
)

type Outcome string

const (
	OutcomeSuccess  Outcome = "success"
	OutcomeError    Outcome = "error"
	OutcomeCanceled Outcome = "canceled"
)

// Descriptor contains only bounded model identity and non-secret fingerprints.
// ModelOwnerTenantID is distinct from the active tenant charged for a call.
type Descriptor struct {
	CallType           CallType
	Provider           string
	ModelID            string
	ModelName          string
	ModelOwnerTenantID uint64
	ConfigFingerprint  string
}

// Usage contains provider-reported or explicitly estimated quantities.
type Usage struct {
	PromptTokens     int64
	CompletionTokens int64
	TotalTokens      int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	CacheMissTokens  int64
	EmbeddingTokens  int64
	Source           UsageSource
	ProviderCache    CacheStatus
}

// Event is one completed logical model call. ErrorType must be a normalized
// class such as "timeout" or "upstream_429", never an upstream response body.
type Event struct {
	ProviderRequests int64
	Descriptor
	RequestID         string
	RunID             string
	CaseID            string
	SessionID         string
	TraceID           string
	Purpose           string
	PrefixFingerprint string

	InputItems  int64
	InputBytes  int64
	ImageCount  int64
	AudioMillis int64

	Usage Usage

	AppCacheHits         int64
	AppCacheMisses       int64
	AppCacheBytesRead    int64
	AppCacheBytesWritten int64

	StartedAt     time.Time
	Duration      time.Duration
	FirstToken    time.Duration
	HasFirstToken bool
	Outcome       Outcome
	StatusCode    int
	HasStatusCode bool
	ErrorType     string

	Price PriceSnapshot
}

// Meter names one independently priced quantity.
type Meter string

const (
	MeterRequest            Meter = "request"
	MeterInputUncachedToken Meter = "input_uncached_token"
	MeterOutputToken        Meter = "output_token"
	MeterCacheReadToken     Meter = "cache_read_token"
	MeterCacheWriteToken    Meter = "cache_write_token"
	MeterEmbeddingToken     Meter = "embedding_input_token"
	MeterRerankItem         Meter = "rerank_item"
	MeterImage              Meter = "image"
	MeterAudioSecond        Meter = "audio_second"
)

// PriceRate uses integer nanos per PerUnits. For example, USD 0.10 per
// 1,000,000 tokens is UnitNanos=100,000,000 and PerUnits=1,000,000.
type PriceRate struct {
	Meter     Meter `json:"meter"`
	UnitNanos int64 `json:"unit_nanos"`
	PerUnits  int64 `json:"per_units"`
}

// PriceSnapshot is immutable call-time pricing. Version must identify the
// source version; reports never join mutable current prices onto historical
// calls.
type PriceSnapshot struct {
	Version  string      `json:"version"`
	Currency string      `json:"currency"`
	Rates    []PriceRate `json:"rates"`
}

type PriceCoverage string

const (
	PriceCoverageUnpriced PriceCoverage = "unpriced"
	PriceCoveragePartial  PriceCoverage = "partial"
	PriceCoverageComplete PriceCoverage = "complete"
)

var (
	ErrInvalidPrice = errors.New("invalid model price snapshot")
	ErrCostOverflow = errors.New("model call cost overflows int64 nanos")
)

// Clone ensures a caller cannot mutate a queued snapshot after Record returns.
func (p PriceSnapshot) Clone() PriceSnapshot {
	clone := p
	clone.Rates = append([]PriceRate(nil), p.Rates...)
	return clone
}

// Estimate calculates call cost with integer arithmetic. Missing meters yield
// partial coverage; a snapshot without any usable rate is unpriced. Fractions
// smaller than one nano are rounded up so non-zero use never disappears.
func (p PriceSnapshot) Estimate(quantities map[Meter]int64) (int64, PriceCoverage, error) {
	if strings.TrimSpace(p.Version) == "" || strings.TrimSpace(p.Currency) == "" || len(p.Rates) == 0 {
		return 0, PriceCoverageUnpriced, nil
	}
	rates := make(map[Meter]PriceRate, len(p.Rates))
	for _, rate := range p.Rates {
		if rate.Meter == "" || rate.UnitNanos < 0 || rate.PerUnits <= 0 {
			return 0, PriceCoverageUnpriced, ErrInvalidPrice
		}
		if _, duplicate := rates[rate.Meter]; duplicate {
			return 0, PriceCoverageUnpriced, ErrInvalidPrice
		}
		rates[rate.Meter] = rate
	}

	total := big.NewInt(0)
	missing := false
	priced := false
	positive := false
	meters := make([]string, 0, len(quantities))
	for meter := range quantities {
		meters = append(meters, string(meter))
	}
	sort.Strings(meters)
	for _, rawMeter := range meters {
		meter := Meter(rawMeter)
		quantity := quantities[meter]
		if quantity < 0 {
			return 0, PriceCoverageUnpriced, ErrInvalidPrice
		}
		if quantity == 0 {
			continue
		}
		positive = true
		rate, ok := rates[meter]
		if !ok {
			missing = true
			continue
		}
		priced = true
		numerator := new(big.Int).Mul(big.NewInt(quantity), big.NewInt(rate.UnitNanos))
		denominator := big.NewInt(rate.PerUnits)
		quotient, remainder := new(big.Int), new(big.Int)
		quotient.QuoRem(numerator, denominator, remainder)
		if remainder.Sign() > 0 {
			quotient.Add(quotient, big.NewInt(1))
		}
		total.Add(total, quotient)
		if !total.IsInt64() || total.Int64() < 0 {
			return 0, PriceCoverageUnpriced, ErrCostOverflow
		}
	}
	// A valid snapshot applied to a call with no upstream billable quantity is
	// a complete zero-cost estimate, not an unknown/unpriced call. This is the
	// expected outcome for a full application embedding-cache hit.
	if !positive {
		return 0, PriceCoverageComplete, nil
	}
	if !priced {
		return 0, PriceCoverageUnpriced, nil
	}
	if missing {
		return total.Int64(), PriceCoveragePartial, nil
	}
	return total.Int64(), PriceCoverageComplete, nil
}

// Quantities derives price meters without double-counting provider prompt
// cache tokens. Unknown cache accounting naturally charges all prompt tokens at
// the uncached rate.
func (e Event) Quantities() map[Meter]int64 {
	uncached := e.Usage.PromptTokens - e.Usage.CacheReadTokens - e.Usage.CacheWriteTokens
	if uncached < 0 {
		uncached = 0
	}
	requestCount := int64(1)
	if e.ProviderRequests > 0 {
		requestCount = e.ProviderRequests
	}
	// An embedding ledger row represents the application-level call so cache
	// evidence remains visible. When that call was a complete application-cache
	// hit, no provider request occurred and request-based pricing must be zero.
	if e.CallType == CallTypeEmbedding && e.AppCacheHits+e.AppCacheMisses > 0 && e.AppCacheMisses == 0 {
		requestCount = 0
	}
	quantities := map[Meter]int64{MeterRequest: requestCount}
	switch e.CallType {
	case CallTypeChat:
		quantities[MeterInputUncachedToken] = uncached
		quantities[MeterOutputToken] = max64(0, e.Usage.CompletionTokens)
		quantities[MeterCacheReadToken] = max64(0, e.Usage.CacheReadTokens)
		quantities[MeterCacheWriteToken] = max64(0, e.Usage.CacheWriteTokens)
	case CallTypeEmbedding:
		quantities[MeterEmbeddingToken] = max64(0, e.Usage.EmbeddingTokens)
	case CallTypeRerank:
		quantities[MeterRerankItem] = max64(0, e.InputItems)
	case CallTypeVLM:
		quantities[MeterInputUncachedToken] = uncached
		quantities[MeterOutputToken] = max64(0, e.Usage.CompletionTokens)
		quantities[MeterCacheReadToken] = max64(0, e.Usage.CacheReadTokens)
		quantities[MeterCacheWriteToken] = max64(0, e.Usage.CacheWriteTokens)
		quantities[MeterImage] = max64(0, e.ImageCount)
	case CallTypeASR:
		quantities[MeterAudioSecond] = ceilMillisToSeconds(e.AudioMillis)
	}
	return quantities
}

func ceilMillisToSeconds(ms int64) int64 {
	if ms <= 0 {
		return 0
	}
	if ms > math.MaxInt64-999 {
		return math.MaxInt64
	}
	return (ms + 999) / 1000
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// ConfigIdentity is the safe allow-list used to fingerprint behavior-affecting
// model configuration. It intentionally has no credential or header values.
type ConfigIdentity struct {
	Provider       string
	BaseURL        string
	Model          string
	InterfaceType  string
	Dimensions     int
	TruncateTokens int
	SemanticFlags  []string
}

// Fingerprint hashes a canonical, non-secret representation. The returned
// value is always a lowercase SHA-256 hex digest; the base URL itself is never
// exposed.
func (c ConfigIdentity) Fingerprint() string {
	flags := append([]string(nil), c.SemanticFlags...)
	sort.Strings(flags)
	h := sha256.New()
	writeFingerprintPart(h, strings.ToLower(strings.TrimSpace(c.Provider)))
	writeFingerprintPart(h, BaseURLFingerprint(c.BaseURL))
	writeFingerprintPart(h, strings.TrimSpace(c.Model))
	writeFingerprintPart(h, strings.TrimSpace(c.InterfaceType))
	var number [8]byte
	binary.BigEndian.PutUint64(number[:], uint64(max(0, c.Dimensions)))
	_, _ = h.Write(number[:])
	binary.BigEndian.PutUint64(number[:], uint64(max(0, c.TruncateTokens)))
	_, _ = h.Write(number[:])
	for _, flag := range flags {
		writeFingerprintPart(h, flag)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// BaseURLFingerprint removes URL credentials, query strings, and fragments
// before hashing. Even malformed input is returned only as a digest.
func BaseURLFingerprint(raw string) string {
	clean := strings.TrimSpace(raw)
	if parsed, err := url.Parse(clean); err == nil {
		parsed.User = nil
		parsed.RawQuery = ""
		parsed.ForceQuery = false
		parsed.Fragment = ""
		parsed.Scheme = strings.ToLower(parsed.Scheme)
		parsed.Host = strings.ToLower(parsed.Host)
		parsed.Path = strings.TrimRight(parsed.Path, "/")
		clean = parsed.String()
	}
	sum := sha256.Sum256([]byte(clean))
	return hex.EncodeToString(sum[:])
}

type fingerprintWriter interface {
	Write([]byte) (int, error)
}

func writeFingerprintPart(w fingerprintWriter, value string) {
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(value)))
	_, _ = w.Write(length[:])
	_, _ = w.Write([]byte(value))
}
