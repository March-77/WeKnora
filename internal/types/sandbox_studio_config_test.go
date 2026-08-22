package types

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDefaultSandboxStudioConfigIsFiniteAndDisabled(t *testing.T) {
	first := DefaultSandboxStudioConfig()
	second := DefaultSandboxStudioConfig()

	require.False(t, first.Enabled)
	require.Equal(t, DefaultSandboxStudioMaxConcurrentTerminals, first.MaxConcurrentTerminals)
	require.Equal(t, DefaultSandboxStudioIdleTimeoutSec, first.IdleTimeoutSec)
	require.Equal(t, DefaultSandboxStudioMaxRuntimeSec, first.MaxRuntimeSec)
	require.Equal(t, DefaultSandboxStudioMaxFileSizeBytes, first.MaxFileSizeBytes)
	require.Equal(t, DefaultSandboxStudioMaxTotalBytes, first.MaxTotalBytes)
	require.Equal(t, DefaultSandboxStudioMaxFiles, first.MaxFiles)
	require.Equal(t, DefaultSandboxStudioOutputRingBytes, first.OutputRingBytes)
	require.NotEmpty(t, first.AllowedExtensions)
	require.NoError(t, first.Validate())

	first.AllowedExtensions[0] = ".mutated"
	require.NotEqual(t, first.AllowedExtensions[0], second.AllowedExtensions[0], "default slices must not alias")
}

func TestEffectiveSandboxStudioConfigMergesAndNormalizesWithoutMutation(t *testing.T) {
	source := &SandboxStudioConfig{
		Enabled:                true,
		MaxConcurrentTerminals: 4,
		AllowedExtensions:      []string{"PPTX", " .HTML ", ".pptx"},
	}
	effective := EffectiveSandboxStudioConfig(source)

	require.True(t, effective.Enabled)
	require.Equal(t, 4, effective.MaxConcurrentTerminals)
	require.Equal(t, DefaultSandboxStudioIdleTimeoutSec, effective.IdleTimeoutSec)
	require.Equal(t, []string{".pptx", ".html"}, effective.AllowedExtensions)
	require.Equal(t, []string{"PPTX", " .HTML ", ".pptx"}, source.AllowedExtensions)
	require.NoError(t, source.Validate())

	nilEffective := EffectiveSandboxStudioConfig(nil)
	require.False(t, nilEffective.Enabled)
	require.NoError(t, nilEffective.Validate())
}

func TestSandboxStudioConfigValidateRejectsUnsafeLimits(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*SandboxStudioConfig)
	}{
		{name: "negative", mutate: func(c *SandboxStudioConfig) { c.MaxFiles = -1 }},
		{name: "terminal cap", mutate: func(c *SandboxStudioConfig) { c.MaxConcurrentTerminals = maxSandboxStudioConcurrentTerminals + 1 }},
		{name: "idle too short", mutate: func(c *SandboxStudioConfig) { c.IdleTimeoutSec = 1 }},
		{name: "runtime too long", mutate: func(c *SandboxStudioConfig) { c.MaxRuntimeSec = maxSandboxStudioTimeoutSec + 1 }},
		{name: "idle exceeds runtime", mutate: func(c *SandboxStudioConfig) { c.IdleTimeoutSec = 120; c.MaxRuntimeSec = 60 }},
		{name: "single file exceeds total", mutate: func(c *SandboxStudioConfig) { c.MaxFileSizeBytes = 2; c.MaxTotalBytes = 1 }},
		{name: "file size cap", mutate: func(c *SandboxStudioConfig) { c.MaxFileSizeBytes = maxSandboxStudioFileSizeBytes + 1 }},
		{name: "total size cap", mutate: func(c *SandboxStudioConfig) { c.MaxTotalBytes = maxSandboxStudioTotalBytes + 1 }},
		{name: "file count cap", mutate: func(c *SandboxStudioConfig) { c.MaxFiles = maxSandboxStudioFiles + 1 }},
		{name: "ring too small", mutate: func(c *SandboxStudioConfig) { c.OutputRingBytes = minSandboxStudioOutputRingBytes - 1 }},
		{name: "ring too large", mutate: func(c *SandboxStudioConfig) { c.OutputRingBytes = maxSandboxStudioOutputRingBytes + 1 }},
		{name: "cpu cap", mutate: func(c *SandboxStudioConfig) { c.MaxCPUTimeMillis = maxSandboxStudioCPUTimeMillis + 1 }},
		{name: "memory floor", mutate: func(c *SandboxStudioConfig) { c.MaxMemoryBytes = 1024 }},
		{name: "disk cap", mutate: func(c *SandboxStudioConfig) { c.MaxDiskBytes = maxSandboxStudioDiskBytes + 1 }},
		{name: "workspace exceeds disk", mutate: func(c *SandboxStudioConfig) { c.MaxDiskBytes = c.MaxTotalBytes - 1 }},
		{name: "traversal extension", mutate: func(c *SandboxStudioConfig) { c.AllowedExtensions = []string{"../pptx"} }},
		{name: "wildcard extension", mutate: func(c *SandboxStudioConfig) { c.AllowedExtensions = []string{"*"} }},
		{name: "empty extension", mutate: func(c *SandboxStudioConfig) { c.AllowedExtensions = []string{" "} }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DefaultSandboxStudioConfig()
			tt.mutate(cfg)
			require.Error(t, cfg.Validate())
		})
	}
}

func TestTenantSandboxConfigStudioJSONBCompatibility(t *testing.T) {
	setAESKey(t)
	cfg := &TenantSandboxConfig{
		SandboxType: "e2b",
		Studio: &SandboxStudioConfig{
			Enabled:                true,
			MaxConcurrentTerminals: 3,
			AllowedExtensions:      []string{".pptx", ".xlsx"},
		},
	}

	raw, err := cfg.Value()
	require.NoError(t, err)
	var restored TenantSandboxConfig
	require.NoError(t, restored.Scan(raw))
	require.NotNil(t, restored.Studio)
	require.True(t, restored.Studio.Enabled)
	require.Equal(t, 3, restored.Studio.MaxConcurrentTerminals)
	require.Equal(t, []string{".pptx", ".xlsx"}, restored.Studio.AllowedExtensions)

	legacy, err := json.Marshal(map[string]any{"sandbox_type": "docker", "docker": map[string]any{"image": "safe:1"}})
	require.NoError(t, err)
	var fromLegacy TenantSandboxConfig
	require.NoError(t, fromLegacy.Scan(legacy))
	require.Nil(t, fromLegacy.Studio, "legacy JSON without studio must remain valid")
}
