package datasource

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"sync"

	"github.com/Tencent/WeKnora/internal/types"
)

// Connector is the interface that all external data source connectors must implement.
// Each connector (Feishu, Notion, Confluence, etc.) provides an implementation of this interface.
type Connector interface {
	// Type returns the connector type identifier (e.g., "feishu", "notion")
	Type() string

	// Validate verifies that the provided configuration is valid by testing connectivity
	// and checking credentials. Returns error if validation fails.
	Validate(ctx context.Context, config *types.DataSourceConfig) error

	// ListResources lists available resources that can be synced (documents, spaces, folders, etc.)
	// Returns a list of Resource objects that the user can select for syncing.
	//
	// parentID controls lazy (on-demand) loading of hierarchical resources:
	//   - parentID == "" → return the top-level resources (e.g. Feishu wiki spaces).
	//   - parentID != "" → return only the direct children of that resource.
	// Connectors whose listing is already flat or returns the full tree in a single
	// call may ignore parentID for the root call and return an empty slice for any
	// non-empty parentID.
	ListResources(ctx context.Context, config *types.DataSourceConfig, parentID string) ([]types.Resource, error)

	// ResolveResourceAncestors resolves, for each of the given resource IDs, the
	// ExternalIDs of every ancestor whose direct children must be loaded so a
	// lazily-loaded picker can reveal a pre-existing (possibly deeply nested)
	// selection. The returned set is deduplicated and unordered.
	//
	// It exists so connectors that load their tree one level at a time (e.g. the
	// Feishu wiki) can expose, in O(depth) per selection, the path back to the
	// root without re-traversing the whole tree. Connectors that already return
	// the full tree (Notion) or a flat list (Yuque) have nothing to reveal and
	// return an empty slice.
	ResolveResourceAncestors(
		ctx context.Context, config *types.DataSourceConfig, resourceIDs []string,
	) ([]string, error)

	// FetchAll performs a full sync of the specified resources.
	// Returns all items from the given resource IDs.
	FetchAll(ctx context.Context, config *types.DataSourceConfig, resourceIDs []string) ([]types.FetchedItem, error)

	// FetchIncremental performs an incremental sync based on the provided cursor.
	// Returns items that have changed since the last sync, a new cursor for the next sync,
	// and an error if the operation fails.
	FetchIncremental(ctx context.Context, config *types.DataSourceConfig, cursor *types.SyncCursor) ([]types.FetchedItem, *types.SyncCursor, error)
}

// StreamHandler receives items and progress checkpoints emitted during a
// streaming fetch. The service implements it to ingest each item as it arrives
// (bounding memory to one item instead of the whole wiki) and to persist the
// connector cursor at page boundaries, so a sync that times out mid-traversal
// resumes from the last checkpoint instead of restarting from scratch
// (Tencent/WeKnora#2136).
type StreamHandler interface {
	// Emit ingests a single fetched item. Returning an error aborts the
	// stream: the connector stops fetching and propagates the error, since a
	// failed ingest means the sync is failing and further API calls are wasted.
	Emit(ctx context.Context, item types.FetchedItem) error

	// Checkpoint persists the cursor reached so far. The cursor is only valid
	// for the duration of the call (the connector may keep mutating its backing
	// maps afterwards), so implementations must serialize it synchronously.
	//
	// The cursor MUST be a complete resumable snapshot, not a delta: resuming
	// from it must reproduce all progress so far. This is what lets the service
	// treat a checkpoint as a safe restart point and, for a full sync, drop the
	// prior baseline without losing already-synced state.
	Checkpoint(ctx context.Context, cursor *types.SyncCursor) error
}

// StreamingConnector is an optional interface. Connectors that implement it let
// the service interleave fetch→ingest→checkpoint so a large sync persists
// incrementally and resumes after a timeout, rather than holding every item in
// memory and losing all progress on retry. Connectors that do not implement it
// fall back to FetchAll / FetchIncremental unchanged.
type StreamingConnector interface {
	Connector

	// FetchStream walks the configured resources starting from cursor (nil =
	// from the beginning / full sync), calling h.Emit for each changed item and
	// h.Checkpoint at page boundaries. It returns the final cursor for the next
	// sync. Nodes already recorded in cursor at their current edit time are
	// skipped, which is what makes a resumed sync converge.
	FetchStream(
		ctx context.Context, config *types.DataSourceConfig,
		cursor *types.SyncCursor, h StreamHandler,
	) (*types.SyncCursor, error)
}

