package extension

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/distribution/reference"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	"golang.org/x/mod/semver"
)

var (
	ErrPluginCatalogNotFound       = errors.New("plugin catalog not found")
	ErrPluginInstanceNotFound      = errors.New("plugin instance not found")
	ErrPluginConnectorConflict     = errors.New("plugin connector type is already owned")
	ErrPluginInfoMismatch          = errors.New("plugin runtime information does not match catalog")
	ErrPluginUnhealthy             = errors.New("plugin runtime is unhealthy")
	ErrPluginSecretInConfig        = errors.New("plugin instance config contains a declared secret")
	ErrPluginRuntimeOwnedByOther   = errors.New("plugin runtime is owned by another node")
	ErrPluginPreviousRevisionEmpty = errors.New("plugin instance has no previous revision")
)

type ManagerOptions struct {
	WeKnoraVersion string
	NodeID         string
	CallTimeout    time.Duration
	DrainTimeout   time.Duration
	Validation     ManifestValidationOptions
	Audit          interfaces.AuditLogService
}

type InstallCatalogRequest struct {
	ManifestYAML []byte
	ConfigSchema []byte
	CreatedBy    string
}

type CreateInstanceRequest struct {
	TenantID uint64
	PluginID string
	Name     string
	Config   []byte
	ActorID  string
}

type PluginHealth struct {
	InstanceID string                    `json:"instance_id"`
	State      string                    `json:"state"`
	Message    string                    `json:"message"`
	CheckedAt  time.Time                 `json:"checked_at"`
	Runtime    RuntimeInspection         `json:"runtime"`
	Metrics    *pluginv1.MetricsResponse `json:"metrics,omitempty"`
}

type managedBinding struct {
	instanceID string
	revision   uint64
	binding    *PluginBinding
}

type Manager struct {
	repo     interfaces.PluginRepository
	runner   Runner
	registry *datasource.ConnectorRegistry
	opts     ManagerOptions

	mu        sync.RWMutex
	owners    map[string]string
	bindings  map[bindingKey]*managedBinding
	instances sync.Map
	closed    bool
}

type bindingKey struct {
	tenantID      uint64
	connectorType string
}

func NewManager(
	repo interfaces.PluginRepository,
	runner Runner,
	registry *datasource.ConnectorRegistry,
	opts ManagerOptions,
) (*Manager, error) {
	if repo == nil || runner == nil || registry == nil {
		return nil, errors.New("plugin repository, runner, and connector registry are required")
	}
	if opts.CallTimeout <= 0 {
		opts.CallTimeout = 30 * time.Second
	}
	if opts.DrainTimeout <= 0 {
		opts.DrainTimeout = 30 * time.Second
	}
	if strings.TrimSpace(opts.NodeID) == "" {
		hostname, _ := os.Hostname()
		opts.NodeID = strings.TrimSpace(hostname)
		if opts.NodeID == "" {
			opts.NodeID = "weknora"
		}
	}
	if opts.Validation.WeKnoraVersion == "" {
		opts.Validation.WeKnoraVersion = opts.WeKnoraVersion
	}
	return &Manager{
		repo: repo, runner: runner, registry: registry, opts: opts,
		owners: make(map[string]string), bindings: make(map[bindingKey]*managedBinding),
	}, nil
}

// Hydrate restores dynamic connector adapters from immutable catalog rows.
// Runtime processes are deliberately not trusted across a control-plane
// restart; Start reconciles a stale durable runtime reference before serving
// datasource traffic again.
func (m *Manager) Hydrate(ctx context.Context) error {
	catalogs, err := m.repo.ListLatestCatalogs(ctx)
	if err != nil {
		return fmt.Errorf("list plugin catalogs: %w", err)
	}
	for _, catalog := range catalogs {
		if err := m.ensureCatalogRegistered(catalog); err != nil {
			return fmt.Errorf("hydrate plugin %q: %w", catalog.PluginID, err)
		}
	}
	return nil
}

