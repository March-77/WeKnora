package datasource

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type registryTestConnector struct {
	connectorType string
	id            string
}

func (c *registryTestConnector) Type() string { return c.connectorType }

func (c *registryTestConnector) Validate(context.Context, *types.DataSourceConfig) error {
	return nil
}

func (c *registryTestConnector) ListResources(
	context.Context, *types.DataSourceConfig, string,
) ([]types.Resource, error) {
	return nil, nil
}

func (c *registryTestConnector) ResolveResourceAncestors(
	context.Context, *types.DataSourceConfig, []string,
) ([]string, error) {
	return nil, nil
}

func (c *registryTestConnector) FetchAll(
	context.Context, *types.DataSourceConfig, []string,
) ([]types.FetchedItem, error) {
	return nil, nil
}

func (c *registryTestConnector) FetchIncremental(
	context.Context, *types.DataSourceConfig, *types.SyncCursor,
) ([]types.FetchedItem, *types.SyncCursor, error) {
	return nil, nil, nil
}

func TestConnectorRegistryRegisterRejectsInvalidAndDuplicateTypes(t *testing.T) {
	t.Parallel()

	registry := NewConnectorRegistry()
	require.ErrorIs(t, registry.Register(nil), ErrConnectorNil)
	require.ErrorIs(t, registry.Register(&registryTestConnector{connectorType: "  "}), ErrConnectorTypeEmpty)

	first := &registryTestConnector{connectorType: "dynamic", id: "first"}
	require.NoError(t, registry.Register(first))

	second := &registryTestConnector{connectorType: "dynamic", id: "second"}
	require.ErrorIs(t, registry.Register(second), ErrConnectorAlreadyRegistered)

	got, err := registry.Get("dynamic")
	require.NoError(t, err)
	assert.Same(t, first, got, "duplicate registration must not replace the active connector")
	assert.Equal(t, []string{"dynamic"}, registry.List())
}

func TestConnectorRegistryUnregisterRemovesConnectorAndMetadata(t *testing.T) {
	t.Parallel()

	registry := NewConnectorRegistry()
	connector := &registryTestConnector{connectorType: "dynamic"}
	metadata := ConnectorMetadata{Type: "dynamic", Name: "Dynamic", Capabilities: []string{"incremental"}}
	require.NoError(t, registry.RegisterWithMetadata(connector, metadata))

	require.ErrorIs(t, registry.Unregister(""), ErrConnectorTypeEmpty)
	require.NoError(t, registry.Unregister("dynamic"))
	_, err := registry.Get("dynamic")
	require.ErrorIs(t, err, ErrConnectorNotFound)
	_, err = registry.GetMetadata("dynamic")
	require.ErrorIs(t, err, ErrConnectorMetadataNotFound)
	require.ErrorIs(t, registry.Unregister("dynamic"), ErrConnectorNotFound)

	// Explicit removal makes replacement ownership unambiguous.
	require.NoError(t, registry.Register(&registryTestConnector{connectorType: "dynamic", id: "replacement"}))
}

func TestConnectorRegistryListIsDeterministicSnapshot(t *testing.T) {
	t.Parallel()

	registry := NewConnectorRegistry()
	for _, connectorType := range []string{"zeta", "alpha", "middle"} {
		require.NoError(t, registry.Register(&registryTestConnector{connectorType: connectorType}))
	}

	got := registry.List()
	assert.Equal(t, []string{"alpha", "middle", "zeta"}, got)
	got[0] = "mutated"
	assert.Equal(t, []string{"alpha", "middle", "zeta"}, registry.List())
}

