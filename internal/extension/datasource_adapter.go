package extension

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
)

const (
	maxCheckpointBytes = 1 << 20
	maxSyncFrames      = 1_000_000
)

type PluginBinding struct {
	Runtime      *RunningRuntime
	Manifest     *Manifest
	Resources    EffectiveResources
	ConfigSchema *jsonschema.Resolved
	lifecycle    *bindingLifecycle
}

type bindingLifecycle struct {
	mu       sync.Mutex
	active   int
	draining bool
	drained  chan struct{}
}

// NewPluginBinding creates a traffic binding with reference-counted draining.
// During an upgrade the manager publishes the healthy candidate first, marks
// the old binding draining, and waits for calls already using it to finish
// before stopping the old runtime.
func NewPluginBinding(
	runtime *RunningRuntime,
	manifest *Manifest,
	resources EffectiveResources,
	schema *jsonschema.Resolved,
) *PluginBinding {
	return &PluginBinding{
		Runtime: runtime, Manifest: manifest, Resources: resources, ConfigSchema: schema,
		lifecycle: &bindingLifecycle{drained: make(chan struct{})},
	}
}

func (b *PluginBinding) acquire() (func(), error) {
	if b == nil || b.lifecycle == nil {
		return func() {}, nil
	}
	b.lifecycle.mu.Lock()
	if b.lifecycle.draining {
		b.lifecycle.mu.Unlock()
		return nil, ErrRuntimeUnavailable
	}
	b.lifecycle.active++
	b.lifecycle.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			b.lifecycle.mu.Lock()
			b.lifecycle.active--
			if b.lifecycle.draining && b.lifecycle.active == 0 {
				close(b.lifecycle.drained)
			}
			b.lifecycle.mu.Unlock()
		})
	}, nil
}

