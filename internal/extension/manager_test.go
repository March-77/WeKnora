package extension

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

const managerTestSchema = `{"type":"object","additionalProperties":true}`

type managerTestPlugin struct {
	pluginv1.UnimplementedPluginServiceServer
	info       *pluginv1.PluginInfo
	health     string
	startCalls []*pluginv1.StartRequest
	mu         sync.Mutex
}

func (s *managerTestPlugin) GetInfo(context.Context, *pluginv1.Empty) (*pluginv1.PluginInfo, error) {
	return s.info, nil
}

func (s *managerTestPlugin) Start(_ context.Context, request *pluginv1.StartRequest) (*pluginv1.LifecycleResponse, error) {
	s.mu.Lock()
	s.startCalls = append(s.startCalls, request)
	s.mu.Unlock()
	return &pluginv1.LifecycleResponse{State: "running"}, nil
}

func (s *managerTestPlugin) Stop(context.Context, *pluginv1.StopRequest) (*pluginv1.LifecycleResponse, error) {
	return &pluginv1.LifecycleResponse{State: "stopped"}, nil
}

func (s *managerTestPlugin) Health(context.Context, *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	return &pluginv1.HealthResponse{State: s.health, CheckedAtUnixMs: time.Now().UnixMilli()}, nil
}

func (s *managerTestPlugin) GetMetrics(context.Context, *pluginv1.Empty) (*pluginv1.MetricsResponse, error) {
	return &pluginv1.MetricsResponse{SyncsTotal: 7}, nil
}

type managerTestRuntime struct {
	server     *grpc.Server
	listener   *bufconn.Listener
	plugin     *managerTestPlugin
	inspection RuntimeInspection
	stopped    bool
}

type managerTestRunner struct {
	mu             sync.Mutex
	schema         []byte
	runtimes       map[string]*managerTestRuntime
	started        []RuntimeSpec
	nextInfoID     string
	nextAPIVersion string
	nextHealth     string
	nextInspection *RuntimeInspection
}

func newManagerTestRunner() *managerTestRunner {
	return &managerTestRunner{schema: []byte(managerTestSchema), runtimes: make(map[string]*managerTestRuntime)}
}

func (r *managerTestRunner) Start(ctx context.Context, spec RuntimeSpec) (*RunningRuntime, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	infoID := spec.Manifest.Metadata.ID
	if r.nextInfoID != "" {
		infoID, r.nextInfoID = r.nextInfoID, ""
	}
	apiVersion := spec.Manifest.APIVersion
	if r.nextAPIVersion != "" {
		apiVersion, r.nextAPIVersion = r.nextAPIVersion, ""
	}
	health := r.nextHealth
	if health == "" {
		health = "healthy"
	}
	r.nextHealth = ""
	inspection := RuntimeInspection{Running: true, NetworkMode: NetworkNone}
	if r.nextInspection != nil {
		inspection, r.nextInspection = *r.nextInspection, nil
	}
	plugin := &managerTestPlugin{
		info: &pluginv1.PluginInfo{
			ApiVersion: apiVersion, Id: infoID, Name: spec.Manifest.Metadata.Name,
			Version: spec.Manifest.Metadata.Version, Kind: spec.Manifest.Kind,
			ConnectorType:    spec.Manifest.Spec.Connector.Type,
			Capabilities:     append([]string(nil), spec.Manifest.Spec.Connector.Capabilities...),
			ConfigSchemaJson: append([]byte(nil), r.schema...),
		},
		health: health,
	}
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	pluginv1.RegisterPluginServiceServer(server, plugin)
	go func() { _ = server.Serve(listener) }()
	conn, err := grpc.NewClient("passthrough:///manager-test",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }))
	if err != nil {
		server.Stop()
		return nil, err
	}
	broker, err := NewSecretBroker(spec.InstanceID, time.Minute)
	if err != nil {
		server.Stop()
		_ = conn.Close()
		return nil, err
	}
	testRuntime := &managerTestRuntime{server: server, listener: listener, plugin: plugin, inspection: inspection}
	r.runtimes[spec.InstanceID] = testRuntime
	r.started = append(r.started, spec)
	runtime := &RunningRuntime{
		InstanceID: spec.InstanceID, RuntimeRef: "test://" + spec.InstanceID,
		Client: pluginv1.NewPluginServiceClient(conn), Broker: broker, conn: conn,
	}
	runtime.inspect = func(context.Context) (RuntimeInspection, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		return testRuntime.inspection, nil
	}
	runtime.stop = func(context.Context) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		if !testRuntime.stopped {
			testRuntime.stopped = true
			testRuntime.server.Stop()
			_ = testRuntime.listener.Close()
			testRuntime.plugin = nil
		}
		return nil
	}
	return runtime, nil
}

