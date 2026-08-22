package dto

import (
	"encoding/json"
	"time"

	"github.com/Tencent/WeKnora/internal/extension"
	"github.com/Tencent/WeKnora/internal/types"
)

type PluginCatalogResponse struct {
	PluginID       string          `json:"plugin_id"`
	Revision       uint64          `json:"revision"`
	Name           string          `json:"name"`
	Version        string          `json:"version"`
	Kind           string          `json:"kind"`
	ConnectorType  string          `json:"connector_type"`
	Image          string          `json:"image"`
	ImageDigest    string          `json:"image_digest"`
	ManifestDigest string          `json:"manifest_digest"`
	Manifest       json.RawMessage `json:"manifest"`
	ConfigSchema   json.RawMessage `json:"config_schema"`
	CreatedBy      string          `json:"created_by,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
}

type PluginInstanceResponse struct {
	ID                      string                    `json:"id"`
	TenantID                uint64                    `json:"tenant_id"`
	PluginID                string                    `json:"plugin_id"`
	Name                    string                    `json:"name"`
	CatalogRevision         uint64                    `json:"catalog_revision"`
	ActiveDigest            string                    `json:"active_digest"`
	PreviousCatalogRevision *uint64                   `json:"previous_catalog_revision,omitempty"`
	PreviousDigest          string                    `json:"previous_digest,omitempty"`
	State                   types.PluginInstanceState `json:"state"`
	Generation              uint64                    `json:"generation"`
	ObservedGeneration      uint64                    `json:"observed_generation"`
	StatusMessage           string                    `json:"status_message"`
	LastHealthAt            *time.Time                `json:"last_health_at,omitempty"`
	StartedAt               *time.Time                `json:"started_at,omitempty"`
	StoppedAt               *time.Time                `json:"stopped_at,omitempty"`
	CreatedAt               time.Time                 `json:"created_at"`
	UpdatedAt               time.Time                 `json:"updated_at"`
}

type PluginEventResponse struct {
	ID              uint64                   `json:"id"`
	InstanceID      string                   `json:"instance_id"`
	PluginID        string                   `json:"plugin_id"`
	CatalogRevision uint64                   `json:"catalog_revision"`
	ImageDigest     string                   `json:"image_digest"`
	Type            types.PluginEventType    `json:"type"`
	Outcome         types.PluginEventOutcome `json:"outcome"`
	ActorUserID     string                   `json:"actor_user_id,omitempty"`
	Message         string                   `json:"message"`
	Details         json.RawMessage          `json:"details"`
	CreatedAt       time.Time                `json:"created_at"`
}

type PluginHealthResponse struct {
	InstanceID string    `json:"instance_id"`
	State      string    `json:"state"`
	Message    string    `json:"message"`
	CheckedAt  time.Time `json:"checked_at"`
	Runtime    struct {
		Running     bool   `json:"running"`
		OOMKilled   bool   `json:"oom_killed"`
		ExitCode    int    `json:"exit_code"`
		NetworkMode string `json:"network_mode"`
	} `json:"runtime"`
	Metrics any `json:"metrics,omitempty"`
}

func NewPluginCatalogResponse(value *types.PluginCatalog) *PluginCatalogResponse {
	if value == nil {
		return nil
	}
	return &PluginCatalogResponse{
		PluginID: value.PluginID, Revision: value.Revision, Name: value.Name,
		Version: value.Version, Kind: value.Kind, ConnectorType: value.ConnectorType,
		Image: value.Image, ImageDigest: value.ImageDigest, ManifestDigest: value.ManifestDigest,
		Manifest: cloneRaw(value.Manifest), ConfigSchema: cloneRaw(value.ConfigSchema),
		CreatedBy: value.CreatedBy, CreatedAt: value.CreatedAt,
	}
}

func NewPluginCatalogResponses(values []*types.PluginCatalog) []*PluginCatalogResponse {
	result := make([]*PluginCatalogResponse, 0, len(values))
	for _, value := range values {
		result = append(result, NewPluginCatalogResponse(value))
	}
	return result
}

func NewPluginInstanceResponse(value *types.PluginInstance) *PluginInstanceResponse {
	if value == nil {
		return nil
	}
	return &PluginInstanceResponse{
		ID: value.ID, TenantID: value.TenantID, PluginID: value.PluginID, Name: value.Name,
		CatalogRevision: value.CatalogRevision, ActiveDigest: value.ActiveDigest,
		PreviousCatalogRevision: value.PreviousCatalogRevision, PreviousDigest: value.PreviousDigest,
		State: value.State, Generation: value.Generation, ObservedGeneration: value.ObservedGeneration,
		StatusMessage: value.StatusMessage, LastHealthAt: value.LastHealthAt,
		StartedAt: value.StartedAt, StoppedAt: value.StoppedAt,
		CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt,
	}
}

func NewPluginInstanceResponses(values []*types.PluginInstance) []*PluginInstanceResponse {
	result := make([]*PluginInstanceResponse, 0, len(values))
	for _, value := range values {
		result = append(result, NewPluginInstanceResponse(value))
	}
	return result
}

func NewPluginEventResponses(values []*types.PluginEvent) []*PluginEventResponse {
	result := make([]*PluginEventResponse, 0, len(values))
	for _, value := range values {
		if value == nil {
			continue
		}
		result = append(result, &PluginEventResponse{
			ID: value.ID, InstanceID: value.InstanceID, PluginID: value.PluginID,
			CatalogRevision: value.CatalogRevision, ImageDigest: value.ImageDigest,
			Type: value.Type, Outcome: value.Outcome, ActorUserID: value.ActorUserID,
			Message: value.Message, Details: cloneRaw(value.Details), CreatedAt: value.CreatedAt,
		})
	}
	return result
}

func NewPluginHealthResponse(value *extension.PluginHealth) *PluginHealthResponse {
	if value == nil {
		return nil
	}
	result := &PluginHealthResponse{
		InstanceID: value.InstanceID, State: value.State, Message: value.Message,
		CheckedAt: value.CheckedAt, Metrics: value.Metrics,
	}
	result.Runtime.Running = value.Runtime.Running
	result.Runtime.OOMKilled = value.Runtime.OOMKilled
	result.Runtime.ExitCode = value.Runtime.ExitCode
	result.Runtime.NetworkMode = value.Runtime.NetworkMode
	return result
}

func cloneRaw(value []byte) json.RawMessage {
	result := make([]byte, len(value))
	copy(result, value)
	return result
}
