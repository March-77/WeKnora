package config

import (
	"path/filepath"
	"testing"
	"time"
)

func TestApplyExtensionDefaultsAndEnvOverrides(t *testing.T) {
	t.Setenv("WEKNORA_EXTENSIONS_ENABLED", "true")
	t.Setenv("WEKNORA_EXTENSIONS_DOCKER_BINARY", "/opt/runner/docker")
	t.Setenv("WEKNORA_EXTENSIONS_STATE_DIR", "/var/lib/weknora/plugins")
	t.Setenv("WEKNORA_EXTENSIONS_RUNTIME_DIR", "/run/weknora/plugins")
	t.Setenv("WEKNORA_EXTENSIONS_NODE_ID", "runner-a")
	cfg := &Config{}
	applyExtensionDefaults(cfg)

	if cfg.Extensions == nil || !cfg.Extensions.Enabled {
		t.Fatal("extension defaults did not create/enable config")
	}
	if cfg.Extensions.Runtime != "docker" || cfg.Extensions.DockerBinary != "/opt/runner/docker" {
		t.Fatalf("runtime defaults = %#v", cfg.Extensions)
	}
	if cfg.Extensions.StateDir != "/var/lib/weknora/plugins" || cfg.Extensions.RuntimeDir != "/run/weknora/plugins" {
		t.Fatalf("extension directories = %#v", cfg.Extensions)
	}
	if cfg.Extensions.NodeID != "runner-a" || cfg.Extensions.SecretTTL != 2*time.Minute {
		t.Fatalf("extension identity/ttl = %#v", cfg.Extensions)
	}
	if err := ValidateConfig(cfg); err != nil {
		t.Fatalf("valid extension defaults rejected: %v", err)
	}
}

func TestExtensionDefaultsUsePortablePathsAndFailInvalidRuntime(t *testing.T) {
	cfg := &Config{}
	applyExtensionDefaults(cfg)
	if filepath.Base(cfg.Extensions.StateDir) != "plugins" || filepath.Base(cfg.Extensions.RuntimeDir) != "weknora-plugin-runtime" {
		t.Fatalf("unexpected default directories: %#v", cfg.Extensions)
	}
	cfg.Extensions.Runtime = "host-process"
	if err := ValidateConfig(cfg); err == nil {
		t.Fatal("unsupported extension runtime accepted")
	}
}