func (r *managerTestRunner) Inspect(_ context.Context, runtimeRef string) (RuntimeInspection, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, runtime := range r.runtimes {
		if "test://"+id == runtimeRef {
			return runtime.inspection, nil
		}
	}
	return RuntimeInspection{}, ErrRuntimeUnavailable
}

func (r *managerTestRunner) Stop(_ context.Context, runtimeRef string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, runtime := range r.runtimes {
		if "test://"+id == runtimeRef {
			runtime.stopped = true
			runtime.server.Stop()
			_ = runtime.listener.Close()
			return nil
		}
	}
	return nil
}

func (r *managerTestRunner) latestRuntime(t *testing.T) *managerTestRuntime {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	require.NotEmpty(t, r.started)
	return r.runtimes[r.started[len(r.started)-1].InstanceID]
}

func newManagerTest(t *testing.T) (*Manager, interfaces.PluginRepository, *managerTestRunner) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared&_foreign_keys=on"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.PluginCatalog{}, &types.PluginInstance{}, &types.PluginEvent{}))
	repo := repository.NewPluginRepository(db)
	runner := newManagerTestRunner()
	manager, err := NewManager(repo, runner, datasource.NewConnectorRegistry(), ManagerOptions{
		NodeID: "node-test", CallTimeout: time.Second, DrainTimeout: time.Second,
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, manager.Close()) })
	return manager, repo, runner
}

func managerManifest(version string) []byte {
	digest := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	return []byte(`apiVersion: weknora.io/plugin/v1alpha1
kind: DatasourcePlugin
metadata:
  id: io.weknora.github
  name: GitHub
  version: ` + version + `
spec:
  protocol: grpc
  image: ghcr.io/weknora/github@sha256:` + digest + `
  connector:
    type: github_plugin
    authType: token
    capabilities: [incremental]
  compatibility:
    weknora: ">=0.1.0"
  permissions:
    network:
      mode: none
    filesystem:
      read: [/workspace/state]
      write: [/workspace/state]
    secrets: [token]
  resources:
    cpu: "0.5"
    memory: 128MiB
    timeout: 1m
    pids: 32
    outputBytes: 1048576
  configSchema: config.schema.json
`)
}

func installManagerCatalog(t *testing.T, manager *Manager, version string) *types.PluginCatalog {
	t.Helper()
	catalog, err := manager.InstallCatalog(context.Background(), InstallCatalogRequest{
		ManifestYAML: managerManifest(version), ConfigSchema: []byte(managerTestSchema), CreatedBy: "operator",
	})
	require.NoError(t, err)
	return catalog
}

func createManagerInstance(t *testing.T, manager *Manager) *types.PluginInstance {
	t.Helper()
	instance, err := manager.CreateInstance(context.Background(), CreateInstanceRequest{
		TenantID: 7, PluginID: "io.weknora.github", Name: "github-main",
		Config: []byte(`{"public":"value"}`), ActorID: "operator",
	})
	require.NoError(t, err)
	return instance
}

func TestManagerCatalogInstallIsImmutableIdempotentAndHydratable(t *testing.T) {
	manager, repo, _ := newManagerTest(t)
	first := installManagerCatalog(t, manager, "1.0.0")
	require.Equal(t, uint64(1), first.Revision)
	second := installManagerCatalog(t, manager, "1.0.0")
	require.Equal(t, first.ID, second.ID)

	_, err := manager.InstallCatalog(context.Background(), InstallCatalogRequest{
		ManifestYAML: managerManifest("0.9.0"), ConfigSchema: []byte(managerTestSchema),
	})
	require.ErrorContains(t, err, "version must increase")

	restarted, err := NewManager(repo, newManagerTestRunner(), datasource.NewConnectorRegistry(), ManagerOptions{NodeID: "restart"})
	require.NoError(t, err)
	require.NoError(t, restarted.Hydrate(context.Background()))
	defer restarted.Close()
	metadata := restarted.registry.ListMetadata()
	require.Len(t, metadata, 1)
	require.Equal(t, "github_plugin", metadata[0].Type)
}