func TestConnectorRegistryDynamicMetadata(t *testing.T) {
	t.Parallel()

	registry := NewConnectorRegistry()
	require.ErrorIs(t, registry.RegisterMetadata(ConnectorMetadata{}), ErrConnectorMetadataTypeEmpty)
	require.ErrorIs(t, registry.RegisterMetadata(ConnectorMetadata{Type: "missing"}), ErrConnectorNotFound)
	require.ErrorIs(t, registry.RegisterWithMetadata(
		&registryTestConnector{connectorType: "actual"},
		ConnectorMetadata{Type: "different"},
	), ErrConnectorMetadataTypeMismatch)

	original := ConnectorMetadata{
		Type: "zeta", Name: "Zeta", Priority: 10,
		Capabilities: []string{"incremental"}, SecretFields: []string{"token"},
		ConfigSchema: json.RawMessage(`{"type":"object"}`),
	}
	require.NoError(t, registry.RegisterWithMetadata(
		&registryTestConnector{connectorType: "zeta", id: "first"}, original,
	))
	original.Capabilities[0] = "mutated-after-register"
	original.SecretFields[0] = "mutated-secret"
	original.ConfigSchema[0] = 'x'

	require.NoError(t, registry.RegisterWithMetadata(
		&registryTestConnector{connectorType: "beta"},
		ConnectorMetadata{Type: "beta", Name: "Beta", Priority: 1},
	))
	require.NoError(t, registry.RegisterWithMetadata(
		&registryTestConnector{connectorType: "alpha"},
		ConnectorMetadata{Type: "alpha", Name: "Alpha", Priority: 1},
	))

	meta, err := registry.GetMetadata("zeta")
	require.NoError(t, err)
	assert.Equal(t, []string{"incremental"}, meta.Capabilities)
	assert.Equal(t, []string{"token"}, meta.SecretFields)
	assert.JSONEq(t, `{"type":"object"}`, string(meta.ConfigSchema))
	assert.True(t, meta.Available)
	meta.Capabilities[0] = "caller-mutation"
	metaAgain, err := registry.GetMetadata("zeta")
	require.NoError(t, err)
	assert.Equal(t, []string{"incremental"}, metaAgain.Capabilities)

	updated := ConnectorMetadata{
		Type: "zeta", Name: "Zeta v2", Priority: 0,
		Capabilities: []string{"incremental", "deletion_sync"},
	}
	require.NoError(t, registry.RegisterMetadata(updated))
	updated.Capabilities[0] = "mutated-after-update"

	listed := registry.ListMetadata()
	require.Len(t, listed, 3)
	assert.Equal(t, []string{"zeta", "alpha", "beta"}, metadataTypes(listed))
	assert.Equal(t, []string{"incremental", "deletion_sync"}, listed[0].Capabilities)
	listed[0].Capabilities[0] = "caller-list-mutation"

	metaAgain, err = registry.GetMetadata("zeta")
	require.NoError(t, err)
	assert.Equal(t, []string{"incremental", "deletion_sync"}, metaAgain.Capabilities)

	// A duplicate connector is rejected atomically and cannot replace metadata.
	require.ErrorIs(t, registry.RegisterWithMetadata(
		&registryTestConnector{connectorType: "zeta", id: "second"},
		ConnectorMetadata{Type: "zeta", Name: "Unexpected"},
	), ErrConnectorAlreadyRegistered)
	metaAgain, err = registry.GetMetadata("zeta")
	require.NoError(t, err)
	assert.Equal(t, "Zeta v2", metaAgain.Name)
}

func TestConnectorRegistrySeedsBuiltInMetadata(t *testing.T) {
	t.Parallel()

	registry := NewConnectorRegistry()
	require.NoError(t, registry.Register(&registryTestConnector{connectorType: types.ConnectorTypeFeishu}))

	meta, err := registry.GetMetadata(types.ConnectorTypeFeishu)
	require.NoError(t, err)
	expected := ConnectorMetadataRegistry[types.ConnectorTypeFeishu]
	expected.Available = true
	assert.Equal(t, expected, meta)

	meta.Capabilities[0] = "caller-mutation"
	metaAgain, err := registry.GetMetadata(types.ConnectorTypeFeishu)
	require.NoError(t, err)
	assert.NotEqual(t, "caller-mutation", metaAgain.Capabilities[0])
}

