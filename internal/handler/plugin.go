package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/extension"
	"github.com/Tencent/WeKnora/internal/handler/dto"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

const maxPluginManagementBody = 4 << 20

type PluginHandler struct {
	manager *extension.Manager
	config  *config.Config
}

func NewPluginHandler(manager *extension.Manager, cfg *config.Config) *PluginHandler {
	return &PluginHandler{manager: manager, config: cfg}
}

type pluginInstallRequest struct {
	ManifestYAML   string          `json:"manifest_yaml" binding:"required"`
	ConfigSchema   json.RawMessage `json:"config_schema" binding:"required"`
	TenantID       uint64          `json:"tenant_id"`
	InstanceName   string          `json:"instance_name"`
	InstanceConfig json.RawMessage `json:"instance_config"`
}

type pluginUpgradeRequest struct {
	Revision uint64 `json:"revision" binding:"required"`
}

type pluginStopRequest struct {
	Reason string `json:"reason"`
}

type pluginConfigRequest struct {
	Config json.RawMessage `json:"config" binding:"required"`
}

// List godoc
// @Summary List KnoraPlug catalogs and workspace instances
// @Tags KnoraPlug
// @Produce json
// @Param tenant_id query int false "Workspace ID"
// @Success 200 {object} map[string]interface{}
// @Security Bearer
// @Security ApiKeyAuth
// @Router /system/admin/plugins [get]
func (h *PluginHandler) List(c *gin.Context) {
	catalogs, err := h.manager.ListCatalog(c.Request.Context())
	if err != nil {
		writePluginError(c, err)
		return
	}
	var instances []*types.PluginInstance
	if tenantID, ok := pluginTenantID(c, false); ok && tenantID != 0 {
		instances, err = h.manager.ListInstances(c.Request.Context(), tenantID)
		if err != nil {
			writePluginError(c, err)
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"enabled":   h.enabled(),
		"catalogs":  dto.NewPluginCatalogResponses(catalogs),
		"instances": dto.NewPluginInstanceResponses(instances),
	})
}

// Install godoc
// @Summary Install an immutable KnoraPlug catalog revision
// @Tags KnoraPlug
// @Accept json
// @Produce json
// @Param request body pluginInstallRequest true "Manifest, JSON Schema, and optional workspace instance"
// @Success 201 {object} map[string]interface{}
// @Failure 422 {object} map[string]interface{}
// @Security Bearer
// @Security ApiKeyAuth
// @Router /system/admin/plugins/install [post]
func (h *PluginHandler) Install(c *gin.Context) {
	if !h.requireEnabled(c) {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxPluginManagementBody)
	var request pluginInstallRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid plugin installation request", "code": "invalid_request"})
		return
	}
	createInstance := strings.TrimSpace(request.InstanceName) != "" || request.TenantID != 0
	if createInstance && (request.TenantID == 0 || strings.TrimSpace(request.InstanceName) == "") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "tenant_id and instance_name must be supplied together", "code": "invalid_request"})
		return
	}
	actorID, _ := types.UserIDFromContext(c.Request.Context())
	catalog, err := h.manager.InstallCatalog(c.Request.Context(), extension.InstallCatalogRequest{
		ManifestYAML: []byte(request.ManifestYAML), ConfigSchema: request.ConfigSchema, CreatedBy: actorID,
	})
	if err != nil {
		writePluginError(c, err)
		return
	}
	var instance *types.PluginInstance
	if createInstance {
		instance, err = h.manager.CreateInstance(c.Request.Context(), extension.CreateInstanceRequest{
			TenantID: request.TenantID, PluginID: catalog.PluginID, Name: request.InstanceName,
			Config: request.InstanceConfig, ActorID: actorID,
		})
		if err != nil {
			writePluginError(c, err)
			return
		}
	}
	c.JSON(http.StatusCreated, gin.H{
		"catalog": dto.NewPluginCatalogResponse(catalog), "instance": dto.NewPluginInstanceResponse(instance),
	})
}

// Get godoc
// @Summary Get a workspace plugin instance
// @Tags KnoraPlug
// @Produce json
// @Param instance_id path string true "Plugin instance ID"
// @Param tenant_id query int true "Workspace ID"
// @Success 200 {object} dto.PluginInstanceResponse
// @Security Bearer
// @Security ApiKeyAuth
// @Router /system/admin/plugins/{instance_id} [get]
func (h *PluginHandler) Get(c *gin.Context) {
	tenantID, ok := pluginTenantID(c, true)
	if !ok {
		return
	}
	instance, err := h.manager.GetInstance(c.Request.Context(), tenantID, c.Param("instance_id"))
	if err != nil {
		writePluginError(c, err)
		return
	}
	c.JSON(http.StatusOK, dto.NewPluginInstanceResponse(instance))
}