func (m *Manager) InstallCatalog(
	ctx context.Context, req InstallCatalogRequest,
) (*types.PluginCatalog, error) {
	manifest, resources, err := ParseAndValidateManifest(req.ManifestYAML, m.opts.Validation)
	if err != nil {
		return nil, err
	}
	_ = resources
	if _, err := ValidateConfigSchema(req.ConfigSchema); err != nil {
		return nil, err
	}
	manifestDigest, err := ManifestDigest(manifest)
	if err != nil {
		return nil, fmt.Errorf("digest plugin manifest: %w", err)
	}
	manifestJSON, err := json.Marshal(manifest)
	if err != nil {
		return nil, fmt.Errorf("encode plugin manifest: %w", err)
	}
	imageDigest, err := digestFromImage(manifest.Spec.Image)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrRuntimeUnavailable
	}
	if owner := m.owners[manifest.Spec.Connector.Type]; owner != "" && owner != manifest.Metadata.ID {
		return nil, fmt.Errorf("%w: %s", ErrPluginConnectorConflict, manifest.Spec.Connector.Type)
	}
	if _, err := m.registry.Get(manifest.Spec.Connector.Type); err == nil && m.owners[manifest.Spec.Connector.Type] == "" {
		return nil, fmt.Errorf("%w: %s", ErrPluginConnectorConflict, manifest.Spec.Connector.Type)
	} else if err != nil && !errors.Is(err, datasource.ErrConnectorNotFound) {
		return nil, err
	}

	latest, err := m.repo.GetLatestCatalogRevision(ctx, manifest.Metadata.ID)
	if err != nil {
		return nil, err
	}
	if latest != nil {
		if latest.ManifestDigest == manifestDigest && latest.ImageDigest == imageDigest &&
			jsonEqual(latest.ConfigSchema, req.ConfigSchema) {
			return latest, nil
		}
		if latest.ConnectorType != manifest.Spec.Connector.Type {
			return nil, errors.New("a plugin cannot change connector type across revisions")
		}
		if semver.Compare(normalizeSemver(manifest.Metadata.Version), normalizeSemver(latest.Version)) <= 0 {
			return nil, errors.New("plugin version must increase for a new catalog revision")
		}
	}
	revision := uint64(1)
	if latest != nil {
		revision = latest.Revision + 1
	}
	catalog := &types.PluginCatalog{
		PluginID: manifest.Metadata.ID, Revision: revision,
		APIVersion: manifest.APIVersion, Kind: manifest.Kind,
		ConnectorType: manifest.Spec.Connector.Type, Name: manifest.Metadata.Name,
		Version: manifest.Metadata.Version, Image: manifest.Spec.Image, ImageDigest: imageDigest,
		ManifestDigest: manifestDigest, Entrypoint: manifest.Spec.Entrypoint,
		Manifest: types.JSON(manifestJSON), ConfigSchema: cloneJSON(req.ConfigSchema),
		CreatedBy: strings.TrimSpace(req.CreatedBy),
	}
	if err := m.repo.CreateCatalogRevision(ctx, catalog); err != nil {
		return nil, fmt.Errorf("create plugin catalog revision: %w", err)
	}
	if err := m.registerCatalogLocked(catalog, manifest); err != nil {
		return nil, err
	}
	// The catalog revision is already durable. Audit delivery is deliberately
	// best-effort so a sink outage cannot turn a committed install into an
	// apparent failure that callers may retry.
	_ = m.audit(ctx, 0, req.CreatedBy, types.AuditActionPluginCatalogInstalled, "catalog", manifest.Metadata.ID,
		map[string]any{"revision": revision, "version": manifest.Metadata.Version, "image_digest": imageDigest, "connector_type": manifest.Spec.Connector.Type}, types.AuditOutcomeSuccess)
	return catalog, nil
}

func (m *Manager) CreateInstance(
	ctx context.Context, req CreateInstanceRequest,
) (*types.PluginInstance, error) {
	if req.TenantID == 0 || strings.TrimSpace(req.PluginID) == "" || strings.TrimSpace(req.Name) == "" {
		return nil, errors.New("tenant_id, plugin_id, and instance name are required")
	}
	catalog, err := m.repo.GetLatestCatalogRevision(ctx, req.PluginID)
	if err != nil {
		return nil, err
	}
	if catalog == nil {
		return nil, ErrPluginCatalogNotFound
	}
	manifest, _, _, err := m.loadCatalog(catalog)
	if err != nil {
		return nil, err
	}
	config, err := validatePersistedConfig(req.Config, manifest.Spec.Permissions.Secrets)
	if err != nil {
		return nil, err
	}
	instance := &types.PluginInstance{
		TenantID: req.TenantID, PluginID: req.PluginID, Name: strings.TrimSpace(req.Name),
		CatalogRevision: catalog.Revision, ActiveDigest: catalog.ImageDigest,
		State: types.PluginInstanceStateInstalled, Config: config,
	}
	if err := m.repo.CreateInstance(ctx, instance); err != nil {
		return nil, fmt.Errorf("create plugin instance: %w", err)
	}
	// As above, event and audit sinks run after the instance commit and cannot
	// safely be surfaced as an installation failure.
	_ = m.recordEvent(ctx, instance, catalog, types.PluginEventInstalled, types.PluginEventOutcomeSuccess,
		req.ActorID, "plugin instance installed", nil)
	_ = m.audit(ctx, req.TenantID, req.ActorID, types.AuditActionPluginInstanceInstalled, "plugin", instance.ID,
		map[string]any{"plugin_id": instance.PluginID, "revision": instance.CatalogRevision}, types.AuditOutcomeSuccess)
	return instance, nil
}

func (m *Manager) Start(
	ctx context.Context, tenantID uint64, instanceID, actorID string,
) (*types.PluginInstance, error) {
	unlock := m.lockInstance(instanceID)
	defer unlock()
	return m.startLocked(ctx, tenantID, instanceID, actorID)
}

