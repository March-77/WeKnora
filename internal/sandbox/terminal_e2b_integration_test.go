//go:build e2b_integration

package sandbox

import (
	"context"
	"testing"
	"time"
)

func TestE2BIntegrationPTYConformance(t *testing.T) {
	cfg := e2bIntegrationConfig(t)
	client := newE2BIntegrationClient(t, cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	handle, err := client.Create(ctx, RemoteCreateRequest{
		TemplateID: cfg.E2BTemplate,
		Timeout:    RemoteTimeoutPolicy{Mode: RemoteTimeoutExplicit, Value: 4 * time.Minute, Action: RemoteOnTimeoutKill},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), time.Minute)
		defer cleanupCancel()
		if err := client.Delete(cleanupCtx, handle.ID()); err != nil {
			t.Errorf("delete E2B conformance sandbox: %v", err)
		}
	})
	runLivePTYConformance(t, ctx, client, handle)
}
