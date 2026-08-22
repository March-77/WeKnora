// Package extension implements KnoraPlug's versioned plugin contract,
// persistence, lifecycle management, and isolated process-out runners.
package extension

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/distribution/reference"
	"github.com/docker/go-units"
	"github.com/google/jsonschema-go/jsonschema"
	"golang.org/x/mod/semver"
	"gopkg.in/yaml.v3"
)

const (
	ManifestAPIVersion = "weknora.io/plugin/v1alpha1"
	KindDatasource     = "DatasourcePlugin"
	ProtocolGRPC       = "grpc"

	NetworkNone      = "none"
	NetworkAllowlist = "allowlist"

	defaultMaxMemoryBytes = int64(1 << 30) // 1 GiB
	defaultMaxCPU         = 2.0
	defaultMaxTimeout     = 10 * time.Minute
	maxManifestBytes      = 1 << 20
	maxConfigSchemaBytes  = 2 << 20
	maxYAMLNodes          = 10000
	maxYAMLDepth          = 64
)

var (
	pluginIDPattern  = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9.-]{1,126}[a-z0-9])?$`)
	connectorPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,49}$`)
)

// Manifest is the on-disk plugin.yaml contract. It deliberately describes
// only declarative capabilities and constraints; secrets and tenant-specific
// datasource configuration are never stored in it.
type Manifest struct {
	APIVersion string           `yaml:"apiVersion" json:"apiVersion"`
	Kind       string           `yaml:"kind" json:"kind"`
	Metadata   ManifestMetadata `yaml:"metadata" json:"metadata"`
	Spec       ManifestSpec     `yaml:"spec" json:"spec"`
}