func (m *Manager) startLocked(
	ctx context.Context, tenantID uint64, instanceID, actorID string,
) (*types.PluginInstance, error) {
	instance, err := m.requireInstance(ctx, tenantID, instanceID)
	if err != nil {
		return nil, err
	}
	catalog, err := m.requireCatalog(ctx, instance.PluginID, instance.CatalogRevision)
	if err != nil {
		return nil, err
	}
	existingBinding := m.bindingFor(tenantID, catalog.ConnectorType)
	if existing := existingBinding; existing != nil &&
		existing.instanceID == instanceID && instance.ObservedGeneration == instance.Generation {
		return instance, nil
	}
	if instance.RuntimeRef != "" && existingBinding == nil {
		if instance.NodeID != "" && instance.NodeID != m.opts.NodeID {
			return nil, ErrPluginRuntimeOwnedByOther
		}
		_ = m.runner.Stop(ctx, instance.RuntimeRef)
	}
	if err := m.repo.CompareAndSwapInstanceState(ctx, tenantID, instanceID, instance.State,
		types.PluginInstanceStateStarting, "starting isolated runtime"); err != nil {
		return nil, err
	}
	candidate, err := m.startCandidate(ctx, instance, catalog, instance.Generation)
	if err != nil {
		m.failStarting(ctx, instance, catalog, actorID, err)
		return nil, err
	}
	now := time.Now().UTC()
	observation := types.PluginRuntimeObservation{
		State: types.PluginInstanceStateRunning, RuntimeRef: candidate.binding.Runtime.RuntimeRef,
		NodeID: m.opts.NodeID, ObservedGeneration: instance.Generation,
		StatusMessage: "healthy", LastHealthAt: &now, StartedAt: &now,
	}
	if err := m.repo.UpdateInstanceRuntime(ctx, tenantID, instanceID,
		types.PluginInstanceStateStarting, observation); err != nil {
		_ = candidate.binding.Runtime.Stop(context.Background())
		return nil, err
	}
	old := m.publishBinding(tenantID, catalog.ConnectorType, candidate)
	m.drainAndStop(old)
	fresh, err := m.requireInstance(ctx, tenantID, instanceID)
	if err != nil {
		return nil, err
	}
	policyDetails := map[string]any{
		"image_digest":     catalog.ImageDigest,
		"network_mode":     candidate.binding.Manifest.Spec.Permissions.Network.Mode,
		"egress_allowlist": slices.Clone(candidate.binding.Manifest.Spec.Permissions.Network.Hosts),
	}
	_ = m.recordEvent(ctx, fresh, catalog, types.PluginEventStarted, types.PluginEventOutcomeSuccess, actorID, "plugin runtime healthy", policyDetails)
	_ = m.audit(ctx, tenantID, actorID, types.AuditActionPluginStarted, "plugin", instanceID,
		map[string]any{
			"plugin_id": instance.PluginID, "revision": instance.CatalogRevision,
			"runtime_ref":      candidate.binding.Runtime.RuntimeRef,
			"image_digest":     catalog.ImageDigest,
			"network_mode":     policyDetails["network_mode"],
			"egress_allowlist": policyDetails["egress_allowlist"],
		}, types.AuditOutcomeSuccess)
	return fresh, nil
}

func (m *Manager) UpdateConfig(
	ctx context.Context, tenantID uint64, instanceID string, config []byte, actorID string,
) (*types.PluginInstance, error) {
	unlock := m.lockInstance(instanceID)
	defer unlock()
	instance, err := m.requireInstance(ctx, tenantID, instanceID)
	if err != nil {
		return nil, err
	}
	catalog, err := m.requireCatalog(ctx, instance.PluginID, instance.CatalogRevision)
	if err != nil {
		return nil, err
	}
	manifest, _, _, err := m.loadCatalog(catalog)
	if err != nil {
		return nil, err
	}
	validated, err := validatePersistedConfig(config, manifest.Spec.Permissions.Secrets)
	if err != nil {
		return nil, err
	}
	updated, err := m.repo.UpdateInstanceConfig(ctx, tenantID, instanceID, validated)
	if err != nil {
		return nil, err
	}
	if !updated {
		return nil, ErrPluginInstanceNotFound
	}
	fresh, err := m.requireInstance(ctx, tenantID, instanceID)
	if err != nil {
		return nil, err
	}
	if instance.State == types.PluginInstanceStateRunning {
		candidate, candidateErr := m.startCandidate(ctx, fresh, catalog, fresh.Generation)
		if candidateErr != nil {
			_ = m.repo.CompareAndSwapInstanceState(ctx, tenantID, instanceID,
				types.PluginInstanceStateRunning, types.PluginInstanceStateRunning,
				"configuration pending: candidate failed health check")
			_ = m.recordEvent(ctx, fresh, catalog, types.PluginEventConfigUpdated,
				types.PluginEventOutcomeFailed, actorID, boundedMessage(candidateErr.Error()), nil)
			return nil, candidateErr
		}
		now := time.Now().UTC()
		if err := m.repo.UpdateInstanceRuntime(ctx, tenantID, instanceID,
			types.PluginInstanceStateRunning, types.PluginRuntimeObservation{
				State: types.PluginInstanceStateRunning, RuntimeRef: candidate.binding.Runtime.RuntimeRef,
				NodeID: m.opts.NodeID, ObservedGeneration: fresh.Generation,
				StatusMessage: "healthy", LastHealthAt: &now, StartedAt: &now,
			}); err != nil {
			_ = candidate.binding.Runtime.Stop(context.Background())
			return nil, err
		}
		old := m.publishBinding(tenantID, catalog.ConnectorType, candidate)
		m.drainAndStop(old)
		fresh, err = m.requireInstance(ctx, tenantID, instanceID)
		if err != nil {
			return nil, err
		}
	}
	_ = m.recordEvent(ctx, fresh, catalog, types.PluginEventConfigUpdated,
		types.PluginEventOutcomeSuccess, actorID, "plugin instance configuration updated", nil)
	_ = m.audit(ctx, tenantID, actorID, types.AuditActionPluginConfigUpdated, "plugin", instanceID,
		map[string]any{"plugin_id": instance.PluginID, "generation": fresh.Generation}, types.AuditOutcomeSuccess)
	return fresh, nil
}