func TestListAvailableConnectorsIsDeterministicDetachedLegacySnapshot(t *testing.T) {
	t.Parallel()

	first := ListAvailableConnectors()
	second := ListAvailableConnectors()
	assert.Equal(t, first, second)
	require.True(t, slices.IsSortedFunc(first, compareConnectorMetadata))

	for i := range first {
		if len(first[i].Capabilities) == 0 {
			continue
		}
		connectorType := first[i].Type
		first[i].Capabilities[0] = "caller-mutation"
		fresh := ListAvailableConnectors()
		for _, metadata := range fresh {
			if metadata.Type == connectorType {
				assert.NotEqual(t, "caller-mutation", metadata.Capabilities[0])
				return
			}
		}
		t.Fatalf("connector %q disappeared from legacy metadata snapshot", connectorType)
	}
	t.Fatal("legacy metadata fixture must contain at least one capability")
}

func TestConnectorRegistryConcurrentReadersAndWriters(t *testing.T) {
	t.Parallel()

	const (
		connectorCount = 24
		iterations     = 150
		readerCount    = 8
	)

	registry := NewConnectorRegistry()
	for i := 0; i < connectorCount; i++ {
		connectorType := fmt.Sprintf("dynamic-%02d", i)
		require.NoError(t, registry.RegisterWithMetadata(
			&registryTestConnector{connectorType: connectorType},
			ConnectorMetadata{Type: connectorType, Priority: i % 4},
		))
	}

	var (
		wg       sync.WaitGroup
		errOnce  sync.Once
		firstErr error
	)
	report := func(err error) {
		if err != nil {
			errOnce.Do(func() { firstErr = err })
		}
	}

	for i := 0; i < connectorCount; i++ {
		connectorType := fmt.Sprintf("dynamic-%02d", i)
		priority := i % 4
		wg.Add(1)
		go func() {
			defer wg.Done()
			for iteration := 0; iteration < iterations; iteration++ {
				if err := registry.Unregister(connectorType); err != nil {
					report(fmt.Errorf("unregister %s: %w", connectorType, err))
					return
				}
				if err := registry.RegisterWithMetadata(
					&registryTestConnector{connectorType: connectorType},
					ConnectorMetadata{Type: connectorType, Priority: priority},
				); err != nil {
					report(fmt.Errorf("register %s: %w", connectorType, err))
					return
				}
				if err := registry.RegisterMetadata(ConnectorMetadata{
					Type: connectorType, Name: fmt.Sprintf("iteration-%d", iteration), Priority: priority,
				}); err != nil {
					report(fmt.Errorf("metadata %s: %w", connectorType, err))
					return
				}
			}
		}()
	}

	for reader := 0; reader < readerCount; reader++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for iteration := 0; iteration < iterations*2; iteration++ {
				names := registry.List()
				if !slices.IsSorted(names) {
					report(fmt.Errorf("connector snapshot is not sorted: %v", names))
					return
				}
				metadata := registry.ListMetadata()
				if !slices.IsSortedFunc(metadata, compareConnectorMetadata) {
					report(fmt.Errorf("metadata snapshot is not sorted: %v", metadataTypes(metadata)))
					return
				}
				for _, connectorType := range names {
					// A writer may unregister between List and Get; either outcome is valid.
					_, _ = registry.Get(connectorType)
					_, _ = registry.GetMetadata(connectorType)
				}
			}
		}()
	}

	wg.Wait()
	require.NoError(t, firstErr)
	assert.Len(t, registry.List(), connectorCount)
	assert.Len(t, registry.ListMetadata(), connectorCount)
}

func metadataTypes(metadata []ConnectorMetadata) []string {
	types := make([]string, len(metadata))
	for i := range metadata {
		types[i] = metadata[i].Type
	}
	return types
}

func compareConnectorMetadata(a, b ConnectorMetadata) int {
	if a.Priority < b.Priority {
		return -1
	}
	if a.Priority > b.Priority {
		return 1
	}
	if a.Type < b.Type {
		return -1
	}
	if a.Type > b.Type {
		return 1
	}
	return 0
}

func TestFeishuMetadataDoesNotAdvertiseWebhook(t *testing.T) {
	t.Parallel()

	meta := ConnectorMetadataRegistry[types.ConnectorTypeFeishu]

	for _, capability := range meta.Capabilities {
		if capability == "webhook" {
			t.Fatalf("Feishu connector should not advertise webhook until webhook sync is implemented")
		}
	}
}
