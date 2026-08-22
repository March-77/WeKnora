package types

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// PluginInstanceState is the durable lifecycle state of one tenant-scoped
// plugin instance. Runtime processes may be short lived; this state is the
// control plane's source of truth across restarts.
type PluginInstanceState string

const (
	PluginInstanceStateInstalled PluginInstanceState = "installed"
	PluginInstanceStateStarting  PluginInstanceState = "starting"
	PluginInstanceStateRunning   PluginInstanceState = "running"
	PluginInstanceStateDegraded  PluginInstanceState = "degraded"
	PluginInstanceStateStopped   PluginInstanceState = "stopped"
)

// PluginEventType names immutable lifecycle and security events emitted by
// KnoraPlug. It remains a string so new plugin capabilities can add event
// classes without a schema migration.
type PluginEventType string

const (
	PluginEventInstalled        PluginEventType = "installed"
	PluginEventStarted          PluginEventType = "started"
	PluginEventStopped          PluginEventType = "stopped"
	PluginEventHealthChanged    PluginEventType = "health_changed"
	PluginEventUpgraded         PluginEventType = "upgraded"
	PluginEventRolledBack       PluginEventType = "rolled_back"
	PluginEventConfigUpdated    PluginEventType = "config_updated"
	PluginEventPermissionDenied PluginEventType = "permission_denied"
)

// PluginEventOutcome records the result of a lifecycle or security event.
type PluginEventOutcome string

const (
	PluginEventOutcomeSuccess PluginEventOutcome = "success"
	PluginEventOutcomeFailed  PluginEventOutcome = "failed"
	PluginEventOutcomeDenied  PluginEventOutcome = "denied"
)

// PluginCatalog is one immutable revision of a plugin manifest. A plugin_id
// may have many revisions; old rows are deliberately retained so an instance
// can roll back to a previously healthy image digest.
type PluginCatalog struct {
	ID             uint64    `json:"id"              gorm:"primaryKey;autoIncrement"`
	PluginID       string    `json:"plugin_id"       gorm:"type:varchar(255);not null;uniqueIndex:idx_plugin_catalog_revision,priority:1"`
	Revision       uint64    `json:"revision"        gorm:"not null;uniqueIndex:idx_plugin_catalog_revision,priority:2"`
	APIVersion     string    `json:"api_version"     gorm:"type:varchar(64);not null"`
	Kind           string    `json:"kind"            gorm:"type:varchar(64);not null"`
	ConnectorType  string    `json:"connector_type"  gorm:"type:varchar(64);not null;default:''"`
	Name           string    `json:"name"            gorm:"type:varchar(255);not null"`
	Version        string    `json:"version"         gorm:"type:varchar(64);not null"`
	Image          string    `json:"image"           gorm:"type:varchar(1024);not null"`
	ImageDigest    string    `json:"image_digest"    gorm:"type:varchar(255);not null"`
	ManifestDigest string    `json:"manifest_digest" gorm:"type:varchar(255);not null;default:''"`
	Entrypoint     string    `json:"entrypoint"      gorm:"type:varchar(1024);not null;default:''"`
	Manifest       JSON      `json:"manifest"        gorm:"type:jsonb;not null"`
	ConfigSchema   JSON      `json:"config_schema"   gorm:"type:jsonb;not null"`
	CreatedBy      string    `json:"created_by"      gorm:"type:varchar(36);not null;default:''"`
	CreatedAt      time.Time `json:"created_at"`
}

func (PluginCatalog) TableName() string { return "plugin_catalog" }

// BeforeCreate supplies the canonical empty JSON object when a caller only
// uses the promoted catalog columns. The repository intentionally exposes no
// update or delete operation for catalog rows.
func (p *PluginCatalog) BeforeCreate(_ *gorm.DB) error {
	if len(p.Manifest) == 0 {
		p.Manifest = JSON([]byte("{}"))
	}
	if len(p.ConfigSchema) == 0 {
		p.ConfigSchema = JSON([]byte("{}"))
	}
	return nil
}