func (m *Manager) Stop(
	ctx context.Context, tenantID uint64, instanceID, actorID, reason string,
) (*types.PluginInstance, error) {
	unlock := m.lockInstance(instanceID)
	defer unlock()
	instance, err := m.requireInstance(ctx, tenantID, instanceID)
	if err != nil {
		return nil, err
	}
	catalog, err := m.requireCatalog(ctx, instance.PluginID, instance.CatalogRevision)
	if err != nil {
		return nil, err
	}
	if instance.State == types.PluginInstanceStateStopped && instance.RuntimeRef == "" {
		return instance, nil
	}
	managed := m.removeBinding(tenantID, catalog.ConnectorType, instanceID)
	if managed != nil && managed.binding != nil && managed.binding.Runtime != nil {
		callCtx, cancel := context.WithTimeout(ctx, m.opts.CallTimeout)
		_, _ = managed.binding.Runtime.Client.Stop(callCtx, &pluginv1.StopRequest{
			InstanceId: managed.binding.Runtime.InstanceID, Reason: boundedMessage(reason),
		})
		cancel()
		m.drainAndStop(managed)
	} else if instance.RuntimeRef != "" && (instance.NodeID == "" || instance.NodeID == m.opts.NodeID) {
		_ = m.runner.Stop(ctx, instance.RuntimeRef)
	}
	now := time.Now().UTC()
	observation := types.PluginRuntimeObservation{
		State: types.PluginInstanceStateStopped, ObservedGeneration: instance.Generation,
		StatusMessage: "stopped", StoppedAt: &now,
	}
	if err := m.repo.UpdateInstanceRuntime(ctx, tenantID, instanceID, instance.State, observation); err != nil {
		return nil, err
	}
	fresh, err := m.requireInstance(ctx, tenantID, instanceID)
	if err != nil {
		return nil, err
	}
	_ = m.recordEvent(ctx, fresh, catalog, types.PluginEventStopped, types.PluginEventOutcomeSuccess, actorID, boundedMessage(reason), nil)
	_ = m.audit(ctx, tenantID, actorID, types.AuditActionPluginStopped, "plugin", instanceID,
		map[string]any{"plugin_id": instance.PluginID, "revision": instance.CatalogRevision, "reason": boundedMessage(reason)}, types.AuditOutcomeSuccess)
	return fresh, nil
}

func (m *Manager) Health(
	ctx context.Context, tenantID uint64, instanceID string,
) (*PluginHealth, error) {
	instance, err := m.requireInstance(ctx, tenantID, instanceID)
	if err != nil {
		return nil, err
	}
	catalog, err := m.requireCatalog(ctx, instance.PluginID, instance.CatalogRevision)
	if err != nil {
		return nil, err
	}
	managed := m.bindingFor(tenantID, catalog.ConnectorType)
	if managed == nil || managed.instanceID != instanceID || managed.binding == nil {
		return nil, ErrRuntimeUnavailable
	}
	callCtx, cancel := context.WithTimeout(ctx, m.opts.CallTimeout)
	response, rpcErr := managed.binding.Runtime.Client.Health(callCtx, &pluginv1.HealthRequest{
		InstanceId: managed.binding.Runtime.InstanceID,
	})
	cancel()
	inspection, inspectErr := managed.binding.Runtime.Inspect(ctx)
	result := &PluginHealth{InstanceID: instanceID, CheckedAt: time.Now().UTC(), Runtime: inspection}
	if response != nil {
		result.State, result.Message = response.GetState(), boundedMessage(response.GetMessage())
		if response.GetCheckedAtUnixMs() > 0 {
			result.CheckedAt = time.UnixMilli(response.GetCheckedAtUnixMs()).UTC()
		}
	}
	if rpcErr != nil || inspectErr != nil || !inspection.Running || inspection.OOMKilled || !healthyState(result.State) {
		reason := errors.Join(rpcErr, inspectErr)
		if reason == nil {
			reason = fmt.Errorf("state=%s running=%t oom_killed=%t", result.State, inspection.Running, inspection.OOMKilled)
		}
		m.markDegraded(ctx, instance, catalog, managed, reason)
		return result, fmt.Errorf("%w: %v", ErrPluginUnhealthy, reason)
	}
	metricsCtx, metricsCancel := context.WithTimeout(ctx, m.opts.CallTimeout)
	result.Metrics, _ = managed.binding.Runtime.Client.GetMetrics(metricsCtx, &pluginv1.Empty{})
	metricsCancel()
	now := result.CheckedAt
	_ = m.repo.UpdateInstanceRuntime(ctx, tenantID, instanceID, instance.State, types.PluginRuntimeObservation{
		State: types.PluginInstanceStateRunning, RuntimeRef: instance.RuntimeRef, NodeID: instance.NodeID,
		ObservedGeneration: instance.Generation, StatusMessage: "healthy", LastHealthAt: &now,
		StartedAt: instance.StartedAt,
	})
	return result, nil
}

func (m *Manager) Upgrade(
	ctx context.Context, tenantID uint64, instanceID string, revision uint64, actorID string,
) (*types.PluginInstance, error) {
	return m.replaceRevision(ctx, tenantID, instanceID, revision, actorID, false)
}