// ConnectorResolver is the smallest dependency needed by services that dispatch
// work to a connector. Keeping this contract separate from ConnectorRegistry
// allows dynamically managed connectors to provide their own resolution layer
// without coupling application services to a concrete registry implementation.
type ConnectorResolver interface {
	Get(connectorType string) (Connector, error)
}

// ConnectorRegistry manages the registration and lookup of available connectors
// and their presentation metadata. All returned collection and metadata values
// are snapshots: callers may sort or mutate them without affecting the registry.
type ConnectorRegistry struct {
	mu         sync.RWMutex
	connectors map[string]Connector
	metadata   map[string]ConnectorMetadata
}

var _ ConnectorResolver = (*ConnectorRegistry)(nil)

// NewConnectorRegistry creates a new connector registry
func NewConnectorRegistry() *ConnectorRegistry {
	return &ConnectorRegistry{
		connectors: make(map[string]Connector),
		metadata:   make(map[string]ConnectorMetadata),
	}
}

// Register registers a connector with the registry. A connector type has a
// single owner: callers must explicitly unregister it before registering a new
// implementation. Built-in metadata is copied into the registry when present.
func (r *ConnectorRegistry) Register(connector Connector) error {
	connectorType, err := validateConnector(connector)
	if err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureInitializedLocked()
	if _, exists := r.connectors[connectorType]; exists {
		return ErrConnectorAlreadyRegistered
	}

	r.connectors[connectorType] = connector
	if meta, ok := ConnectorMetadataRegistry[connectorType]; ok {
		meta.Available = true
		r.metadata[connectorType] = cloneConnectorMetadata(meta)
	}
	return nil
}

// RegisterWithMetadata atomically registers a connector and its metadata. This
// is the preferred path for dynamically discovered connectors because readers
// can never observe a connector without its catalog entry.
func (r *ConnectorRegistry) RegisterWithMetadata(connector Connector, metadata ConnectorMetadata) error {
	connectorType, err := validateConnector(connector)
	if err != nil {
		return err
	}
	if err := validateConnectorMetadata(metadata, connectorType); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureInitializedLocked()
	if _, exists := r.connectors[connectorType]; exists {
		return ErrConnectorAlreadyRegistered
	}

	r.connectors[connectorType] = connector
	metadata.Available = true
	r.metadata[connectorType] = cloneConnectorMetadata(metadata)
	return nil
}

// RegisterMetadata atomically installs or replaces metadata for an existing
// connector. Replacing metadata is intentional: a healthy dynamic plugin may
// publish updated display information without replacing its connector adapter.
func (r *ConnectorRegistry) RegisterMetadata(metadata ConnectorMetadata) error {
	if err := validateConnectorMetadata(metadata, ""); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureInitializedLocked()
	if _, exists := r.connectors[metadata.Type]; !exists {
		return ErrConnectorNotFound
	}
	metadata.Available = true
	r.metadata[metadata.Type] = cloneConnectorMetadata(metadata)
	return nil
}

