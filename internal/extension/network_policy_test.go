package extension

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type recordingExecutor struct {
	mu       sync.Mutex
	commands [][]string
	failAt   int
}

func (e *recordingExecutor) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.commands = append(e.commands, append([]string{name}, args...))
	if e.failAt > 0 && len(e.commands) == e.failAt {
		return nil, errors.New("injected failure")
	}
	if len(args) > 0 && args[0] == "run" {
		return []byte("proxy-container\n"), nil
	}
	return []byte("ok\n"), nil
}

func TestDockerAllowlistProvisionerBuildsInternalProxyTopology(t *testing.T) {
	executor := &recordingExecutor{}
	provisioner, err := NewDockerAllowlistProvisioner(DockerAllowlistProvisionerConfig{
		ProxyImage: "registry.example/proxy@sha256:" + strings.Repeat("a", 64), Executor: executor,
	})
	require.NoError(t, err)
	attachment, err := provisioner.Prepare(context.Background(), "instance-1", []string{"api.github.com"})
	require.NoError(t, err)
	assert.Equal(t, []string{"--network", "weknora-plugin-net-instance-1"}, attachment.DockerArgs)
	assert.Equal(t, "http://egress-proxy:3128", attachment.Env["HTTPS_PROXY"])
	require.Len(t, executor.commands, 3)
	assert.Contains(t, strings.Join(executor.commands[0], " "), "network create --internal")
	proxyRun := strings.Join(executor.commands[1], " ")
	assert.Contains(t, proxyRun, "--network bridge")
	assert.Contains(t, proxyRun, "WEKNORA_EGRESS_ALLOWLIST=api.github.com")
	assert.Contains(t, proxyRun, "--cap-drop ALL")
	assert.Contains(t, strings.Join(executor.commands[2], " "), "network connect --alias egress-proxy")
	require.NoError(t, attachment.Cleanup(context.Background()))
	assert.Contains(t, strings.Join(executor.commands[3], " "), "stop --time")
	assert.Contains(t, strings.Join(executor.commands[5], " "), "network rm")
}

func TestDockerAllowlistProvisionerRollsBackNetworkOnProxyFailure(t *testing.T) {
	executor := &recordingExecutor{failAt: 2}
	provisioner, err := NewDockerAllowlistProvisioner(DockerAllowlistProvisionerConfig{ProxyImage: "proxy:local", Executor: executor})
	require.NoError(t, err)
	_, err = provisioner.Prepare(context.Background(), "instance-1", []string{"api.github.com"})
	require.Error(t, err)
	require.Len(t, executor.commands, 3)
	assert.Contains(t, strings.Join(executor.commands[2], " "), "network rm")
}

func TestDockerAllowlistProvisionerRequiresTrustedImage(t *testing.T) {
	_, err := NewDockerAllowlistProvisioner(DockerAllowlistProvisionerConfig{})
	assert.ErrorIs(t, err, ErrAllowlistUnavailable)
}