func (m *Manager) Rollback(
	ctx context.Context, tenantID uint64, instanceID, actorID string,
) (*types.PluginInstance, error) {
	instance, err := m.requireInstance(ctx, tenantID, instanceID)
	if err != nil {
		return nil, err
	}
	if instance.PreviousCatalogRevision == nil {
		return nil, ErrPluginPreviousRevisionEmpty
	}
	return m.replaceRevision(ctx, tenantID, instanceID, *instance.PreviousCatalogRevision, actorID, true)
}

func (m *Manager) replaceRevision(
	ctx context.Context,
	tenantID uint64,
	instanceID string,
	revision uint64,
	actorID string,
	rollback bool,
) (*types.PluginInstance, error) {
	unlock := m.lockInstance(instanceID)
	defer unlock()
	instance, err := m.requireInstance(ctx, tenantID, instanceID)
	if err != nil {
		return nil, err
	}
	if revision == 0 || revision == instance.CatalogRevision {
		return nil, errors.New("target plugin revision must differ from the active revision")
	}
	oldCatalog, err := m.requireCatalog(ctx, instance.PluginID, instance.CatalogRevision)
	if err != nil {
		return nil, err
	}
	nextCatalog, err := m.requireCatalog(ctx, instance.PluginID, revision)
	if err != nil {
		return nil, err
	}
	if nextCatalog.ConnectorType != oldCatalog.ConnectorType {
		return nil, errors.New("plugin revisions must use the same connector type")
	}
	oldManaged := m.bindingFor(tenantID, oldCatalog.ConnectorType)
	if err := m.repo.CompareAndSwapInstanceState(ctx, tenantID, instanceID, instance.State,
		types.PluginInstanceStateStarting, "health-checking candidate revision"); err != nil {
		return nil, err
	}
	candidate, err := m.startCandidate(ctx, instance, nextCatalog, instance.Generation+1)
	if err != nil {
		m.restoreObservation(ctx, instance)
		eventType := types.PluginEventUpgraded
		if rollback {
			eventType = types.PluginEventRolledBack
		}
		_ = m.recordEvent(ctx, instance, nextCatalog, eventType, types.PluginEventOutcomeFailed, actorID, boundedMessage(err.Error()), nil)
		return nil, err
	}
	if err := m.repo.SwitchInstanceRevision(ctx, tenantID, instanceID, instance.CatalogRevision, revision); err != nil {
		_ = candidate.binding.Runtime.Stop(context.Background())
		m.restoreObservation(ctx, instance)
		return nil, err
	}
	switched, err := m.requireInstance(ctx, tenantID, instanceID)
	if err != nil {
		_ = candidate.binding.Runtime.Stop(context.Background())
		return nil, err
	}
	now := time.Now().UTC()
	if err := m.repo.UpdateInstanceRuntime(ctx, tenantID, instanceID,
		types.PluginInstanceStateStarting, types.PluginRuntimeObservation{
			State: types.PluginInstanceStateRunning, RuntimeRef: candidate.binding.Runtime.RuntimeRef,
			NodeID: m.opts.NodeID, ObservedGeneration: switched.Generation,
			StatusMessage: "healthy", LastHealthAt: &now, StartedAt: &now,
		}); err != nil {
		_ = candidate.binding.Runtime.Stop(context.Background())
		_ = m.repo.SwitchInstanceRevision(ctx, tenantID, instanceID, revision, instance.CatalogRevision)
		m.restoreObservation(ctx, instance)
		return nil, err
	}
	old := m.publishBinding(tenantID, oldCatalog.ConnectorType, candidate)
	if old == nil {
		old = oldManaged
	}
	m.drainAndStop(old)
	fresh, err := m.requireInstance(ctx, tenantID, instanceID)
	if err != nil {
		return nil, err
	}
	eventType := types.PluginEventUpgraded
	action := types.AuditActionPluginUpgraded
	message := "plugin revision upgraded"
	if rollback {
		eventType = types.PluginEventRolledBack
		action = types.AuditActionPluginRolledBack
		message = "plugin revision rolled back"
	}
	_ = m.recordEvent(ctx, fresh, nextCatalog, eventType, types.PluginEventOutcomeSuccess, actorID, message,
		map[string]any{"from_revision": instance.CatalogRevision, "to_revision": revision})
	_ = m.audit(ctx, tenantID, actorID, action, "plugin", instanceID,
		map[string]any{"plugin_id": instance.PluginID, "from_revision": instance.CatalogRevision, "to_revision": revision,
			"from_digest": instance.ActiveDigest, "to_digest": nextCatalog.ImageDigest}, types.AuditOutcomeSuccess)
	return fresh, nil
}

func (m *Manager) ResolveDatasourceBinding(
	ctx context.Context, connectorType string,
) (*PluginBinding, error) {
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		return nil, errors.New("plugin datasource resolution requires tenant context")
	}
	managed := m.bindingFor(tenantID, connectorType)
	if managed == nil || managed.binding == nil {
		return nil, ErrRuntimeUnavailable
	}
	return managed.binding, nil
}

func (m *Manager) ListCatalog(ctx context.Context) ([]*types.PluginCatalog, error) {
	return m.repo.ListLatestCatalogs(ctx)
}

func (m *Manager) ListCatalogRevisions(ctx context.Context, pluginID string) ([]*types.PluginCatalog, error) {
	return m.repo.ListCatalogRevisions(ctx, pluginID)
}