// PluginInstance is a tenant-owned activation of a catalog plugin. Both the
// plugin id and the display name are unique inside a tenant (but reusable by
// another tenant). Config may contain non-sensitive plugin settings only;
// credentials are resolved by the runtime and are never represented by this
// persistence model.
type PluginInstance struct {
	ID       string `json:"id"        gorm:"type:varchar(36);primaryKey"`
	TenantID uint64 `json:"tenant_id" gorm:"not null;uniqueIndex:idx_plugin_instances_tenant_plugin,priority:1;uniqueIndex:idx_plugin_instances_tenant_name,priority:1;index:idx_plugin_instances_tenant_state,priority:1"`
	PluginID string `json:"plugin_id" gorm:"type:varchar(255);not null;uniqueIndex:idx_plugin_instances_tenant_plugin,priority:2"`
	Name     string `json:"name"      gorm:"type:varchar(255);not null;uniqueIndex:idx_plugin_instances_tenant_name,priority:2"`

	CatalogRevision         uint64  `json:"catalog_revision"                    gorm:"not null"`
	ActiveDigest            string  `json:"active_digest"                      gorm:"type:varchar(255);not null"`
	PreviousCatalogRevision *uint64 `json:"previous_catalog_revision,omitempty"`
	PreviousDigest          string  `json:"previous_digest,omitempty"          gorm:"type:varchar(255);not null;default:''"`

	State         PluginInstanceState `json:"state"          gorm:"type:varchar(32);not null;default:'installed';index:idx_plugin_instances_tenant_state,priority:2"`
	Config        JSON                `json:"config"         gorm:"type:jsonb;not null"`
	StatusMessage string              `json:"status_message" gorm:"type:text;not null;default:''"`
	RuntimeRef    string              `json:"runtime_ref"    gorm:"type:varchar(512);not null;default:''"`
	NodeID        string              `json:"node_id"        gorm:"type:varchar(255);not null;default:''"`
	// Generation is the control plane's desired revision/config generation;
	// ObservedGeneration is the latest generation confirmed by the runtime.
	Generation         uint64     `json:"generation"          gorm:"not null;default:1"`
	ObservedGeneration uint64     `json:"observed_generation" gorm:"not null;default:0"`
	LastHealthAt       *time.Time `json:"last_health_at,omitempty"`
	StartedAt          *time.Time `json:"started_at,omitempty"`
	StoppedAt          *time.Time `json:"stopped_at,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

func (PluginInstance) TableName() string { return "plugin_instances" }

func (p *PluginInstance) BeforeCreate(_ *gorm.DB) error {
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	if p.State == "" {
		p.State = PluginInstanceStateInstalled
	}
	if len(p.Config) == 0 {
		p.Config = JSON([]byte("{}"))
	}
	if p.Generation == 0 {
		p.Generation = 1
	}
	return nil
}

// PluginRuntimeObservation is one complete runtime-side snapshot used by the
// repository CAS. Pointer timestamps are intentional: nil explicitly clears a
// stale value when a runtime is replaced or stopped.
type PluginRuntimeObservation struct {
	State              PluginInstanceState `json:"state"`
	RuntimeRef         string              `json:"runtime_ref"`
	NodeID             string              `json:"node_id"`
	ObservedGeneration uint64              `json:"observed_generation"`
	StatusMessage      string              `json:"status_message"`
	LastHealthAt       *time.Time          `json:"last_health_at,omitempty"`
	StartedAt          *time.Time          `json:"started_at,omitempty"`
	StoppedAt          *time.Time          `json:"stopped_at,omitempty"`
}

// PluginEvent is an append-only tenant-scoped lifecycle/security event. ID is
// the monotonic polling cursor; CreatedAt is descriptive and is not used for
// pagination, so equal timestamps cannot skip an event.
type PluginEvent struct {
	ID              uint64             `json:"id"               gorm:"primaryKey;autoIncrement;index:idx_plugin_events_tenant_cursor,priority:2"`
	TenantID        uint64             `json:"tenant_id"        gorm:"not null;index:idx_plugin_events_tenant_cursor,priority:1;index:idx_plugin_events_instance_cursor,priority:1"`
	InstanceID      string             `json:"instance_id"      gorm:"type:varchar(36);not null;default:'';index:idx_plugin_events_instance_cursor,priority:2"`
	PluginID        string             `json:"plugin_id"        gorm:"type:varchar(255);not null;default:'';index"`
	CatalogRevision uint64             `json:"catalog_revision" gorm:"not null;default:0"`
	ImageDigest     string             `json:"image_digest"     gorm:"type:varchar(255);not null;default:''"`
	Type            PluginEventType    `json:"type"             gorm:"type:varchar(64);not null;index"`
	Outcome         PluginEventOutcome `json:"outcome"          gorm:"type:varchar(16);not null;default:'success'"`
	ActorUserID     string             `json:"actor_user_id"    gorm:"type:varchar(36);not null;default:''"`
	Message         string             `json:"message"          gorm:"type:text;not null;default:''"`
	Details         JSON               `json:"details"          gorm:"type:jsonb;not null"`
	CreatedAt       time.Time          `json:"created_at"`
}

func (PluginEvent) TableName() string { return "plugin_events" }

func (p *PluginEvent) BeforeCreate(_ *gorm.DB) error {
	if p.Outcome == "" {
		p.Outcome = PluginEventOutcomeSuccess
	}
	if len(p.Details) == 0 {
		p.Details = JSON([]byte("{}"))
	}
	return nil
}