// Unregister removes a connector and its dynamic metadata atomically.
func (r *ConnectorRegistry) Unregister(connectorType string) error {
	if strings.TrimSpace(connectorType) == "" {
		return ErrConnectorTypeEmpty
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.connectors[connectorType]; !exists {
		return ErrConnectorNotFound
	}
	delete(r.connectors, connectorType)
	delete(r.metadata, connectorType)
	return nil
}

// Get retrieves a connector by type.
func (r *ConnectorRegistry) Get(connectorType string) (Connector, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	connector, exists := r.connectors[connectorType]
	if !exists {
		return nil, ErrConnectorNotFound
	}
	return connector, nil
}

// List returns a deterministic snapshot of all registered connector types.
func (r *ConnectorRegistry) List() []string {
	r.mu.RLock()
	types := make([]string, 0, len(r.connectors))
	for t := range r.connectors {
		types = append(types, t)
	}
	r.mu.RUnlock()

	sort.Strings(types)
	return types
}

// GetMetadata returns a detached snapshot of a connector's registered metadata.
func (r *ConnectorRegistry) GetMetadata(connectorType string) (ConnectorMetadata, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	metadata, exists := r.metadata[connectorType]
	if !exists {
		return ConnectorMetadata{}, ErrConnectorMetadataNotFound
	}
	return cloneConnectorMetadata(metadata), nil
}

// ListMetadata returns registered metadata ordered by priority and then type.
// Metadata-less connectors are intentionally omitted until they publish an
// entry, while Register automatically seeds metadata for known built-ins.
func (r *ConnectorRegistry) ListMetadata() []ConnectorMetadata {
	r.mu.RLock()
	metadata := make([]ConnectorMetadata, 0, len(r.metadata))
	for _, meta := range r.metadata {
		metadata = append(metadata, cloneConnectorMetadata(meta))
	}
	r.mu.RUnlock()

	sortConnectorMetadata(metadata)
	return metadata
}

func (r *ConnectorRegistry) ensureInitializedLocked() {
	if r.connectors == nil {
		r.connectors = make(map[string]Connector)
	}
	if r.metadata == nil {
		r.metadata = make(map[string]ConnectorMetadata)
	}
}

func validateConnector(connector Connector) (string, error) {
	if connector == nil {
		return "", ErrConnectorNil
	}
	connectorType := connector.Type()
	if strings.TrimSpace(connectorType) == "" {
		return "", ErrConnectorTypeEmpty
	}
	return connectorType, nil
}

func validateConnectorMetadata(metadata ConnectorMetadata, connectorType string) error {
	if strings.TrimSpace(metadata.Type) == "" {
		return ErrConnectorMetadataTypeEmpty
	}
	if connectorType != "" && metadata.Type != connectorType {
		return ErrConnectorMetadataTypeMismatch
	}
	return nil
}

func cloneConnectorMetadata(metadata ConnectorMetadata) ConnectorMetadata {
	metadata.Capabilities = append([]string(nil), metadata.Capabilities...)
	metadata.SecretFields = append([]string(nil), metadata.SecretFields...)
	metadata.ConfigSchema = append(json.RawMessage(nil), metadata.ConfigSchema...)
	return metadata
}

func sortConnectorMetadata(metadata []ConnectorMetadata) {
	sort.Slice(metadata, func(i, j int) bool {
		if metadata[i].Priority != metadata[j].Priority {
			return metadata[i].Priority < metadata[j].Priority
		}
		return metadata[i].Type < metadata[j].Type
	})
}

// ConnectorMetadata provides metadata about available connectors
type ConnectorMetadata struct {
	Type         string          `json:"type"`
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	Icon         string          `json:"icon,omitempty"`
	Priority     int             `json:"priority"`     // Priority order for UI display (lower = higher priority)
	AuthType     string          `json:"auth_type"`    // "oauth2", "api_key", "token", etc.
	Capabilities []string        `json:"capabilities"` // "incremental", "webhook", "deletion_sync", etc.
	Available    bool            `json:"available"`
	ConfigSchema json.RawMessage `json:"config_schema,omitempty"`
	SecretFields []string        `json:"secret_fields,omitempty"`
}

// ConnectorMetadataRegistry is the legacy catalog for built-in and planned
// connectors. It remains exported for source compatibility; treat it as
// read-only after process initialization. Runtime extensions should use the
// concurrency-safe ConnectorRegistry metadata methods instead.
var ConnectorMetadataRegistry = map[string]ConnectorMetadata{
	types.ConnectorTypeFeishu: {
		Type:         types.ConnectorTypeFeishu,
		Name:         "Feishu (飞书)",
		Description:  "Sync documents, wikis, and content from Feishu",
		Priority:     0,
		AuthType:     "oauth2",
		Capabilities: []string{"incremental", "deletion_sync"},
	},
	types.ConnectorTypeLark: {
		Type:         types.ConnectorTypeLark,
		Name:         "Lark",
		Description:  "Sync documents, wikis, and content from Lark (Feishu international)",
		Priority:     0,
		AuthType:     "oauth2",
		Capabilities: []string{"incremental", "deletion_sync"},
	},
	types.ConnectorTypeFeishuDrive: {
		Type:         types.ConnectorTypeFeishuDrive,
		Name:         "Feishu Drive (飞书云盘)",
		Description:  "Sync documents and files from a Feishu Drive folder",
		Priority:     0,
		AuthType:     "oauth2",
		Capabilities: []string{"incremental", "deletion_sync"},
	},
	types.ConnectorTypeLarkDrive: {
		Type:         types.ConnectorTypeLarkDrive,
		Name:         "Lark Drive",
		Description:  "Sync documents and files from a Lark Drive folder",
		Priority:     0,
		AuthType:     "oauth2",
		Capabilities: []string{"incremental", "deletion_sync"},
	},
	types.ConnectorTypeNotion: {
		Type:         types.ConnectorTypeNotion,
		Name:         "Notion",
		Description:  "Sync pages and databases from Notion",
		Priority:     1,
		AuthType:     "api_key",
		Capabilities: []string{"incremental"},
	},
	types.ConnectorTypeConfluence: {
		Type:         types.ConnectorTypeConfluence,
		Name:         "Confluence",
		Description:  "Sync spaces and pages from Atlassian Confluence",
		Priority:     2,
		AuthType:     "api_key",
		Capabilities: []string{"incremental"},
	},
	types.ConnectorTypeYuque: {
		Type:         types.ConnectorTypeYuque,
		Name:         "Yuque (语雀)",
		Description:  "Sync knowledge bases and documents from Yuque",
		Priority:     3,
		AuthType:     "api_key",
		Capabilities: []string{"incremental"},
	},
	types.ConnectorTypeIMA: {
		Type:         types.ConnectorTypeIMA,
		Name:         "Tencent IMA (ima.qq.com)",
		Description:  "Sync knowledge bases and documents from Tencent IMA",
		Priority:     3,
		AuthType:     "api_key",
		Capabilities: []string{"incremental", "deletion_sync"},
	},
	types.ConnectorTypeGitHub: {
		Type:         types.ConnectorTypeGitHub,
		Name:         "GitHub",
		Description:  "Sync repositories, wikis, and issues from GitHub",
		Priority:     4,
		AuthType:     "oauth2",
		Capabilities: []string{"incremental"},
	},
	types.ConnectorTypeGoogleDrive: {
		Type:         types.ConnectorTypeGoogleDrive,
		Name:         "Google Drive",
		Description:  "Sync documents and files from Google Drive",
		Priority:     5,
		AuthType:     "oauth2",
		Capabilities: []string{"incremental"},
	},
	types.ConnectorTypeOneDrive: {
		Type:         types.ConnectorTypeOneDrive,
		Name:         "OneDrive / SharePoint",
		Description:  "Sync documents and files from Microsoft OneDrive",
		Priority:     6,
		AuthType:     "oauth2",
		Capabilities: []string{"incremental"},
	},
	types.ConnectorTypeDingTalk: {
		Type:         types.ConnectorTypeDingTalk,
		Name:         "DingTalk (钉钉)",
		Description:  "Sync documents and content from DingTalk",
		Priority:     7,
		AuthType:     "api_key",
		Capabilities: []string{"incremental"},
	},
	types.ConnectorTypeWebCrawler: {
		Type:         types.ConnectorTypeWebCrawler,
		Name:         "Web Crawler (Sitemap)",
		Description:  "Crawl websites via Sitemap.xml",
		Priority:     9,
		AuthType:     "none",
		Capabilities: []string{},
	},
	types.ConnectorTypeSlack: {
		Type:         types.ConnectorTypeSlack,
		Name:         "Slack",
		Description:  "Sync channel messages and files from Slack",
		Priority:     10,
		AuthType:     "oauth2",
		Capabilities: []string{"incremental"},
	},
	types.ConnectorTypeIMAP: {
		Type:         types.ConnectorTypeIMAP,
		Name:         "Email (IMAP)",
		Description:  "Sync email content from IMAP servers",
		Priority:     11,
		AuthType:     "password",
		Capabilities: []string{},
	},
	types.ConnectorTypeRSS: {
		Type:         types.ConnectorTypeRSS,
		Name:         "RSS / Atom Feed",
		Description:  "Sync articles from RSS/Atom feeds",
		Priority:     12,
		AuthType:     "custom",
		Capabilities: []string{"incremental"},
	},
	types.ConnectorTypeGitLab: {
		Type:         types.ConnectorTypeGitLab,
		Name:         "GitLab",
		Description:  "Sync files from GitLab projects",
		Priority:     8,
		AuthType:     "token",
		Capabilities: []string{"incremental", "hierarchical"},
	},
}

// ListAvailableConnectors returns a detached snapshot of the legacy built-in
// catalog, sorted deterministically by priority and then type. New code that
// needs the currently registered runtime catalog should use
// ConnectorRegistry.ListMetadata.
func ListAvailableConnectors() []ConnectorMetadata {
	metadata := make([]ConnectorMetadata, 0, len(ConnectorMetadataRegistry))
	for _, meta := range ConnectorMetadataRegistry {
		meta.Available = true
		metadata = append(metadata, cloneConnectorMetadata(meta))
	}
	sortConnectorMetadata(metadata)
	return metadata
}