func (m *Manager) ListInstances(ctx context.Context, tenantID uint64) ([]*types.PluginInstance, error) {
	return m.repo.ListInstances(ctx, tenantID)
}

func (m *Manager) GetInstance(ctx context.Context, tenantID uint64, instanceID string) (*types.PluginInstance, error) {
	return m.requireInstance(ctx, tenantID, instanceID)
}

func (m *Manager) ListEvents(
	ctx context.Context, tenantID uint64, query *interfaces.PluginEventQuery,
) ([]*types.PluginEvent, uint64, error) {
	return m.repo.ListEvents(ctx, tenantID, query)
}

func (m *Manager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	runtimes := make([]*managedBinding, 0, len(m.bindings))
	for key, binding := range m.bindings {
		runtimes = append(runtimes, binding)
		delete(m.bindings, key)
	}
	m.mu.Unlock()
	var result error
	for _, binding := range runtimes {
		ctx, cancel := context.WithTimeout(context.Background(), m.opts.DrainTimeout)
		result = errors.Join(result, binding.binding.Drain(ctx))
		cancel()
		result = errors.Join(result, binding.binding.Runtime.Stop(context.Background()))
	}
	return result
}

func (m *Manager) startCandidate(
	ctx context.Context, instance *types.PluginInstance, catalog *types.PluginCatalog, generation uint64,
) (*managedBinding, error) {
	manifest, resources, schema, err := m.loadCatalog(catalog)
	if err != nil {
		return nil, err
	}
	runtimeID := candidateRuntimeID(instance.ID, generation)
	runtime, err := m.runner.Start(ctx, RuntimeSpec{
		InstanceID: runtimeID, TenantID: instance.TenantID, Manifest: manifest, Resources: resources,
	})
	if err != nil {
		return nil, fmt.Errorf("start isolated plugin runtime: %w", err)
	}
	fail := func(err error) (*managedBinding, error) {
		_ = runtime.Stop(context.Background())
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, m.opts.CallTimeout)
	info, err := runtime.Client.GetInfo(callCtx, &pluginv1.Empty{})
	cancel()
	if err != nil {
		return fail(fmt.Errorf("plugin GetInfo RPC: %w", err))
	}
	if err := validateRuntimeInfo(info, manifest, catalog.ConfigSchema); err != nil {
		return fail(err)
	}
	callCtx, cancel = context.WithTimeout(ctx, m.opts.CallTimeout)
	started, err := runtime.Client.Start(callCtx, &pluginv1.StartRequest{
		InstanceId: runtimeID, TenantId: instance.TenantID,
		StateDirectory: "/workspace/state", ConfigJson: cloneBytes(instance.Config),
	})
	cancel()
	if err != nil {
		return fail(fmt.Errorf("plugin Start RPC: %w", err))
	}
	if started == nil || !runningState(started.GetState()) {
		return fail(fmt.Errorf("%w: start state %q", ErrPluginUnhealthy, started.GetState()))
	}
	callCtx, cancel = context.WithTimeout(ctx, m.opts.CallTimeout)
	health, err := runtime.Client.Health(callCtx, &pluginv1.HealthRequest{InstanceId: runtimeID})
	cancel()
	if err != nil {
		return fail(fmt.Errorf("plugin Health RPC: %w", err))
	}
	if health == nil || !healthyState(health.GetState()) {
		return fail(fmt.Errorf("%w: health state %q", ErrPluginUnhealthy, health.GetState()))
	}
	inspection, err := runtime.Inspect(ctx)
	if err != nil || !inspection.Running || inspection.OOMKilled {
		return fail(fmt.Errorf("%w: runtime inspection: %v", ErrPluginUnhealthy, err))
	}
	return &managedBinding{
		instanceID: instance.ID, revision: catalog.Revision,
		binding: NewPluginBinding(runtime, manifest, resources, schema),
	}, nil
}

func (m *Manager) loadCatalog(
	catalog *types.PluginCatalog,
) (*Manifest, EffectiveResources, *jsonschema.Resolved, error) {
	if catalog == nil {
		return nil, EffectiveResources{}, nil, ErrPluginCatalogNotFound
	}
	var manifest Manifest
	if err := json.Unmarshal(catalog.Manifest, &manifest); err != nil {
		return nil, EffectiveResources{}, nil, fmt.Errorf("decode stored plugin manifest: %w", err)
	}
	resources, err := manifest.Validate(m.opts.Validation)
	if err != nil {
		return nil, EffectiveResources{}, nil, err
	}
	digest, err := ManifestDigest(&manifest)
	if err != nil || digest != catalog.ManifestDigest {
		return nil, EffectiveResources{}, nil, errors.New("stored plugin manifest digest mismatch")
	}
	if manifest.Metadata.ID != catalog.PluginID || manifest.Spec.Connector.Type != catalog.ConnectorType ||
		manifest.Spec.Image != catalog.Image {
		return nil, EffectiveResources{}, nil, errors.New("stored plugin catalog columns do not match manifest")
	}
	schema, err := ValidateConfigSchema(catalog.ConfigSchema)
	if err != nil {
		return nil, EffectiveResources{}, nil, err
	}
	return &manifest, resources, schema, nil
}

func (m *Manager) ensureCatalogRegistered(catalog *types.PluginCatalog) error {
	manifest, _, _, err := m.loadCatalog(catalog)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.registerCatalogLocked(catalog, manifest)
}

