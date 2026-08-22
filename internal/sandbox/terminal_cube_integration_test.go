//go:build integration

package sandbox

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestIntegrationCubePTYConformance(t *testing.T) {
	if strings.TrimSpace(os.Getenv("CUBE_API_URL")) == "" || strings.TrimSpace(os.Getenv("CUBE_TEMPLATE_ID")) == "" {
		t.Skip("Cube PTY conformance requires CUBE_API_URL and CUBE_TEMPLATE_ID")
	}
	cfg := integrationConfig(t)
	client, err := NewCubeRemoteClient(cfg)
	if err != nil {
		t.Fatalf("NewCubeRemoteClient: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	handle, err := client.Create(ctx, RemoteCreateRequest{
		TemplateID: cfg.CubeTemplate,
		Timeout:    RemoteTimeoutPolicy{Mode: RemoteTimeoutExplicit, Value: integrationSandboxTTL, Action: RemoteOnTimeoutKill},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		if err := client.Delete(cleanupCtx, handle.ID()); err != nil {
			t.Errorf("delete Cube conformance sandbox: %v", err)
		}
	})
	runLivePTYConformance(t, ctx, client, handle)
}
