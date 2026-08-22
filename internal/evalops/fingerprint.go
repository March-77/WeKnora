package evalops

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

var secretKeyFragments = []string{
	"api_key", "apikey", "secret", "password", "passwd", "authorization",
	"credential", "private_key", "access_token", "refresh_token",
}

// CanonicalSnapshot returns deterministic JSON with secret-bearing fields
// removed. encoding/json sorts map keys, making the output safe to fingerprint
// and persist as a non-secret configuration snapshot.
func CanonicalSnapshot(value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("marshal snapshot: %w", err)
	}
	var normalized any
	if err := json.Unmarshal(raw, &normalized); err != nil {
		return nil, fmt.Errorf("normalize snapshot: %w", err)
	}
	normalized = redactSecrets(normalized)
	canonical, err := json.Marshal(normalized)
	if err != nil {
		return nil, fmt.Errorf("marshal canonical snapshot: %w", err)
	}
	return canonical, nil
}

// Fingerprint returns a versioned SHA-256 digest of the sanitized canonical
// snapshot. The version prefix allows future normalization rules to coexist.
func Fingerprint(value any) (string, []byte, error) {
	canonical, err := CanonicalSnapshot(value)
	if err != nil {
		return "", nil, err
	}
	digest := sha256.Sum256(canonical)
	return "sha256:v1:" + hex.EncodeToString(digest[:]), canonical, nil
}

// DigestBytes is used for immutable dataset and fixture manifests.
func DigestBytes(value []byte) string {
	digest := sha256.Sum256(value)
	return "sha256:" + hex.EncodeToString(digest[:])
}

func redactSecrets(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, child := range typed {
			if isSecretKey(key) {
				continue
			}
			result[key] = redactSecrets(child)
		}
		return result
	case []any:
		result := make([]any, len(typed))
		for i, child := range typed {
			result[i] = redactSecrets(child)
		}
		return result
	default:
		return value
	}
}

func isSecretKey(key string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "-", "_"), " ", "_"))
	for _, fragment := range secretKeyFragments {
		if strings.Contains(normalized, fragment) {
			return true
		}
	}
	return false
}