func (m *Manager) registerCatalogLocked(catalog *types.PluginCatalog, manifest *Manifest) error {
	connectorType := manifest.Spec.Connector.Type
	if owner := m.owners[connectorType]; owner != "" && owner != catalog.PluginID {
		return fmt.Errorf("%w: %s", ErrPluginConnectorConflict, connectorType)
	}
	metadata := datasource.ConnectorMetadata{
		Type: connectorType, Name: manifest.Metadata.Name, Description: manifest.Metadata.Description,
		Priority: 100, AuthType: manifest.Spec.Connector.AuthType,
		Capabilities: slices.Clone(manifest.Spec.Connector.Capabilities),
		ConfigSchema: cloneBytes(catalog.ConfigSchema),
		SecretFields: slices.Clone(manifest.Spec.Permissions.Secrets),
	}
	if m.owners[connectorType] == catalog.PluginID {
		return m.registry.RegisterMetadata(metadata)
	}
	if _, err := m.registry.Get(connectorType); err == nil {
		return fmt.Errorf("%w: %s", ErrPluginConnectorConflict, connectorType)
	} else if !errors.Is(err, datasource.ErrConnectorNotFound) {
		return err
	}
	adapter, err := NewDatasourceAdapter(connectorType, m)
	if err != nil {
		return err
	}
	if err := m.registry.RegisterWithMetadata(adapter, metadata); err != nil {
		return err
	}
	m.owners[connectorType] = catalog.PluginID
	return nil
}

func (m *Manager) bindingFor(tenantID uint64, connectorType string) *managedBinding {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.bindings[bindingKey{tenantID: tenantID, connectorType: connectorType}]
}

func (m *Manager) publishBinding(tenantID uint64, connectorType string, next *managedBinding) *managedBinding {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := bindingKey{tenantID: tenantID, connectorType: connectorType}
	old := m.bindings[key]
	m.bindings[key] = next
	return old
}

func (m *Manager) removeBinding(tenantID uint64, connectorType, instanceID string) *managedBinding {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := bindingKey{tenantID: tenantID, connectorType: connectorType}
	current := m.bindings[key]
	if current != nil && current.instanceID == instanceID {
		delete(m.bindings, key)
		return current
	}
	return nil
}

func (m *Manager) drainAndStop(managed *managedBinding) {
	if managed == nil || managed.binding == nil || managed.binding.Runtime == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), m.opts.DrainTimeout)
	_ = managed.binding.Drain(ctx)
	cancel()
	_ = managed.binding.Runtime.Stop(context.Background())
}

func (m *Manager) markDegraded(
	ctx context.Context, instance *types.PluginInstance, catalog *types.PluginCatalog, managed *managedBinding, cause error,
) {
	m.removeBinding(instance.TenantID, catalog.ConnectorType, instance.ID)
	m.drainAndStop(managed)
	now := time.Now().UTC()
	_ = m.repo.UpdateInstanceRuntime(ctx, instance.TenantID, instance.ID, instance.State, types.PluginRuntimeObservation{
		State: types.PluginInstanceStateDegraded, ObservedGeneration: instance.ObservedGeneration,
		StatusMessage: boundedMessage(cause.Error()), LastHealthAt: &now, StoppedAt: &now,
	})
	_ = m.recordEvent(ctx, instance, catalog, types.PluginEventHealthChanged, types.PluginEventOutcomeFailed, "",
		boundedMessage(cause.Error()), nil)
}

func (m *Manager) failStarting(
	ctx context.Context, instance *types.PluginInstance, catalog *types.PluginCatalog, actorID string, cause error,
) {
	now := time.Now().UTC()
	_ = m.repo.UpdateInstanceRuntime(ctx, instance.TenantID, instance.ID, types.PluginInstanceStateStarting,
		types.PluginRuntimeObservation{
			State: types.PluginInstanceStateDegraded, ObservedGeneration: instance.ObservedGeneration,
			StatusMessage: boundedMessage(cause.Error()), StoppedAt: &now,
		})
	_ = m.recordEvent(ctx, instance, catalog, types.PluginEventStarted, types.PluginEventOutcomeFailed,
		actorID, boundedMessage(cause.Error()), nil)
	_ = m.audit(ctx, instance.TenantID, actorID, types.AuditActionPluginStarted, "plugin", instance.ID,
		map[string]any{"plugin_id": instance.PluginID, "revision": instance.CatalogRevision, "error": boundedMessage(cause.Error())},
		types.AuditOutcomeFailed)
}

func (m *Manager) restoreObservation(ctx context.Context, instance *types.PluginInstance) {
	_ = m.repo.UpdateInstanceRuntime(ctx, instance.TenantID, instance.ID, types.PluginInstanceStateStarting,
		types.PluginRuntimeObservation{
			State: instance.State, RuntimeRef: instance.RuntimeRef, NodeID: instance.NodeID,
			ObservedGeneration: instance.ObservedGeneration, StatusMessage: instance.StatusMessage,
			LastHealthAt: instance.LastHealthAt, StartedAt: instance.StartedAt, StoppedAt: instance.StoppedAt,
		})
}

func (m *Manager) requireInstance(ctx context.Context, tenantID uint64, instanceID string) (*types.PluginInstance, error) {
	instance, err := m.repo.GetInstance(ctx, tenantID, instanceID)
	if err != nil {
		return nil, err
	}
	if instance == nil {
		return nil, ErrPluginInstanceNotFound
	}
	return instance, nil
}