type ManifestMetadata struct {
	ID          string `yaml:"id" json:"id"`
	Name        string `yaml:"name" json:"name"`
	Version     string `yaml:"version" json:"version"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
}

type ManifestSpec struct {
	Protocol      string               `yaml:"protocol" json:"protocol"`
	Image         string               `yaml:"image" json:"image"`
	Entrypoint    string               `yaml:"entrypoint,omitempty" json:"entrypoint,omitempty"`
	Connector     DatasourceCapability `yaml:"connector" json:"connector"`
	Compatibility Compatibility        `yaml:"compatibility" json:"compatibility"`
	Permissions   PermissionSet        `yaml:"permissions" json:"permissions"`
	Resources     ResourceLimits       `yaml:"resources" json:"resources"`
	ConfigSchema  string               `yaml:"configSchema" json:"configSchema"`
	Capabilities  []string             `yaml:"capabilities,omitempty" json:"capabilities,omitempty"`
}

type DatasourceCapability struct {
	Type         string   `yaml:"type" json:"type"`
	AuthType     string   `yaml:"authType,omitempty" json:"authType,omitempty"`
	Capabilities []string `yaml:"capabilities,omitempty" json:"capabilities,omitempty"`
}

type Compatibility struct {
	WeKnora string `yaml:"weknora" json:"weknora"`
}

type PermissionSet struct {
	Network    NetworkPermission    `yaml:"network" json:"network"`
	Filesystem FilesystemPermission `yaml:"filesystem" json:"filesystem"`
	Secrets    []string             `yaml:"secrets,omitempty" json:"secrets,omitempty"`
}

type NetworkPermission struct {
	Mode  string   `yaml:"mode" json:"mode"`
	Hosts []string `yaml:"hosts,omitempty" json:"hosts,omitempty"`
}

type FilesystemPermission struct {
	Read  []string `yaml:"read,omitempty" json:"read,omitempty"`
	Write []string `yaml:"write,omitempty" json:"write,omitempty"`
}

type ResourceLimits struct {
	CPU         string `yaml:"cpu" json:"cpu"`
	Memory      string `yaml:"memory" json:"memory"`
	Timeout     string `yaml:"timeout" json:"timeout"`
	PIDs        int    `yaml:"pids,omitempty" json:"pids,omitempty"`
	OutputBytes int64  `yaml:"outputBytes,omitempty" json:"outputBytes,omitempty"`
}

// EffectiveResources is the validated, runtime-ready representation of the
// human-readable manifest resource section.
type EffectiveResources struct {
	CPUs        float64
	MemoryBytes int64
	Timeout     time.Duration
	PIDs        int
	OutputBytes int64
}

// ManifestValidationOptions lets operators place a stricter ceiling on plugin
// manifests. Zero values use secure built-in ceilings.
type ManifestValidationOptions struct {
	WeKnoraVersion string
	MaxCPU         float64
	MaxMemoryBytes int64
	MaxTimeout     time.Duration
	MaxPIDs        int
	MaxOutputBytes int64
}

// ManifestViolation is stable enough for API clients to attach a message to a
// form field without parsing an English error string.
type ManifestViolation struct {
	Field       string `json:"field"`
	Description string `json:"description"`
}

type ManifestValidationError struct {
	Violations []ManifestViolation `json:"violations"`
}

func (e *ManifestValidationError) Error() string {
	if e == nil || len(e.Violations) == 0 {
		return "invalid plugin manifest"
	}
	parts := make([]string, 0, len(e.Violations))
	for _, violation := range e.Violations {
		parts = append(parts, violation.Field+": "+violation.Description)
	}
	return "invalid plugin manifest: " + strings.Join(parts, "; ")
}

func ParseManifest(data []byte) (*Manifest, error) {
	if len(data) == 0 {
		return nil, errors.New("decode plugin manifest: document is empty")
	}
	if len(data) > maxManifestBytes {
		return nil, fmt.Errorf("decode plugin manifest: document exceeds %d bytes", maxManifestBytes)
	}

	// Inspect the YAML representation before decoding into typed fields. Aliases
	// are unnecessary in a small manifest and rejecting them closes the classic
	// alias-expansion resource-exhaustion class. A bounded node/depth walk also
	// guards deeply nested parser inputs.
	var document yaml.Node
	nodeDecoder := yaml.NewDecoder(strings.NewReader(string(data)))
	if err := nodeDecoder.Decode(&document); err != nil {
		return nil, fmt.Errorf("decode plugin manifest: %w", err)
	}
	if err := validateYAMLTree(&document, 0, new(int)); err != nil {
		return nil, fmt.Errorf("decode plugin manifest: %w", err)
	}
	var trailing yaml.Node
	if err := nodeDecoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, errors.New("decode plugin manifest: multiple YAML documents are not allowed")
		}
		return nil, fmt.Errorf("decode plugin manifest: %w", err)
	}

	var manifest Manifest
	decoder := yaml.NewDecoder(strings.NewReader(string(data)))
	decoder.KnownFields(true)
	if err := decoder.Decode(&manifest); err != nil {
		return nil, fmt.Errorf("decode plugin manifest: %w", err)
	}
	return &manifest, nil
}

func validateYAMLTree(node *yaml.Node, depth int, count *int) error {
	if node == nil {
		return nil
	}
	*count++
	if *count > maxYAMLNodes {
		return fmt.Errorf("document exceeds %d YAML nodes", maxYAMLNodes)
	}
	if depth > maxYAMLDepth {
		return fmt.Errorf("document exceeds YAML nesting depth %d", maxYAMLDepth)
	}
	if node.Kind == yaml.AliasNode || node.Anchor != "" {
		return errors.New("YAML aliases and anchors are not allowed")
	}
	for _, child := range node.Content {
		if err := validateYAMLTree(child, depth+1, count); err != nil {
			return err
		}
	}
	return nil
}

func ParseAndValidateManifest(data []byte, opts ManifestValidationOptions) (*Manifest, EffectiveResources, error) {
	manifest, err := ParseManifest(data)
	if err != nil {
		return nil, EffectiveResources{}, err
	}
	resources, err := manifest.Validate(opts)
	if err != nil {
		return nil, EffectiveResources{}, err
	}
	return manifest, resources, nil
}

func (m *Manifest) Validate(opts ManifestValidationOptions) (EffectiveResources, error) {
	var violations []ManifestViolation
	add := func(field, description string) {
		violations = append(violations, ManifestViolation{Field: field, Description: description})
	}

	if m == nil {
		return EffectiveResources{}, &ManifestValidationError{Violations: []ManifestViolation{{
			Field: "manifest", Description: "must not be null",
		}}}
	}
	if m.APIVersion != ManifestAPIVersion {
		add("apiVersion", fmt.Sprintf("must be %q", ManifestAPIVersion))
	}
	if m.Kind != KindDatasource {
		add("kind", fmt.Sprintf("must be %q", KindDatasource))
	}
	if !pluginIDPattern.MatchString(m.Metadata.ID) || !strings.Contains(m.Metadata.ID, ".") {
		add("metadata.id", "must be a lowercase reverse-DNS identifier")
	}
	if strings.TrimSpace(m.Metadata.Name) == "" {
		add("metadata.name", "is required")
	}
	version := normalizeSemver(m.Metadata.Version)
	if version == "" || !semver.IsValid(version) || semver.Prerelease(version) != "" {
		add("metadata.version", "must be a stable semantic version")
	}
	if m.Spec.Protocol != ProtocolGRPC {
		add("spec.protocol", fmt.Sprintf("must be %q", ProtocolGRPC))
	}
	if err := validateImageReference(m.Spec.Image); err != nil {
		add("spec.image", err.Error())
	}
	if m.Spec.Entrypoint != "" && !path.IsAbs(m.Spec.Entrypoint) {
		add("spec.entrypoint", "must be an absolute container path")
	}
	if !connectorPattern.MatchString(m.Spec.Connector.Type) {
		add("spec.connector.type", "must match ^[a-z][a-z0-9_]{1,49}$")
	}
	if strings.TrimSpace(m.Spec.Compatibility.WeKnora) == "" {
		add("spec.compatibility.weknora", "is required")
	} else if opts.WeKnoraVersion != "" {
		compatible, err := versionSatisfies(opts.WeKnoraVersion, m.Spec.Compatibility.WeKnora)
		if err != nil {
			add("spec.compatibility.weknora", err.Error())
		} else if !compatible {
			add("spec.compatibility.weknora", fmt.Sprintf("does not include WeKnora %s", opts.WeKnoraVersion))
		}
	}

	if m.Spec.Permissions.Network.Mode != NetworkNone && m.Spec.Permissions.Network.Mode != NetworkAllowlist {
		add("spec.permissions.network.mode", "must be none or allowlist")
	}
	if m.Spec.Permissions.Network.Mode == NetworkNone && len(m.Spec.Permissions.Network.Hosts) > 0 {
		add("spec.permissions.network.hosts", "must be empty when network mode is none")
	}
	if m.Spec.Permissions.Network.Mode == NetworkAllowlist && len(m.Spec.Permissions.Network.Hosts) == 0 {
		add("spec.permissions.network.hosts", "must contain at least one host in allowlist mode")
	}
	for i, host := range m.Spec.Permissions.Network.Hosts {
		if err := validateAllowedHost(host); err != nil {
			add(fmt.Sprintf("spec.permissions.network.hosts[%d]", i), err.Error())
		}
	}
	for _, item := range []struct {
		name  string
		paths []string
	}{
		{name: "read", paths: m.Spec.Permissions.Filesystem.Read},
		{name: "write", paths: m.Spec.Permissions.Filesystem.Write},
	} {
		for i, declaredPath := range item.paths {
			if err := validateWorkspacePath(declaredPath); err != nil {
				add(fmt.Sprintf("spec.permissions.filesystem.%s[%d]", item.name, i), err.Error())
			}
		}
	}
	for i, secret := range m.Spec.Permissions.Secrets {
		if !connectorPattern.MatchString(secret) {
			add(fmt.Sprintf("spec.permissions.secrets[%d]", i), "must be a lowercase snake_case name")
		}
	}

	if m.Spec.ConfigSchema == "" {
		add("spec.configSchema", "is required")
	} else if clean := path.Clean(m.Spec.ConfigSchema); clean != m.Spec.ConfigSchema || path.IsAbs(clean) || strings.HasPrefix(clean, "../") || !strings.HasSuffix(clean, ".json") {
		add("spec.configSchema", "must be a clean relative .json path without traversal")
	}

	resources, resourceViolations := validateResources(m.Spec.Resources, opts)
	violations = append(violations, resourceViolations...)

	if len(violations) > 0 {
		return EffectiveResources{}, &ManifestValidationError{Violations: violations}
	}
	m.Spec.Capabilities = uniqueSorted(m.Spec.Capabilities)
	m.Spec.Connector.Capabilities = uniqueSorted(m.Spec.Connector.Capabilities)
	m.Spec.Permissions.Network.Hosts = uniqueSorted(m.Spec.Permissions.Network.Hosts)
	m.Spec.Permissions.Filesystem.Read = uniqueSorted(m.Spec.Permissions.Filesystem.Read)
	m.Spec.Permissions.Filesystem.Write = uniqueSorted(m.Spec.Permissions.Filesystem.Write)
	m.Spec.Permissions.Secrets = uniqueSorted(m.Spec.Permissions.Secrets)
	return resources, nil
}

func validateResources(resources ResourceLimits, opts ManifestValidationOptions) (EffectiveResources, []ManifestViolation) {
	maxCPU := opts.MaxCPU
	if maxCPU <= 0 {
		maxCPU = defaultMaxCPU
	}
	maxMemory := opts.MaxMemoryBytes
	if maxMemory <= 0 {
		maxMemory = defaultMaxMemoryBytes
	}
	maxTimeout := opts.MaxTimeout
	if maxTimeout <= 0 {
		maxTimeout = defaultMaxTimeout
	}
	maxPIDs := opts.MaxPIDs
	if maxPIDs <= 0 {
		maxPIDs = 256
	}
	maxOutput := opts.MaxOutputBytes
	if maxOutput <= 0 {
		maxOutput = 64 << 20
	}

	var violations []ManifestViolation
	cpu, err := strconv.ParseFloat(strings.TrimSpace(resources.CPU), 64)
	if err != nil || cpu <= 0 || cpu > maxCPU {
		violations = append(violations, ManifestViolation{"spec.resources.cpu", fmt.Sprintf("must be > 0 and <= %.2f", maxCPU)})
	}
	memory, err := units.RAMInBytes(strings.TrimSpace(resources.Memory))
	if err != nil || memory <= 0 || memory > maxMemory {
		violations = append(violations, ManifestViolation{"spec.resources.memory", fmt.Sprintf("must be > 0 and <= %s", units.BytesSize(float64(maxMemory)))})
	}
	timeout, err := time.ParseDuration(strings.TrimSpace(resources.Timeout))
	if err != nil || timeout <= 0 || timeout > maxTimeout {
		violations = append(violations, ManifestViolation{"spec.resources.timeout", fmt.Sprintf("must be > 0 and <= %s", maxTimeout)})
	}
	pids := resources.PIDs
	if pids == 0 {
		pids = 128
	}
	if pids < 1 || pids > maxPIDs {
		violations = append(violations, ManifestViolation{"spec.resources.pids", fmt.Sprintf("must be between 1 and %d", maxPIDs)})
	}
	output := resources.OutputBytes
	if output == 0 {
		output = 16 << 20
	}
	if output < 1 || output > maxOutput {
		violations = append(violations, ManifestViolation{"spec.resources.outputBytes", fmt.Sprintf("must be between 1 and %d", maxOutput)})
	}
	if len(violations) > 0 {
		return EffectiveResources{}, violations
	}
	return EffectiveResources{CPUs: cpu, MemoryBytes: memory, Timeout: timeout, PIDs: pids, OutputBytes: output}, nil
}

func validateAllowedHost(value string) error {
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(value), "."))
	if host == "" {
		return errors.New("must not be empty")
	}
	if strings.ContainsAny(host, "*/: ") {
		return errors.New("must be an exact DNS hostname without wildcard, scheme, or port")
	}
	if net.ParseIP(host) != nil {
		return errors.New("IP literals are not allowed; declare an exact DNS hostname")
	}
	if parsed, err := url.Parse("https://" + host); err != nil || parsed.Hostname() != host || !strings.Contains(host, ".") {
		return errors.New("must be a valid fully-qualified DNS hostname")
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return errors.New("must be a valid fully-qualified DNS hostname")
		}
		for _, char := range label {
			if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' {
				return errors.New("must be a valid fully-qualified DNS hostname")
			}
		}
	}
	return nil
}

func validateImageReference(value string) error {
	value = strings.TrimSpace(value)
	parsed, err := reference.ParseNormalizedNamed(value)
	if err != nil {
		return fmt.Errorf("must be a valid OCI image reference: %v", err)
	}
	digested, ok := parsed.(reference.Digested)
	if !ok {
		return errors.New("must be pinned by a sha256 digest, not a mutable tag")
	}
	digest := digested.Digest()
	if digest.Algorithm().String() != "sha256" || len(digest.Encoded()) != 64 || digest.String() != strings.ToLower(digest.String()) {
		return errors.New("must be pinned by a lowercase sha256 digest")
	}
	return nil
}

func validateWorkspacePath(value string) error {
	if value == "" || !path.IsAbs(value) || path.Clean(value) != value {
		return errors.New("must be a clean absolute container path")
	}
	if value != "/workspace/state" && !strings.HasPrefix(value, "/workspace/state/") {
		return errors.New("must stay within /workspace/state")
	}
	return nil
}

func normalizeSemver(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if !strings.HasPrefix(value, "v") {
		value = "v" + value
	}
	return value
}

// versionSatisfies supports the deliberately small compatibility grammar used
// by plugin.yaml: whitespace-separated comparisons such as
// ">=0.7.0 <0.9.0", or a single exact semantic version.
func versionSatisfies(version, constraint string) (bool, error) {
	version = normalizeSemver(version)
	if !semver.IsValid(version) {
		return false, fmt.Errorf("host version %q is not semantic", strings.TrimPrefix(version, "v"))
	}
	parts := strings.Fields(constraint)
	if len(parts) == 0 {
		return false, errors.New("must contain at least one semantic-version comparison")
	}
	for _, part := range parts {
		op := "="
		raw := part
		for _, candidate := range []string{">=", "<=", ">", "<", "="} {
			if strings.HasPrefix(part, candidate) {
				op = candidate
				raw = strings.TrimPrefix(part, candidate)
				break
			}
		}
		want := normalizeSemver(raw)
		if !semver.IsValid(want) {
			return false, fmt.Errorf("contains invalid semantic version %q", raw)
		}
		comparison := semver.Compare(version, want)
		matches := map[string]bool{
			"=": comparison == 0, ">": comparison > 0, ">=": comparison >= 0,
			"<": comparison < 0, "<=": comparison <= 0,
		}[op]
		if !matches {
			return false, nil
		}
	}
	return true, nil
}

func uniqueSorted(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || slices.Contains(result, value) {
			continue
		}
		result = append(result, value)
	}
	slices.Sort(result)
	return result
}

func ValidateConfigSchema(schemaJSON []byte) (*jsonschema.Resolved, error) {
	if len(schemaJSON) == 0 {
		return nil, errors.New("config schema is empty")
	}
	if len(schemaJSON) > maxConfigSchemaBytes {
		return nil, fmt.Errorf("config schema exceeds %d bytes", maxConfigSchemaBytes)
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal(schemaJSON, &schema); err != nil {
		return nil, fmt.Errorf("decode config schema: %w", err)
	}
	resolved, err := schema.Resolve(&jsonschema.ResolveOptions{
		Loader: func(uri *url.URL) (*jsonschema.Schema, error) {
			return nil, fmt.Errorf("external schema reference %q is not allowed", uri.String())
		},
	})
	if err != nil {
		return nil, fmt.Errorf("resolve config schema: %w", err)
	}
	return resolved, nil
}

func ValidateConfigJSON(resolved *jsonschema.Resolved, configJSON []byte) error {
	if resolved == nil {
		return errors.New("config schema is not compiled")
	}
	var value any
	if err := json.Unmarshal(configJSON, &value); err != nil {
		return fmt.Errorf("decode config: %w", err)
	}
	if err := resolved.Validate(value); err != nil {
		return fmt.Errorf("validate config: %w", err)
	}
	return nil
}

func ManifestDigest(m *Manifest) (string, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}
