package extension

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testManifest(t *testing.T, networkMode string) (*Manifest, EffectiveResources) {
	t.Helper()
	manifest, resources, err := ParseAndValidateManifest([]byte(validManifestYAML), ManifestValidationOptions{WeKnoraVersion: "0.7.2"})
	require.NoError(t, err)
	manifest.Spec.Permissions.Network.Mode = networkMode
	if networkMode == NetworkNone {
		manifest.Spec.Permissions.Network.Hosts = nil
	}
	return manifest, resources
}

func TestDockerRunnerBuildsHardenedNetworkNoneCommand(t *testing.T) {
	runner, err := NewDockerRunner(DockerRunnerConfig{BaseDir: t.TempDir()})
	require.NoError(t, err)
	manifest, resources := testManifest(t, NetworkNone)
	args, err := runner.buildRunArgs(RuntimeSpec{InstanceID: "instance-1", Manifest: manifest, Resources: resources}, "/safe/runtime", "/safe/state", nil)
	require.NoError(t, err)
	joined := " " + strings.Join(args, " ") + " "
	for _, expected := range []string{
		" --read-only ", " --cap-drop ALL ", " --security-opt no-new-privileges:true ",
		" --network none ", " --pids-limit 128 ", " --memory 268435456 ",
		" type=bind,src=/safe/runtime,dst=/run/weknora ",
		" type=bind,src=/safe/state,dst=/workspace/state ",
	} {
		assert.Contains(t, joined, expected)
	}
	assert.NotContains(t, joined, "docker.sock")
	assert.NotContains(t, joined, "github_token")
	assert.NotContains(t, joined, "/Users/zhangzherui/Desktop/WeKnora")
	assert.Regexp(t, ` --user [1-9][0-9]*:[1-9][0-9]* `, joined)
}

func TestDockerRunnerAllowlistFailsClosedWithoutProvisioner(t *testing.T) {
	runner, err := NewDockerRunner(DockerRunnerConfig{BaseDir: t.TempDir()})
	require.NoError(t, err)
	manifest, resources := testManifest(t, NetworkAllowlist)
	_, err = runner.Start(context.Background(), RuntimeSpec{InstanceID: "instance-1", Manifest: manifest, Resources: resources})
	assert.ErrorIs(t, err, ErrAllowlistUnavailable)
}

func TestSafeRuntimeSegment(t *testing.T) {
	assert.Equal(t, "instance-1", safeRuntimeSegment("../../INSTANCE-1"))
	assert.Equal(t, "unknown", safeRuntimeSegment("..."))
}
