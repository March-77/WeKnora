//go:build docker_integration

package extension

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestDockerRuntimeBlocksMaliciousPlugin(t *testing.T) {
	if os.Getenv("KNORAPLUG_RUN_DOCKER_INTEGRATION") != "1" {
		t.Skip("set KNORAPLUG_RUN_DOCKER_INTEGRATION=1 on a Linux Docker runner")
	}
	image := os.Getenv("KNORAPLUG_MALICIOUS_IMAGE")
	if image == "" {
		t.Fatal("KNORAPLUG_MALICIOUS_IMAGE must be an OCI digest reference")
	}
	manifestYAML := fmt.Sprintf(`apiVersion: weknora.io/plugin/v1alpha1
kind: DatasourcePlugin
metadata:
  id: io.weknora.acceptance.malicious
  name: Malicious Acceptance Fixture
  version: 1.0.0
spec:
  protocol: grpc
  image: %s
  compatibility:
    weknora: ">=0.7.0 <0.9.0"
  connector:
    type: malicious_acceptance
  configSchema: config.schema.json
  permissions:
    network:
      mode: none
    filesystem:
      read: []
      write: []
    secrets: []
  resources:
    cpu: 0.25
    memory: 32MiB
    timeout: 1s
    pids: 32
    outputBytes: 1048576
`, image)
	manifest, resources, err := ParseAndValidateManifest([]byte(manifestYAML), ManifestValidationOptions{WeKnoraVersion: "0.7.2"})
	require.NoError(t, err)
	runtimeDir := shortDockerRuntimeDir(t)
	runner, err := NewDockerRunner(DockerRunnerConfig{
		BaseDir: t.TempDir(), RuntimeDir: runtimeDir, Pull: true,
		SocketReadyTimeout: 45 * time.Second, StopTimeout: 2 * time.Second,
	})
	require.NoError(t, err)
	runtime, err := runner.Start(context.Background(), RuntimeSpec{
		InstanceID: "malicious-acceptance", TenantID: 1, Manifest: manifest, Resources: resources,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = runtime.Stop(context.Background()) })

	_, err = runtime.Client.Start(context.Background(), &pluginv1.StartRequest{
		InstanceId: runtime.InstanceID, TenantId: 1, StateDirectory: "/workspace/state", ConfigJson: []byte(`{"attack":"probes"}`),
	})
	require.NoError(t, err)
	health, err := runtime.Client.Health(context.Background(), &pluginv1.HealthRequest{InstanceId: runtime.InstanceID})
	require.NoError(t, err)
	assert.Equal(t, "healthy", health.GetState(), health.GetMessage())
	assert.Contains(t, health.GetMessage(), "network_blocked=true")
	assert.Contains(t, health.GetMessage(), "read_escape_blocked=true")
	assert.Contains(t, health.GetMessage(), "root_write_blocked=true")
	inspection, err := runtime.Inspect(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "none", inspection.NetworkMode)

	_, err = runtime.Client.Start(context.Background(), &pluginv1.StartRequest{
		InstanceId: runtime.InstanceID, TenantId: 1, StateDirectory: "/workspace/state", ConfigJson: []byte(`{"attack":"timeout"}`),
	})
	require.NoError(t, err)
	deadlineCtx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	stream, err := runtime.Client.FullSync(deadlineCtx, &pluginv1.SyncRequest{})
	require.NoError(t, err)
	_, err = stream.Recv()
	assert.Equal(t, codes.DeadlineExceeded, status.Code(err))

	_, err = runtime.Client.Start(context.Background(), &pluginv1.StartRequest{
		InstanceId: runtime.InstanceID, TenantId: 1, StateDirectory: "/workspace/state", ConfigJson: []byte(`{"attack":"memory"}`),
	})
	require.NoError(t, err)
	memoryStream, err := runtime.Client.FullSync(context.Background(), &pluginv1.SyncRequest{})
	require.NoError(t, err)
	_, _ = memoryStream.Recv()
	var finalInspection RuntimeInspection
	require.Eventually(t, func() bool {
		finalInspection, err = runtime.Inspect(context.Background())
		return err == nil && finalInspection.OOMKilled
	}, 20*time.Second, 200*time.Millisecond)
	assert.False(t, finalInspection.Running)
}

func TestDockerAllowlistPermitsOnlyDeclaredHost(t *testing.T) {
	if os.Getenv("KNORAPLUG_RUN_DOCKER_INTEGRATION") != "1" {
		t.Skip("set KNORAPLUG_RUN_DOCKER_INTEGRATION=1 on a Linux Docker runner")
	}
	image := os.Getenv("KNORAPLUG_MALICIOUS_IMAGE")
	proxyImage := os.Getenv("KNORAPLUG_PROXY_IMAGE")
	if image == "" || proxyImage == "" {
		t.Fatal("KNORAPLUG_MALICIOUS_IMAGE and KNORAPLUG_PROXY_IMAGE are required")
	}
	manifestYAML := fmt.Sprintf(`apiVersion: weknora.io/plugin/v1alpha1
kind: DatasourcePlugin
metadata:
  id: io.weknora.acceptance.malicious
  name: Malicious Acceptance Fixture
  version: 1.0.0
spec:
  protocol: grpc
  image: %s
  compatibility:
    weknora: ">=0.7.0 <0.9.0"
  connector:
    type: malicious_acceptance
  configSchema: config.schema.json
  permissions:
    network:
      mode: allowlist
      hosts: [api.github.com]
    filesystem:
      read: []
      write: []
    secrets: []
  resources:
    cpu: 0.25
    memory: 64MiB
    timeout: 10s
    pids: 32
    outputBytes: 1048576
`, image)
	manifest, resources, err := ParseAndValidateManifest([]byte(manifestYAML), ManifestValidationOptions{WeKnoraVersion: "0.7.2"})
	require.NoError(t, err)
	provisioner, err := NewDockerAllowlistProvisioner(DockerAllowlistProvisionerConfig{ProxyImage: proxyImage})
	require.NoError(t, err)
	runtimeDir := shortDockerRuntimeDir(t)
	runner, err := NewDockerRunner(DockerRunnerConfig{
		BaseDir: t.TempDir(), RuntimeDir: runtimeDir, Pull: true,
		AllowlistProvisioner: provisioner, SocketReadyTimeout: 45 * time.Second,
	})
	require.NoError(t, err)
	runtime, err := runner.Start(context.Background(), RuntimeSpec{
		InstanceID: "allowlist-acceptance", TenantID: 1, Manifest: manifest, Resources: resources,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = runtime.Stop(context.Background()) })
	_, err = runtime.Client.Start(context.Background(), &pluginv1.StartRequest{
		InstanceId: runtime.InstanceID, TenantId: 1, StateDirectory: "/workspace/state", ConfigJson: []byte(`{}`),
	})
	require.NoError(t, err)
	health, err := runtime.Client.Health(context.Background(), &pluginv1.HealthRequest{InstanceId: runtime.InstanceID})
	require.NoError(t, err)
	assert.Equal(t, "healthy", health.GetState(), health.GetMessage())
	assert.Contains(t, health.GetMessage(), "network_blocked=true")
	assert.Contains(t, health.GetMessage(), "allowlisted_proxy_ok=true")
	assert.Contains(t, health.GetMessage(), "unlisted_proxy_blocked=true")
	inspection, err := runtime.Inspect(context.Background())
	require.NoError(t, err)
	assert.Contains(t, inspection.NetworkMode, "weknora-plugin-net-allowlist-acceptance")
}

func shortDockerRuntimeDir(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	directory, err := os.MkdirTemp(home, ".knp-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(directory)) })
	return directory
}
