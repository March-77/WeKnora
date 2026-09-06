package embedding

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/Tencent/WeKnora/internal/types"
)

const embeddingCacheNormalizationVersion = "exact-v1"

type embeddingCacheEntry struct {
	vector    []float32
	expiresAt time.Time
	touched   time.Time
}
type embeddingCachePromise struct {
	done   chan struct{}
	vector []float32
	err    error
}
type embeddingCacheStore struct {
	mu       sync.Mutex
	entries  map[string]embeddingCacheEntry
	inflight map[string]*embeddingCachePromise
	capacity int
	ttl      time.Duration
}

var defaultEmbeddingCache = &embeddingCacheStore{entries: map[string]embeddingCacheEntry{}, inflight: map[string]*embeddingCachePromise{}, capacity: 50_000, ttl: 24 * time.Hour}

func (s *embeddingCacheStore) get(key string, dimension int, now time.Time) ([]float32, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[key]
	if !ok {
		return nil, false
	}
	if now.After(entry.expiresAt) || (dimension > 0 && len(entry.vector) != dimension) {
		delete(s.entries, key)
		return nil, false
	}
	entry.touched = now
	s.entries[key] = entry
	return append([]float32(nil), entry.vector...), true
}
func (s *embeddingCacheStore) claim(key string) (*embeddingCachePromise, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if promise := s.inflight[key]; promise != nil {
		return promise, false
	}
	promise := &embeddingCachePromise{done: make(chan struct{})}
	s.inflight[key] = promise
	return promise, true
}
func (s *embeddingCacheStore) resolve(key string, promise *embeddingCachePromise, vector []float32, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	promise.vector = append([]float32(nil), vector...)
	promise.err = err
	if err == nil {
		s.entries[key] = embeddingCacheEntry{vector: append([]float32(nil), vector...), expiresAt: time.Now().Add(s.ttl), touched: time.Now()}
		for len(s.entries) > s.capacity {
			s.evictOldest()
		}
	}
	delete(s.inflight, key)
	close(promise.done)
}
func (s *embeddingCacheStore) evictOldest() {
	var key string
	var oldest time.Time
	for candidate, entry := range s.entries {
		if key == "" || entry.touched.Before(oldest) {
			key = candidate
			oldest = entry.touched
		}
	}
	delete(s.entries, key)
}

type cacheEmbedder struct {
	inner     Embedder
	identity  string
	dimension int
}

func (c *cacheEmbedder) GetModelName() string { return c.inner.GetModelName() }
func (c *cacheEmbedder) GetModelID() string   { return c.inner.GetModelID() }
func (c *cacheEmbedder) GetDimensions() int   { return c.inner.GetDimensions() }
func (c *cacheEmbedder) Embed(ctx context.Context, text string) ([]float32, error) {
	vectors, err := c.BatchEmbed(ctx, []string{text})
	if err != nil {
		return nil, err
	}
	if len(vectors) != 1 {
		return nil, errors.New("embedding cache: provider returned invalid vector count")
	}
	return vectors[0], nil
}
func (c *cacheEmbedder) BatchEmbedWithPool(ctx context.Context, _ Embedder, texts []string) ([][]float32, error) {
	return c.BatchEmbed(ctx, texts)
}