func TestManagerRejectsDeclaredSecretAnywhereInPersistedConfig(t *testing.T) {
	manager, _, _ := newManagerTest(t)
	installManagerCatalog(t, manager, "1.0.0")
	_, err := manager.CreateInstance(context.Background(), CreateInstanceRequest{
		TenantID: 7, PluginID: "io.weknora.github", Name: "unsafe",
		Config: []byte(`{"nested":{"token":"must-not-persist"}}`),
	})
	require.ErrorIs(t, err, ErrPluginSecretInConfig)
}

func TestManagerStartHealthTenantBindingAndStop(t *testing.T) {
	manager, _, runner := newManagerTest(t)
	installManagerCatalog(t, manager, "1.0.0")
	instance := createManagerInstance(t, manager)

	running, err := manager.Start(context.Background(), 7, instance.ID, "operator")
	require.NoError(t, err)
	require.Equal(t, types.PluginInstanceStateRunning, running.State)
	require.Equal(t, running.Generation, running.ObservedGeneration)
	require.NotEmpty(t, running.RuntimeRef)

	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(7))
	binding, err := manager.ResolveDatasourceBinding(ctx, "github_plugin")
	require.NoError(t, err)
	require.NotNil(t, binding)
	foreign := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(8))
	_, err = manager.ResolveDatasourceBinding(foreign, "github_plugin")
	require.ErrorIs(t, err, ErrRuntimeUnavailable)

	health, err := manager.Health(context.Background(), 7, instance.ID)
	require.NoError(t, err)
	require.Equal(t, "healthy", health.State)
	require.Equal(t, uint64(7), health.Metrics.GetSyncsTotal())
	runtime := runner.latestRuntime(t)
	require.Len(t, runtime.plugin.startCalls, 1)
	require.JSONEq(t, `{"public":"value"}`, string(runtime.plugin.startCalls[0].GetConfigJson()))

	stopped, err := manager.Stop(context.Background(), 7, instance.ID, "operator", "maintenance")
	require.NoError(t, err)
	require.Equal(t, types.PluginInstanceStateStopped, stopped.State)
	require.Empty(t, stopped.RuntimeRef)
	_, err = manager.ResolveDatasourceBinding(ctx, "github_plugin")
	require.ErrorIs(t, err, ErrRuntimeUnavailable)
}

func TestManagerAcceptsAdditiveV1FixtureAndRejectsIncompatibleProtocol(t *testing.T) {
	manager, _, runner := newManagerTest(t)
	installManagerCatalog(t, manager, "1.0.0")
	compatible := createManagerInstance(t, manager)
	// The test fixture implements only the original required v1alpha1 fields;
	// newer optional metrics/gauges remain absent, which must stay compatible.
	_, err := manager.Start(context.Background(), 7, compatible.ID, "operator")
	require.NoError(t, err)
	_, err = manager.Stop(context.Background(), 7, compatible.ID, "operator", "compatibility complete")
	require.NoError(t, err)

	other, err := manager.CreateInstance(context.Background(), CreateInstanceRequest{
		TenantID: 8, PluginID: "io.weknora.github", Name: "incompatible", Config: []byte(`{}`),
	})
	require.NoError(t, err)
	runner.mu.Lock()
	runner.nextAPIVersion = "weknora.io/plugin/v2"
	runner.mu.Unlock()
	_, err = manager.Start(context.Background(), 8, other.ID, "operator")
	require.ErrorIs(t, err, ErrPluginInfoMismatch)
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(8))
	_, err = manager.ResolveDatasourceBinding(ctx, "github_plugin")
	require.ErrorIs(t, err, ErrRuntimeUnavailable)
}

