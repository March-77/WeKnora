package types

import (
	"fmt"
	"strings"
)

const (
	DefaultSandboxStudioMaxConcurrentTerminals       = 2
	DefaultSandboxStudioIdleTimeoutSec               = 10 * 60
	DefaultSandboxStudioMaxRuntimeSec                = 60 * 60
	DefaultSandboxStudioMaxFileSizeBytes       int64 = 50 * 1024 * 1024
	DefaultSandboxStudioMaxTotalBytes          int64 = 200 * 1024 * 1024
	DefaultSandboxStudioMaxFiles                     = 200
	DefaultSandboxStudioOutputRingBytes              = 1024 * 1024
	DefaultSandboxStudioMaxCPUTimeMillis       int64 = 30 * 60 * 1000
	DefaultSandboxStudioMaxMemoryBytes         int64 = 2 * 1024 * 1024 * 1024
	DefaultSandboxStudioMaxDiskBytes           int64 = 200 * 1024 * 1024

	maxSandboxStudioConcurrentTerminals       = 16
	maxSandboxStudioTimeoutSec                = 24 * 60 * 60
	maxSandboxStudioFileSizeBytes       int64 = 1024 * 1024 * 1024
	maxSandboxStudioTotalBytes          int64 = 10 * 1024 * 1024 * 1024
	maxSandboxStudioFiles                     = 10_000
	minSandboxStudioOutputRingBytes           = 64 * 1024
	maxSandboxStudioOutputRingBytes           = 16 * 1024 * 1024
	maxSandboxStudioCPUTimeMillis       int64 = 24 * 60 * 60 * 1000
	maxSandboxStudioMemoryBytes         int64 = 64 * 1024 * 1024 * 1024
	maxSandboxStudioDiskBytes           int64 = 10 * 1024 * 1024 * 1024
)

var defaultSandboxStudioAllowedExtensions = []string{
	".pptx", ".xlsx", ".html", ".htm",
	".json", ".csv", ".txt", ".md",
	".png", ".jpg", ".jpeg", ".webp", ".pdf",
}

// SandboxStudioConfig controls the optional interactive terminal and managed
// output workspace. Numeric zero values select safe defaults; negative values
// are invalid. AllowedExtensions is normalized to lowercase dot-prefixed
// suffixes by EffectiveSandboxStudioConfig.
type SandboxStudioConfig struct {
	Enabled                bool     `json:"enabled"`
	MaxConcurrentTerminals int      `json:"max_concurrent_terminals,omitempty"`
	IdleTimeoutSec         int      `json:"idle_timeout_sec,omitempty"`
	MaxRuntimeSec          int      `json:"max_runtime_sec,omitempty"`
	MaxFileSizeBytes       int64    `json:"max_file_size_bytes,omitempty"`
	MaxTotalBytes          int64    `json:"max_total_bytes,omitempty"`
	MaxFiles               int      `json:"max_files,omitempty"`
	AllowedExtensions      []string `json:"allowed_extensions,omitempty"`
	OutputRingBytes        int      `json:"output_ring_bytes,omitempty"`
	MaxCPUTimeMillis       int64    `json:"max_cpu_time_millis,omitempty"`
	MaxMemoryBytes         int64    `json:"max_memory_bytes,omitempty"`
	MaxDiskBytes           int64    `json:"max_disk_bytes,omitempty"`
}