func (c *cacheEmbedder) BatchEmbed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return [][]float32{}, nil
	}
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 || modelcall.EmbeddingCacheBypassed(ctx) {
		return c.inner.BatchEmbedWithPool(ctx, c.inner, texts)
	}
	purpose, _ := types.LLMCallMetadataFromContext(ctx)
	results := make([][]float32, len(texts))
	positions := map[string][]int{}
	keyText := map[string]string{}
	hits, misses, bytesRead, bytesWritten := int64(0), int64(0), int64(0), int64(0)
	now := time.Now()
	for index, text := range texts {
		key := c.key(tenantID, purpose+"\x00"+modelcall.EmbeddingCacheNamespace(ctx), text)
		positions[key] = append(positions[key], index)
		keyText[key] = text
	}
	owners := make([]string, 0)
	owned := map[string]bool{}
	promises := map[string]*embeddingCachePromise{}
	for key, indexes := range positions {
		if vector, hit := defaultEmbeddingCache.get(key, c.dimension, now); hit {
			for _, index := range indexes {
				results[index] = append([]float32(nil), vector...)
				hits++
				bytesRead += int64(len(vector) * 4)
			}
			continue
		}
		promise, owner := defaultEmbeddingCache.claim(key)
		promises[key] = promise
		if owner {
			owners = append(owners, key)
			owned[key] = true
			misses++
		}
	}
	sort.Strings(owners)
	if len(owners) > 0 {
		ownerTexts := make([]string, len(owners))
		providerBytes, providerTokens := int64(0), int64(0)
		for i, key := range owners {
			ownerTexts[i] = keyText[key]
			providerBytes += int64(len(ownerTexts[i]))
			if runes := utf8.RuneCountInString(ownerTexts[i]); runes > 0 {
				providerTokens += int64(runes/4 + 1)
			}
		}
		modelcall.ObserveCacheProvider(ctx, int64(len(ownerTexts)), providerBytes, providerTokens)
		vectors, err := c.inner.BatchEmbedWithPool(ctx, c.inner, ownerTexts)
		if err != nil {
			for _, key := range owners {
				defaultEmbeddingCache.resolve(key, promises[key], nil, err)
			}
			modelcall.ObserveCache(ctx, hits, misses, bytesRead, bytesWritten)
			return nil, err
		}
		if len(vectors) != len(owners) {
			err = fmt.Errorf("embedding cache: provider returned %d vectors for %d inputs", len(vectors), len(owners))
			for _, key := range owners {
				defaultEmbeddingCache.resolve(key, promises[key], nil, err)
			}
			modelcall.ObserveCache(ctx, hits, misses, bytesRead, bytesWritten)
			return nil, err
		}
		for i, key := range owners {
			vector := vectors[i]
			if len(vector) == 0 || (c.dimension > 0 && len(vector) != c.dimension) {
				err = fmt.Errorf("embedding cache: invalid dimension %d, expected %d", len(vector), c.dimension)
				defaultEmbeddingCache.resolve(key, promises[key], nil, err)
				continue
			}
			bytesWritten += int64(len(vector) * 4)
			defaultEmbeddingCache.resolve(key, promises[key], vector, nil)
		}
	}
	for key, indexes := range positions {
		if results[indexes[0]] != nil {
			continue
		}
		promise := promises[key]
		select {
		case <-promise.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if promise.err != nil {
			modelcall.ObserveCache(ctx, hits, misses, bytesRead, bytesWritten)
			return nil, promise.err
		}
		for _, index := range indexes {
			results[index] = append([]float32(nil), promise.vector...)
		}
		servedFromCache := len(indexes)
		if owned[key] {
			servedFromCache--
		}
		if servedFromCache > 0 {
			hits += int64(servedFromCache)
			bytesRead += int64(servedFromCache * len(promise.vector) * 4)
		}
	}
	modelcall.ObserveCache(ctx, hits, misses, bytesRead, bytesWritten)
	return results, nil
}

func (c *cacheEmbedder) key(tenantID uint64, purpose, text string) string {
	digest := sha256.Sum256([]byte(text))
	raw := fmt.Sprintf("%d\x00%s\x00%s\x00%s\x00%s", tenantID, c.identity, purpose, embeddingCacheNormalizationVersion, hex.EncodeToString(digest[:]))
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func wrapEmbeddingCache(inner Embedder, config Config) Embedder {
	if inner == nil {
		return nil
	}
	provider := config.Provider
	if provider == "" {
		provider = string(config.Source)
	}
	identity := modelcall.ConfigIdentity{Provider: provider, BaseURL: config.BaseURL, Model: config.ModelName, Dimensions: config.Dimensions, TruncateTokens: config.TruncatePromptTokens, SemanticFlags: []string{embeddingCacheNormalizationVersion}}.Fingerprint()
	return &cacheEmbedder{inner: inner, identity: identity, dimension: config.Dimensions}
}

func reserveEmbedding(ctx context.Context, modelID string, texts []string) error {
	var size int64
	for _, text := range texts {
		size += int64(len(text))
	}
	return modelcall.Reserve(ctx, modelID, size, 0)
}