// Start godoc
// @Summary Start and health-check a plugin instance
// @Tags KnoraPlug
// @Produce json
// @Param instance_id path string true "Plugin instance ID"
// @Param tenant_id query int true "Workspace ID"
// @Success 200 {object} dto.PluginInstanceResponse
// @Security Bearer
// @Security ApiKeyAuth
// @Router /system/admin/plugins/{instance_id}/start [post]
func (h *PluginHandler) Start(c *gin.Context) {
	h.mutateInstance(c, func(tenantID uint64, instanceID, actorID string) (*types.PluginInstance, error) {
		return h.manager.Start(c.Request.Context(), tenantID, instanceID, actorID)
	})
}

// Stop godoc
// @Summary Drain and stop a plugin instance
// @Tags KnoraPlug
// @Accept json
// @Produce json
// @Param instance_id path string true "Plugin instance ID"
// @Param tenant_id query int true "Workspace ID"
// @Param request body pluginStopRequest false "Stop reason"
// @Success 200 {object} dto.PluginInstanceResponse
// @Security Bearer
// @Security ApiKeyAuth
// @Router /system/admin/plugins/{instance_id}/stop [post]
func (h *PluginHandler) Stop(c *gin.Context) {
	var request pluginStopRequest
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&request); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid stop request", "code": "invalid_request"})
			return
		}
	}
	h.mutateInstance(c, func(tenantID uint64, instanceID, actorID string) (*types.PluginInstance, error) {
		return h.manager.Stop(c.Request.Context(), tenantID, instanceID, actorID, request.Reason)
	})
}

// UpdateConfig godoc
// @Summary Roll a plugin instance to new non-secret runtime config
// @Tags KnoraPlug
// @Accept json
// @Produce json
// @Param instance_id path string true "Plugin instance ID"
// @Param tenant_id query int true "Workspace ID"
// @Param request body pluginConfigRequest true "Non-secret runtime config"
// @Success 200 {object} dto.PluginInstanceResponse
// @Security Bearer
// @Security ApiKeyAuth
// @Router /system/admin/plugins/{instance_id}/config [put]
func (h *PluginHandler) UpdateConfig(c *gin.Context) {
	var request pluginConfigRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid config request", "code": "invalid_request"})
		return
	}
	h.mutateInstance(c, func(tenantID uint64, instanceID, actorID string) (*types.PluginInstance, error) {
		return h.manager.UpdateConfig(c.Request.Context(), tenantID, instanceID, request.Config, actorID)
	})
}

// Health godoc
// @Summary Inspect plugin RPC and OCI health
// @Tags KnoraPlug
// @Produce json
// @Param instance_id path string true "Plugin instance ID"
// @Param tenant_id query int true "Workspace ID"
// @Success 200 {object} dto.PluginHealthResponse
// @Security Bearer
// @Security ApiKeyAuth
// @Router /system/admin/plugins/{instance_id}/health [get]
func (h *PluginHandler) Health(c *gin.Context) {
	if !h.requireEnabled(c) {
		return
	}
	tenantID, ok := pluginTenantID(c, true)
	if !ok {
		return
	}
	health, err := h.manager.Health(c.Request.Context(), tenantID, c.Param("instance_id"))
	if err != nil {
		if health != nil && errors.Is(err, extension.ErrPluginUnhealthy) {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"error": "plugin runtime is unhealthy", "code": "plugin_unhealthy",
				"health": dto.NewPluginHealthResponse(health),
			})
			return
		}
		writePluginError(c, err)
		return
	}
	c.JSON(http.StatusOK, dto.NewPluginHealthResponse(health))
}

// Upgrade godoc
// @Summary Health-first upgrade to an installed revision
// @Tags KnoraPlug
// @Accept json
// @Produce json
// @Param instance_id path string true "Plugin instance ID"
// @Param tenant_id query int true "Workspace ID"
// @Param request body pluginUpgradeRequest true "Target catalog revision"
// @Success 200 {object} dto.PluginInstanceResponse
// @Security Bearer
// @Security ApiKeyAuth
// @Router /system/admin/plugins/{instance_id}/upgrade [post]
func (h *PluginHandler) Upgrade(c *gin.Context) {
	var request pluginUpgradeRequest
	if err := c.ShouldBindJSON(&request); err != nil || request.Revision == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "revision is required", "code": "invalid_request"})
		return
	}
	h.mutateInstance(c, func(tenantID uint64, instanceID, actorID string) (*types.PluginInstance, error) {
		return h.manager.Upgrade(c.Request.Context(), tenantID, instanceID, request.Revision, actorID)
	})
}

// Rollback godoc
// @Summary Roll back to the previous healthy revision
// @Tags KnoraPlug
// @Produce json
// @Param instance_id path string true "Plugin instance ID"
// @Param tenant_id query int true "Workspace ID"
// @Success 200 {object} dto.PluginInstanceResponse
// @Security Bearer
// @Security ApiKeyAuth
// @Router /system/admin/plugins/{instance_id}/rollback [post]
func (h *PluginHandler) Rollback(c *gin.Context) {
	h.mutateInstance(c, func(tenantID uint64, instanceID, actorID string) (*types.PluginInstance, error) {
		return h.manager.Rollback(c.Request.Context(), tenantID, instanceID, actorID)
	})
}

