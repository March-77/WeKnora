package evalops

import (
	"strings"
	"testing"
)

func TestFingerprintIsStableAndRedactsSecrets(t *testing.T) {
	a := map[string]any{"model": "gpt", "nested": map[string]any{"temperature": 0, "api_key": "do-not-store"}}
	b := map[string]any{"nested": map[string]any{"api_key": "different", "temperature": 0}, "model": "gpt"}
	af, snapshot, err := Fingerprint(a)
	if err != nil {
		t.Fatal(err)
	}
	bf, _, err := Fingerprint(b)
	if err != nil {
		t.Fatal(err)
	}
	if af != bf {
		t.Fatalf("fingerprints differ: %s != %s", af, bf)
	}
	if strings.Contains(string(snapshot), "do-not-store") || strings.Contains(string(snapshot), "api_key") {
		t.Fatalf("secret leaked into snapshot: %s", snapshot)
	}
}

func TestFingerprintChangesForSemanticConfig(t *testing.T) {
	a, _, _ := Fingerprint(map[string]any{"model": "a", "temperature": 0})
	b, _, _ := Fingerprint(map[string]any{"model": "b", "temperature": 0})
	if a == b {
		t.Fatal("semantic config change did not change fingerprint")
	}
}
