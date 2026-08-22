package extension

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const validManifestYAML = `apiVersion: weknora.io/plugin/v1alpha1
kind: DatasourcePlugin
metadata:
  id: io.weknora.github
  name: GitHub Datasource
  version: 0.1.0
spec:
  protocol: grpc
  image: ghcr.io/example/weknora-github-plugin@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
  entrypoint: /plugin/server
  connector:
    type: github
    authType: token
    capabilities: [incremental, deletion_sync]
  compatibility:
    weknora: ">=0.7.0 <0.9.0"
  permissions:
    network:
      mode: allowlist
      hosts: [api.github.com]
    filesystem:
      read: []
      write: [/workspace/state]
    secrets: [github_token]
  resources:
    cpu: "0.5"
    memory: 256MiB
    timeout: 60s
  configSchema: schemas/config.schema.json
`

func TestParseAndValidateManifest(t *testing.T) {
	manifest, resources, err := ParseAndValidateManifest([]byte(validManifestYAML), ManifestValidationOptions{WeKnoraVersion: "0.7.2"})
	require.NoError(t, err)
	assert.Equal(t, "io.weknora.github", manifest.Metadata.ID)
	assert.Equal(t, "github", manifest.Spec.Connector.Type)
	assert.Equal(t, int64(256<<20), resources.MemoryBytes)
	assert.Equal(t, 0.5, resources.CPUs)
	assert.NotEmpty(t, resources.Timeout)
	assert.Equal(t, 128, resources.PIDs)
}

func TestManifestRejectsMutableImageAndExcessPermissions(t *testing.T) {
	manifest, err := ParseManifest([]byte(validManifestYAML))
	require.NoError(t, err)
	manifest.Spec.Image = "ghcr.io/example/plugin:latest"
	manifest.Spec.Permissions.Network.Mode = NetworkNone
	manifest.Spec.Permissions.Filesystem.Write = []string{"/var/run/docker.sock"}

	_, err = manifest.Validate(ManifestValidationOptions{WeKnoraVersion: "0.7.2"})
	var validationErr *ManifestValidationError
	require.True(t, errors.As(err, &validationErr))
	fields := make([]string, 0, len(validationErr.Violations))
	for _, violation := range validationErr.Violations {
		fields = append(fields, violation.Field)
	}
	assert.Contains(t, fields, "spec.image")
	assert.Contains(t, fields, "spec.permissions.network.hosts")
	assert.Contains(t, fields, "spec.permissions.filesystem.write[0]")
}

func TestManifestCompatibility(t *testing.T) {
	compatible, err := versionSatisfies("0.7.2", ">=0.7.0 <0.9.0")
	require.NoError(t, err)
	assert.True(t, compatible)

	compatible, err = versionSatisfies("0.9.0", ">=0.7.0 <0.9.0")
	require.NoError(t, err)
	assert.False(t, compatible)

	_, err = versionSatisfies("0.7.2", ">=banana")
	assert.Error(t, err)
}

func TestValidateConfigSchema(t *testing.T) {
	resolved, err := ValidateConfigSchema([]byte(`{
      "$schema":"https://json-schema.org/draft/2020-12/schema",
      "type":"object",
      "required":["repository"],
      "properties":{"repository":{"type":"string","minLength":1}},
      "additionalProperties":false
    }`))
	require.NoError(t, err)
	require.NoError(t, ValidateConfigJSON(resolved, []byte(`{"repository":"Tencent/WeKnora"}`)))
	assert.Error(t, ValidateConfigJSON(resolved, []byte(`{"repository":""}`)))
	assert.Error(t, ValidateConfigJSON(resolved, []byte(`{"repository":"x","token":"secret"}`)))
}

func TestParseManifestRejectsAliasesAndMultipleDocuments(t *testing.T) {
	_, err := ParseManifest([]byte("apiVersion: &version weknora.io/plugin/v1alpha1\nkind: *version\n"))
	assert.ErrorContains(t, err, "aliases and anchors")

	_, err = ParseManifest([]byte(validManifestYAML + "---\nkind: DatasourcePlugin\n"))
	assert.ErrorContains(t, err, "multiple YAML documents")
}

func TestParseManifestRejectsOversizeDocument(t *testing.T) {
	_, err := ParseManifest(make([]byte, maxManifestBytes+1))
	assert.ErrorContains(t, err, "exceeds")
}