// Revisions godoc
// @Summary List immutable catalog revisions for a plugin
// @Tags KnoraPlug
// @Produce json
// @Param plugin_id path string true "Plugin ID"
// @Success 200 {array} dto.PluginCatalogResponse
// @Security Bearer
// @Security ApiKeyAuth
// @Router /system/admin/plugins/catalog/{plugin_id}/revisions [get]
func (h *PluginHandler) Revisions(c *gin.Context) {
	values, err := h.manager.ListCatalogRevisions(c.Request.Context(), c.Param("plugin_id"))
	if err != nil {
		writePluginError(c, err)
		return
	}
	c.JSON(http.StatusOK, dto.NewPluginCatalogResponses(values))
}

// Events godoc
// @Summary List append-only plugin instance events
// @Tags KnoraPlug
// @Produce json
// @Param instance_id path string true "Plugin instance ID"
// @Param tenant_id query int true "Workspace ID"
// @Param after_id query int false "Exclusive event cursor"
// @Param limit query int false "Page size"
// @Success 200 {object} map[string]interface{}
// @Security Bearer
// @Security ApiKeyAuth
// @Router /system/admin/plugins/{instance_id}/events [get]
func (h *PluginHandler) Events(c *gin.Context) {
	tenantID, ok := pluginTenantID(c, true)
	if !ok {
		return
	}
	afterID, _ := strconv.ParseUint(c.Query("after_id"), 10, 64)
	limit, _ := strconv.Atoi(c.Query("limit"))
	values, next, err := h.manager.ListEvents(c.Request.Context(), tenantID, &interfaces.PluginEventQuery{
		AfterID: afterID, Limit: limit, InstanceID: c.Param("instance_id"),
	})
	if err != nil {
		writePluginError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"events": dto.NewPluginEventResponses(values), "next_after_id": next})
}

func (h *PluginHandler) mutateInstance(
	c *gin.Context,
	operation func(tenantID uint64, instanceID, actorID string) (*types.PluginInstance, error),
) {
	if !h.requireEnabled(c) {
		return
	}
	tenantID, ok := pluginTenantID(c, true)
	if !ok {
		return
	}
	actorID, _ := types.UserIDFromContext(c.Request.Context())
	instance, err := operation(tenantID, c.Param("instance_id"), actorID)
	if err != nil {
		writePluginError(c, err)
		return
	}
	c.JSON(http.StatusOK, dto.NewPluginInstanceResponse(instance))
}

func (h *PluginHandler) enabled() bool {
	return h != nil && h.config != nil && h.config.Extensions != nil && h.config.Extensions.Enabled
}

func (h *PluginHandler) requireEnabled(c *gin.Context) bool {
	if h.enabled() {
		return true
	}
	c.JSON(http.StatusServiceUnavailable, gin.H{
		"error": "KnoraPlug is disabled by deployment configuration", "code": "plugins_disabled",
	})
	return false
}

func pluginTenantID(c *gin.Context, required bool) (uint64, bool) {
	if raw := strings.TrimSpace(c.Query("tenant_id")); raw != "" {
		value, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || value == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "tenant_id must be a positive integer", "code": "invalid_tenant"})
			return 0, false
		}
		return value, true
	}
	if value, ok := types.TenantIDFromContext(c.Request.Context()); ok && value != 0 {
		return value, true
	}
	if value := c.GetUint64(types.TenantIDContextKey.String()); value != 0 {
		return value, true
	}
	if required {
		c.JSON(http.StatusBadRequest, gin.H{"error": "tenant_id is required", "code": "invalid_tenant"})
		return 0, false
	}
	return 0, false
}

func writePluginError(c *gin.Context, err error) {
	var manifestErr *extension.ManifestValidationError
	switch {
	case errors.As(err, &manifestErr):
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"error": "plugin manifest validation failed", "code": "invalid_manifest", "violations": manifestErr.Violations,
		})
	case errors.Is(err, extension.ErrPluginCatalogNotFound), errors.Is(err, extension.ErrPluginInstanceNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error(), "code": "not_found"})
	case errors.Is(err, extension.ErrPluginConnectorConflict):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "connector_conflict"})
	case errors.Is(err, extension.ErrPluginPreviousRevisionEmpty):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "rollback_unavailable"})
	case errors.Is(err, extension.ErrRuntimeUnavailable), errors.Is(err, extension.ErrPluginRuntimeOwnedByOther),
		errors.Is(err, extension.ErrAllowlistUnavailable), errors.Is(err, extension.ErrPluginUnhealthy):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error(), "code": "runtime_unavailable"})
	case errors.Is(err, extension.ErrPluginSecretInConfig), errors.Is(err, extension.ErrPluginInfoMismatch):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "code": "plugin_validation_failed"})
	default:
		// Runtime/OCI errors may contain host paths, image registry details, or
		// subprocess output. Keep them in protected server logs only.
		logger.Errorf(c.Request.Context(), "KnoraPlug operation failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "plugin operation failed", "code": "plugin_operation_failed",
		})
	}
}
