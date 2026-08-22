package docs_test

import (
	"os"
	"strings"
	"testing"
)

func TestLearningGraphAPIDocumentCoversRegisteredContract(t *testing.T) {
	payload, err := os.ReadFile("api/learning-graph.md")
	if err != nil {
		t.Fatalf("read Learning Graph API document: %v", err)
	}
	document := string(payload)
	for _, contract := range []string{
		"GET `/profile`",
		"DELETE `/profile`",
		"GET `/evidence`",
		"POST `/evidence`",
		"DELETE `/evidence/:id`",
		"POST `/sync`",
		"POST `/recompute`",
		"GET `/recommendations`",
		"POST `/recommendations/:id/feedback`",
		"POST `/sessions`",
		"POST `/sessions/:id/complete`",
		"GET `/export`",
	} {
		if !strings.Contains(document, contract) {
			t.Errorf("Learning Graph API document is missing %s", contract)
		}
	}
	for _, version := range []string{
		"learning-graph/v1",
		"wiki-page-mapping/v1",
		"feynman-keypoints/v1",
	} {
		if !strings.Contains(document, version) {
			t.Errorf("Learning Graph API document is missing version %s", version)
		}
	}
}

func TestLearningGraphWriteScopeIsServerOwnedInDocumentation(t *testing.T) {
	payload, err := os.ReadFile("api/learning-graph.md")
	if err != nil {
		t.Fatalf("read Learning Graph API document: %v", err)
	}
	document := string(payload)
	for _, field := range []string{
		"`tenant_id`", "`subject_id`", "`user_id`", "`weight`",
		"`mapping_score`", "`profile_generation`",
	} {
		if !strings.Contains(document, field) {
			t.Errorf("Learning Graph API document is missing server-owned field %s", field)
		}
	}
}