// DefaultSandboxStudioConfig returns a fresh, disabled configuration. Limits
// are deliberately finite so enabling Studio without tuning it cannot create
// unbounded terminals, runtime, storage, file count, or retained output.
func DefaultSandboxStudioConfig() *SandboxStudioConfig {
	return &SandboxStudioConfig{
		Enabled:                false,
		MaxConcurrentTerminals: DefaultSandboxStudioMaxConcurrentTerminals,
		IdleTimeoutSec:         DefaultSandboxStudioIdleTimeoutSec,
		MaxRuntimeSec:          DefaultSandboxStudioMaxRuntimeSec,
		MaxFileSizeBytes:       DefaultSandboxStudioMaxFileSizeBytes,
		MaxTotalBytes:          DefaultSandboxStudioMaxTotalBytes,
		MaxFiles:               DefaultSandboxStudioMaxFiles,
		AllowedExtensions:      append([]string(nil), defaultSandboxStudioAllowedExtensions...),
		OutputRingBytes:        DefaultSandboxStudioOutputRingBytes,
		MaxCPUTimeMillis:       DefaultSandboxStudioMaxCPUTimeMillis,
		MaxMemoryBytes:         DefaultSandboxStudioMaxMemoryBytes,
		MaxDiskBytes:           DefaultSandboxStudioMaxDiskBytes,
	}
}

// EffectiveSandboxStudioConfig returns a normalized copy, leaving the source
// untouched. A nil config is equivalent to the disabled safe default.
func EffectiveSandboxStudioConfig(source *SandboxStudioConfig) *SandboxStudioConfig {
	effective := DefaultSandboxStudioConfig()
	if source == nil {
		return effective
	}

	effective.Enabled = source.Enabled
	if source.MaxConcurrentTerminals != 0 {
		effective.MaxConcurrentTerminals = source.MaxConcurrentTerminals
	}
	if source.IdleTimeoutSec != 0 {
		effective.IdleTimeoutSec = source.IdleTimeoutSec
	}
	if source.MaxRuntimeSec != 0 {
		effective.MaxRuntimeSec = source.MaxRuntimeSec
	}
	if source.MaxFileSizeBytes != 0 {
		effective.MaxFileSizeBytes = source.MaxFileSizeBytes
	}
	if source.MaxTotalBytes != 0 {
		effective.MaxTotalBytes = source.MaxTotalBytes
	}
	if source.MaxFiles != 0 {
		effective.MaxFiles = source.MaxFiles
	}
	if source.AllowedExtensions != nil {
		effective.AllowedExtensions = normalizeStudioExtensions(source.AllowedExtensions)
	}
	if source.OutputRingBytes != 0 {
		effective.OutputRingBytes = source.OutputRingBytes
	}
	if source.MaxCPUTimeMillis != 0 {
		effective.MaxCPUTimeMillis = source.MaxCPUTimeMillis
	}
	if source.MaxMemoryBytes != 0 {
		effective.MaxMemoryBytes = source.MaxMemoryBytes
	}
	if source.MaxDiskBytes != 0 {
		effective.MaxDiskBytes = source.MaxDiskBytes
	}
	return effective
}