func TestManagerUpgradeRollbackAndCandidateFailureKeepOldBinding(t *testing.T) {
	manager, _, runner := newManagerTest(t)
	installManagerCatalog(t, manager, "1.0.0")
	instance := createManagerInstance(t, manager)
	_, err := manager.Start(context.Background(), 7, instance.ID, "operator")
	require.NoError(t, err)
	installManagerCatalog(t, manager, "1.1.0")

	upgraded, err := manager.Upgrade(context.Background(), 7, instance.ID, 2, "operator")
	require.NoError(t, err)
	require.Equal(t, uint64(2), upgraded.CatalogRevision)
	require.NotNil(t, upgraded.PreviousCatalogRevision)
	require.Equal(t, uint64(1), *upgraded.PreviousCatalogRevision)

	rolledBack, err := manager.Rollback(context.Background(), 7, instance.ID, "operator")
	require.NoError(t, err)
	require.Equal(t, uint64(1), rolledBack.CatalogRevision)

	installManagerCatalog(t, manager, "1.2.0")
	runner.mu.Lock()
	runner.nextInfoID = "io.attacker.wrong"
	runner.mu.Unlock()
	_, err = manager.Upgrade(context.Background(), 7, instance.ID, 3, "operator")
	require.ErrorIs(t, err, ErrPluginInfoMismatch)
	current, err := manager.GetInstance(context.Background(), 7, instance.ID)
	require.NoError(t, err)
	require.Equal(t, uint64(1), current.CatalogRevision)
	require.Equal(t, types.PluginInstanceStateRunning, current.State)
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(7))
	_, err = manager.ResolveDatasourceBinding(ctx, "github_plugin")
	require.NoError(t, err)
}

func TestManagerUnhealthyRuntimeIsRemovedFromTraffic(t *testing.T) {
	manager, _, runner := newManagerTest(t)
	installManagerCatalog(t, manager, "1.0.0")
	instance := createManagerInstance(t, manager)
	_, err := manager.Start(context.Background(), 7, instance.ID, "operator")
	require.NoError(t, err)
	runtime := runner.latestRuntime(t)
	runner.mu.Lock()
	runtime.inspection.OOMKilled = true
	runtime.inspection.Running = false
	runner.mu.Unlock()

	_, err = manager.Health(context.Background(), 7, instance.ID)
	require.ErrorIs(t, err, ErrPluginUnhealthy)
	current, err := manager.GetInstance(context.Background(), 7, instance.ID)
	require.NoError(t, err)
	require.Equal(t, types.PluginInstanceStateDegraded, current.State)
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(7))
	_, err = manager.ResolveDatasourceBinding(ctx, "github_plugin")
	require.ErrorIs(t, err, ErrRuntimeUnavailable)
}

func TestPluginBindingDrainWaitsForInFlightCalls(t *testing.T) {
	binding := NewPluginBinding(&RunningRuntime{}, &Manifest{}, EffectiveResources{}, nil)
	release, err := binding.acquire()
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- binding.Drain(context.Background()) }()
	select {
	case <-done:
		t.Fatal("drain returned before in-flight call released")
	case <-time.After(20 * time.Millisecond):
	}
	_, err = binding.acquire()
	require.ErrorIs(t, err, ErrRuntimeUnavailable)
	release()
	require.NoError(t, <-done)
	release() // idempotent
}

func TestManagerStartFailurePersistsDegradedEvent(t *testing.T) {
	manager, repo, runner := newManagerTest(t)
	installManagerCatalog(t, manager, "1.0.0")
	instance := createManagerInstance(t, manager)
	runner.mu.Lock()
	runner.nextHealth = "unhealthy"
	runner.mu.Unlock()
	_, err := manager.Start(context.Background(), 7, instance.ID, "operator")
	require.ErrorIs(t, err, ErrPluginUnhealthy)
	current, err := manager.GetInstance(context.Background(), 7, instance.ID)
	require.NoError(t, err)
	require.Equal(t, types.PluginInstanceStateDegraded, current.State)
	events, _, err := repo.ListEvents(context.Background(), 7, &interfaces.PluginEventQuery{InstanceID: instance.ID})
	require.NoError(t, err)
	require.Len(t, events, 2)
	require.Equal(t, types.PluginEventOutcomeFailed, events[1].Outcome)
}