func (b *PluginBinding) Drain(ctx context.Context) error {
	if b == nil || b.lifecycle == nil {
		return nil
	}
	b.lifecycle.mu.Lock()
	if !b.lifecycle.draining {
		b.lifecycle.draining = true
		if b.lifecycle.active == 0 {
			close(b.lifecycle.drained)
		}
	}
	drained := b.lifecycle.drained
	b.lifecycle.mu.Unlock()
	select {
	case <-drained:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type BindingResolver interface {
	ResolveDatasourceBinding(ctx context.Context, connectorType string) (*PluginBinding, error)
}

// DatasourceAdapter translates the public gRPC contract into WeKnora's stable
// Connector/StreamingConnector interfaces. The adapter is registered once;
// its resolver can atomically switch the healthy runtime during an upgrade.
type DatasourceAdapter struct {
	connectorType string
	resolver      BindingResolver
}

func NewDatasourceAdapter(connectorType string, resolver BindingResolver) (*DatasourceAdapter, error) {
	if !connectorPattern.MatchString(connectorType) {
		return nil, errors.New("plugin connector type is invalid")
	}
	if resolver == nil {
		return nil, errors.New("plugin binding resolver is required")
	}
	return &DatasourceAdapter{connectorType: connectorType, resolver: resolver}, nil
}

func (a *DatasourceAdapter) Type() string { return a.connectorType }

func (a *DatasourceAdapter) RequiresAtomicCheckpoints() bool { return true }

func (a *DatasourceAdapter) Validate(ctx context.Context, config *types.DataSourceConfig) error {
	binding, release, err := a.resolve(ctx)
	if err != nil {
		return err
	}
	defer release()
	call, err := binding.newCall(config)
	if err != nil {
		return err
	}
	defer call.cleanup()
	callCtx, cancel := context.WithTimeout(ctx, effectiveCallTimeout(binding.Resources))
	defer cancel()
	response, err := binding.Runtime.Client.ValidateConfig(callCtx, &pluginv1.ValidateConfigRequest{
		ConfigJson: call.configJSON, CallId: call.id, Secrets: call.secrets,
	})
	if err != nil {
		return fmt.Errorf("plugin ValidateConfig RPC: %w", err)
	}
	if response.GetValid() {
		return nil
	}
	violations := response.GetViolations()
	parts := make([]string, 0, min(len(violations), 10))
	for i, violation := range violations {
		if i == 10 {
			break
		}
		field := strings.TrimSpace(violation.GetField())
		description := strings.TrimSpace(violation.GetDescription())
		if field != "" {
			parts = append(parts, field+": "+description)
		} else if description != "" {
			parts = append(parts, description)
		}
	}
	if len(parts) == 0 {
		return errors.New("plugin rejected datasource configuration")
	}
	return errors.New("plugin rejected datasource configuration: " + strings.Join(parts, "; "))
}

func (a *DatasourceAdapter) ListResources(
	ctx context.Context, config *types.DataSourceConfig, parentID string,
) ([]types.Resource, error) {
	binding, release, err := a.resolve(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	call, err := binding.newCall(config)
	if err != nil {
		return nil, err
	}
	defer call.cleanup()
	callCtx, cancel := context.WithTimeout(ctx, effectiveCallTimeout(binding.Resources))
	defer cancel()
	response, err := binding.Runtime.Client.ListResources(callCtx, &pluginv1.ListResourcesRequest{
		ConfigJson: call.configJSON, ParentId: parentID, CallId: call.id, Secrets: call.secrets,
	})
	if err != nil {
		return nil, fmt.Errorf("plugin ListResources RPC: %w", err)
	}
	resources := make([]types.Resource, 0, len(response.GetResources()))
	for _, item := range response.GetResources() {
		if item == nil || item.GetExternalId() == "" {
			return nil, errors.New("plugin returned a resource without external_id")
		}
		resources = append(resources, types.Resource{
			ExternalID: item.GetExternalId(), Name: item.GetName(), Type: item.GetType(),
			Description: item.GetDescription(), URL: item.GetUrl(), ParentID: item.GetParentId(),
			HasChildren: item.GetHasChildren(), Metadata: stringMapToAny(item.GetMetadata()),
			ModifiedAt: unixMillis(item.GetModifiedAtUnixMs()),
		})
	}
	return resources, nil
}

func (a *DatasourceAdapter) ResolveResourceAncestors(
	ctx context.Context, config *types.DataSourceConfig, resourceIDs []string,
) ([]string, error) {
	binding, release, err := a.resolve(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	call, err := binding.newCall(config)
	if err != nil {
		return nil, err
	}
	defer call.cleanup()
	callCtx, cancel := context.WithTimeout(ctx, effectiveCallTimeout(binding.Resources))
	defer cancel()
	response, err := binding.Runtime.Client.ResolveResourceAncestors(callCtx, &pluginv1.ResolveResourceAncestorsRequest{
		ConfigJson: call.configJSON, ResourceIds: resourceIDs, CallId: call.id, Secrets: call.secrets,
	})
	if err != nil {
		return nil, fmt.Errorf("plugin ResolveResourceAncestors RPC: %w", err)
	}
	return uniqueSorted(response.GetAncestorIds()), nil
}

func (a *DatasourceAdapter) FetchAll(
	ctx context.Context, config *types.DataSourceConfig, resourceIDs []string,
) ([]types.FetchedItem, error) {
	collector := &collectingStreamHandler{}
	ctx = datasource.WithRequestedSyncMode(ctx, datasource.RequestedSyncModeFull)
	_, err := a.fetchStream(ctx, config, resourceIDs, nil, collector)
	return collector.items, err
}

func (a *DatasourceAdapter) FetchIncremental(
	ctx context.Context, config *types.DataSourceConfig, cursor *types.SyncCursor,
) ([]types.FetchedItem, *types.SyncCursor, error) {
	collector := &collectingStreamHandler{}
	ctx = datasource.WithRequestedSyncMode(ctx, datasource.RequestedSyncModeIncremental)
	next, err := a.fetchStream(ctx, config, config.ResourceIDs, cursor, collector)
	return collector.items, next, err
}

func (a *DatasourceAdapter) FetchStream(
	ctx context.Context, config *types.DataSourceConfig, cursor *types.SyncCursor, handler datasource.StreamHandler,
) (*types.SyncCursor, error) {
	if handler == nil {
		return nil, errors.New("plugin stream handler is required")
	}
	return a.fetchStream(ctx, config, config.ResourceIDs, cursor, handler)
}

func (a *DatasourceAdapter) fetchStream(
	ctx context.Context,
	config *types.DataSourceConfig,
	resourceIDs []string,
	cursor *types.SyncCursor,
	handler datasource.StreamHandler,
) (*types.SyncCursor, error) {
	binding, release, err := a.resolve(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	call, err := binding.newCall(config)
	if err != nil {
		return nil, err
	}
	defer call.cleanup()
	cursorJSON, err := json.Marshal(cursor)
	if err != nil {
		return nil, fmt.Errorf("encode plugin sync cursor: %w", err)
	}
	if cursor == nil {
		cursorJSON = nil
	}
	request := &pluginv1.SyncRequest{
		ConfigJson: call.configJSON, ResourceIds: resourceIDs, CursorJson: cursorJSON,
		MaxItemBytes: uint64(binding.Resources.OutputBytes), CallId: call.id, Secrets: call.secrets,
	}
	callCtx, cancel := context.WithTimeout(ctx, effectiveCallTimeout(binding.Resources))
	defer cancel()
	var stream syncEventStream
	if datasource.RequestedSyncModeFromContext(ctx) == datasource.RequestedSyncModeFull {
		stream, err = binding.Runtime.Client.FullSync(callCtx, request)
	} else {
		stream, err = binding.Runtime.Client.IncrementalSync(callCtx, request)
	}
	if err != nil {
		return nil, fmt.Errorf("open plugin sync stream: %w", err)
	}
	return consumeSyncStream(callCtx, stream, handler, binding.Resources.OutputBytes)
}

func (a *DatasourceAdapter) resolve(ctx context.Context) (*PluginBinding, func(), error) {
	binding, err := a.resolver.ResolveDatasourceBinding(ctx, a.connectorType)
	if err != nil {
		return nil, nil, err
	}
	if binding == nil || binding.Runtime == nil || binding.Runtime.Client == nil || binding.Manifest == nil || binding.Runtime.Broker == nil {
		return nil, nil, ErrRuntimeUnavailable
	}
	if binding.Manifest.Spec.Connector.Type != a.connectorType {
		return nil, nil, errors.New("plugin binding connector type mismatch")
	}
	release, err := binding.acquire()
	if err != nil {
		return nil, nil, err
	}
	return binding, release, nil
}

type pluginCall struct {
	id         string
	configJSON []byte
	secrets    []*pluginv1.SecretReference
	cleanup    func()
}

func (b *PluginBinding) newCall(config *types.DataSourceConfig) (*pluginCall, error) {
	if b == nil || b.Runtime == nil || b.Manifest == nil || b.Runtime.Broker == nil {
		return nil, ErrRuntimeUnavailable
	}
	if config == nil {
		return nil, errors.New("datasource configuration is required")
	}
	if b.ConfigSchema != nil {
		fullJSON, err := json.Marshal(config)
		if err != nil {
			return nil, errors.New("encode datasource configuration")
		}
		if err := ValidateConfigJSON(b.ConfigSchema, fullJSON); err != nil {
			// Do not return the validator's detail: a schema using const/enum can
			// embed credential values in the error string.
			return nil, errors.New("datasource configuration does not satisfy plugin schema")
		}
	}
	publicConfig := struct {
		Type              string                 `json:"type"`
		ResourceIDs       []string               `json:"resource_ids"`
		Settings          map[string]interface{} `json:"settings"`
		MultimodalEnabled bool                   `json:"multimodal_enabled"`
	}{
		Type: config.Type, ResourceIDs: config.ResourceIDs, Settings: config.Settings,
		MultimodalEnabled: config.MultimodalEnabled,
	}
	configJSON, err := json.Marshal(publicConfig)
	if err != nil {
		return nil, errors.New("encode non-secret datasource configuration")
	}
	callID := uuid.NewString()
	refs, cleanup, err := b.Runtime.Broker.Issue(callID, config.Credentials, declaredSecretNames(b.Manifest))
	if err != nil {
		return nil, err
	}
	return &pluginCall{id: callID, configJSON: configJSON, secrets: refs, cleanup: cleanup}, nil
}

type syncEventStream interface {
	Recv() (*pluginv1.SyncEvent, error)
}

func consumeSyncStream(
	ctx context.Context,
	stream syncEventStream,
	handler datasource.StreamHandler,
	outputLimit int64,
) (*types.SyncCursor, error) {
	if outputLimit <= 0 || outputLimit > 64<<20 {
		outputLimit = 16 << 20
	}
	var (
		frames             int
		totalBytes         int64
		nextSequence       uint64 = 1
		checkpointSequence uint64
		lastCursor         *types.SyncCursor
		sawCheckpoint      bool
	)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		event, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			if !sawCheckpoint {
				return nil, errors.New("plugin sync ended without a durable checkpoint")
			}
			return lastCursor, nil
		}
		if err != nil {
			return nil, fmt.Errorf("receive plugin sync event: %w", err)
		}
		if event == nil {
			return nil, errors.New("plugin returned a nil sync event")
		}
		frames++
		if frames > maxSyncFrames {
			return nil, fmt.Errorf("plugin sync exceeded %d frames", maxSyncFrames)
		}
		frameBytes := int64(proto.Size(event))
		totalBytes += frameBytes
		if frameBytes > outputLimit+(1<<20) || totalBytes > outputLimit {
			return nil, fmt.Errorf("plugin sync output exceeded %d bytes", outputLimit)
		}

		switch payload := event.GetPayload().(type) {
		case *pluginv1.SyncEvent_Item:
			item := payload.Item
			if item == nil || item.GetExternalId() == "" {
				return nil, errors.New("plugin returned an item without external_id")
			}
			if item.GetSequence() != nextSequence {
				return nil, fmt.Errorf("plugin item sequence %d, expected %d", item.GetSequence(), nextSequence)
			}
			if int64(len(item.GetContent())) > outputLimit {
				return nil, fmt.Errorf("plugin item %d exceeds output limit", item.GetSequence())
			}
			converted := types.FetchedItem{
				ExternalID: item.GetExternalId(), Title: item.GetTitle(), Content: item.GetContent(),
				ContentType: item.GetContentType(), FileName: item.GetFileName(), URL: item.GetUrl(),
				UpdatedAt: unixMillis(item.GetUpdatedAtUnixMs()), Metadata: item.GetMetadata(),
				IsDeleted: item.GetIsDeleted(), SourceResourceID: item.GetSourceResourceId(),
			}
			if err := handler.Emit(ctx, converted); err != nil {
				return nil, fmt.Errorf("durably accept plugin item sequence %d: %w", item.GetSequence(), err)
			}
			nextSequence++

		case *pluginv1.SyncEvent_Checkpoint:
			checkpoint := payload.Checkpoint
			if checkpoint == nil || checkpoint.GetBatchId() == "" {
				return nil, errors.New("plugin checkpoint requires batch_id")
			}
			through := checkpoint.GetThroughSequence()
			if through != nextSequence-1 || through < checkpointSequence {
				return nil, fmt.Errorf("plugin checkpoint through_sequence %d is not durably accepted", through)
			}
			if len(checkpoint.GetCursorJson()) == 0 || len(checkpoint.GetCursorJson()) > maxCheckpointBytes {
				return nil, errors.New("plugin checkpoint cursor is empty or too large")
			}
			var decoded types.SyncCursor
			if err := json.Unmarshal(checkpoint.GetCursorJson(), &decoded); err != nil {
				return nil, fmt.Errorf("decode plugin checkpoint cursor: %w", err)
			}
			if err := handler.Checkpoint(ctx, &decoded); err != nil {
				return nil, fmt.Errorf("persist plugin checkpoint: %w", err)
			}
			checkpointSequence = through
			lastCursor = &decoded
			sawCheckpoint = true

		case *pluginv1.SyncEvent_Progress, *pluginv1.SyncEvent_Warning:
			// Progress and warning frames are advisory. Their byte/frame cost is
			// still charged above, but their counters are never trusted.
		default:
			return nil, errors.New("plugin returned a sync event without payload")
		}
	}
}

type collectingStreamHandler struct {
	items  []types.FetchedItem
	cursor *types.SyncCursor
}

func (h *collectingStreamHandler) Emit(_ context.Context, item types.FetchedItem) error {
	h.items = append(h.items, item)
	return nil
}

func (h *collectingStreamHandler) Checkpoint(_ context.Context, cursor *types.SyncCursor) error {
	h.cursor = cursor
	return nil
}

func unixMillis(value int64) time.Time {
	if value <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(value).UTC()
}

func stringMapToAny(values map[string]string) map[string]interface{} {
	if len(values) == 0 {
		return nil
	}
	result := make(map[string]interface{}, len(values))
	for key, value := range values {
		result[key] = value
	}
	return result
}