// Validate checks the effective configuration and rejects values that would
// disable a bound through negative values or raise it beyond a defensive cap.
func (c *SandboxStudioConfig) Validate() error {
	if c == nil {
		return nil
	}
	if c.MaxConcurrentTerminals < 0 || c.IdleTimeoutSec < 0 || c.MaxRuntimeSec < 0 ||
		c.MaxFileSizeBytes < 0 || c.MaxTotalBytes < 0 || c.MaxFiles < 0 || c.OutputRingBytes < 0 ||
		c.MaxCPUTimeMillis < 0 || c.MaxMemoryBytes < 0 || c.MaxDiskBytes < 0 {
		return fmt.Errorf("sandbox studio limits must not be negative")
	}
	for _, ext := range c.AllowedExtensions {
		if err := validateStudioExtension(ext); err != nil {
			return err
		}
	}

	effective := EffectiveSandboxStudioConfig(c)
	if effective.MaxConcurrentTerminals < 1 || effective.MaxConcurrentTerminals > maxSandboxStudioConcurrentTerminals {
		return fmt.Errorf("max_concurrent_terminals must be between 1 and %d", maxSandboxStudioConcurrentTerminals)
	}
	if effective.IdleTimeoutSec < 30 || effective.IdleTimeoutSec > maxSandboxStudioTimeoutSec {
		return fmt.Errorf("idle_timeout_sec must be between 30 and %d", maxSandboxStudioTimeoutSec)
	}
	if effective.MaxRuntimeSec < 60 || effective.MaxRuntimeSec > maxSandboxStudioTimeoutSec {
		return fmt.Errorf("max_runtime_sec must be between 60 and %d", maxSandboxStudioTimeoutSec)
	}
	if effective.IdleTimeoutSec > effective.MaxRuntimeSec {
		return fmt.Errorf("idle_timeout_sec must not exceed max_runtime_sec")
	}
	if effective.MaxFileSizeBytes < 1 || effective.MaxFileSizeBytes > maxSandboxStudioFileSizeBytes {
		return fmt.Errorf("max_file_size_bytes must be between 1 and %d", maxSandboxStudioFileSizeBytes)
	}
	if effective.MaxTotalBytes < 1 || effective.MaxTotalBytes > maxSandboxStudioTotalBytes {
		return fmt.Errorf("max_total_bytes must be between 1 and %d", maxSandboxStudioTotalBytes)
	}
	if effective.MaxFileSizeBytes > effective.MaxTotalBytes {
		return fmt.Errorf("max_file_size_bytes must not exceed max_total_bytes")
	}
	if effective.MaxFiles < 1 || effective.MaxFiles > maxSandboxStudioFiles {
		return fmt.Errorf("max_files must be between 1 and %d", maxSandboxStudioFiles)
	}
	if effective.OutputRingBytes < minSandboxStudioOutputRingBytes || effective.OutputRingBytes > maxSandboxStudioOutputRingBytes {
		return fmt.Errorf("output_ring_bytes must be between %d and %d", minSandboxStudioOutputRingBytes, maxSandboxStudioOutputRingBytes)
	}
	if effective.MaxCPUTimeMillis < 1000 || effective.MaxCPUTimeMillis > maxSandboxStudioCPUTimeMillis {
		return fmt.Errorf("max_cpu_time_millis must be between 1000 and %d", maxSandboxStudioCPUTimeMillis)
	}
	if effective.MaxMemoryBytes < 64*1024*1024 || effective.MaxMemoryBytes > maxSandboxStudioMemoryBytes {
		return fmt.Errorf("max_memory_bytes must be between %d and %d", int64(64*1024*1024), maxSandboxStudioMemoryBytes)
	}
	if effective.MaxDiskBytes < 1024*1024 || effective.MaxDiskBytes > maxSandboxStudioDiskBytes {
		return fmt.Errorf("max_disk_bytes must be between %d and %d", int64(1024*1024), maxSandboxStudioDiskBytes)
	}
	if effective.MaxTotalBytes > effective.MaxDiskBytes {
		return fmt.Errorf("max_total_bytes must not exceed max_disk_bytes")
	}
	return nil
}

func normalizeStudioExtensions(source []string) []string {
	result := make([]string, 0, len(source))
	seen := make(map[string]struct{}, len(source))
	for _, raw := range source {
		ext := strings.ToLower(strings.TrimSpace(raw))
		if ext != "" && !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		if _, exists := seen[ext]; exists {
			continue
		}
		seen[ext] = struct{}{}
		result = append(result, ext)
	}
	return result
}

func validateStudioExtension(raw string) error {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" {
		return fmt.Errorf("allowed_extensions must not contain an empty extension")
	}
	if !strings.HasPrefix(value, ".") {
		value = "." + value
	}
	if len(value) > 32 || value == "." || strings.Contains(value, "..") {
		return fmt.Errorf("invalid allowed extension %q", raw)
	}
	for _, char := range value[1:] {
		if (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') ||
			char == '.' || char == '+' || char == '-' || char == '_' {
			continue
		}
		return fmt.Errorf("invalid allowed extension %q", raw)
	}
	return nil
}