func (m *Manager) requireCatalog(ctx context.Context, pluginID string, revision uint64) (*types.PluginCatalog, error) {
	catalog, err := m.repo.GetCatalogRevision(ctx, pluginID, revision)
	if err != nil {
		return nil, err
	}
	if catalog == nil {
		return nil, ErrPluginCatalogNotFound
	}
	return catalog, nil
}

func (m *Manager) lockInstance(instanceID string) func() {
	value, _ := m.instances.LoadOrStore(instanceID, &sync.Mutex{})
	lock := value.(*sync.Mutex)
	lock.Lock()
	return lock.Unlock
}

func (m *Manager) recordEvent(
	ctx context.Context,
	instance *types.PluginInstance,
	catalog *types.PluginCatalog,
	eventType types.PluginEventType,
	outcome types.PluginEventOutcome,
	actorID string,
	message string,
	details map[string]any,
) error {
	detailJSON, _ := json.Marshal(details)
	return m.repo.AppendEvent(ctx, &types.PluginEvent{
		TenantID: instance.TenantID, InstanceID: instance.ID, PluginID: instance.PluginID,
		CatalogRevision: catalog.Revision, ImageDigest: catalog.ImageDigest,
		Type: eventType, Outcome: outcome, ActorUserID: strings.TrimSpace(actorID),
		Message: boundedMessage(message), Details: types.JSON(detailJSON),
	})
}

func (m *Manager) audit(
	ctx context.Context,
	tenantID uint64,
	actorID string,
	action types.AuditAction,
	targetType, targetID string,
	details map[string]any,
	outcome types.AuditOutcome,
) error {
	if m.opts.Audit == nil {
		return nil
	}
	detailJSON, _ := json.Marshal(details)
	return m.opts.Audit.Log(ctx, &types.AuditLog{
		TenantID: tenantID, ActorUserID: strings.TrimSpace(actorID), Action: action,
		ScopeType: "plugin", ScopeID: targetID, TargetType: targetType, TargetID: targetID,
		Outcome: outcome, Details: types.JSON(detailJSON),
	})
}

func validateRuntimeInfo(info *pluginv1.PluginInfo, manifest *Manifest, schema []byte) error {
	if info == nil || manifest == nil {
		return ErrPluginInfoMismatch
	}
	if info.GetApiVersion() != manifest.APIVersion || info.GetId() != manifest.Metadata.ID ||
		info.GetName() != manifest.Metadata.Name || info.GetVersion() != manifest.Metadata.Version ||
		info.GetKind() != manifest.Kind || info.GetConnectorType() != manifest.Spec.Connector.Type ||
		!jsonEqual(info.GetConfigSchemaJson(), schema) {
		return ErrPluginInfoMismatch
	}
	reported := uniqueSorted(info.GetCapabilities())
	for _, capability := range uniqueSorted(append(slices.Clone(manifest.Spec.Capabilities), manifest.Spec.Connector.Capabilities...)) {
		if !slices.Contains(reported, capability) {
			return fmt.Errorf("%w: missing capability %q", ErrPluginInfoMismatch, capability)
		}
	}
	return nil
}

func validatePersistedConfig(data []byte, secretNames []string) (types.JSON, error) {
	if len(data) == 0 {
		data = []byte("{}")
	}
	if len(data) > maxConfigSchemaBytes {
		return nil, errors.New("plugin instance config is too large")
	}
	var value map[string]any
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, errors.New("plugin instance config must be a JSON object")
	}
	for _, name := range secretNames {
		if containsJSONKey(value, name) {
			return nil, fmt.Errorf("%w: %s", ErrPluginSecretInConfig, name)
		}
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return types.JSON(canonical), nil
}

func containsJSONKey(value any, key string) bool {
	switch typed := value.(type) {
	case map[string]any:
		for current, child := range typed {
			if current == key || containsJSONKey(child, key) {
				return true
			}
		}
	case []any:
		for _, child := range typed {
			if containsJSONKey(child, key) {
				return true
			}
		}
	}
	return false
}

func digestFromImage(image string) (string, error) {
	parsed, err := reference.ParseNormalizedNamed(strings.TrimSpace(image))
	if err != nil {
		return "", err
	}
	digested, ok := parsed.(reference.Digested)
	if !ok {
		return "", errors.New("plugin image is not digest pinned")
	}
	return digested.Digest().String(), nil
}

func candidateRuntimeID(instanceID string, generation uint64) string {
	return fmt.Sprintf("%s-g%d-%s", instanceID, generation, strings.ReplaceAll(uuid.NewString()[:8], "-", ""))
}

func runningState(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "running", "started", "ready":
		return true
	default:
		return false
	}
}

func healthyState(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "healthy", "ready":
		return true
	default:
		return false
	}
}

func jsonEqual(left, right []byte) bool {
	var a, b any
	return json.Unmarshal(left, &a) == nil && json.Unmarshal(right, &b) == nil && reflect.DeepEqual(a, b)
}

func boundedMessage(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 2048 {
		return value[:2048]
	}
	return value
}

func cloneJSON(value []byte) types.JSON { return types.JSON(cloneBytes(value)) }

func cloneBytes(value []byte) []byte {
	result := make([]byte, len(value))
	copy(result, value)
	return result
}
