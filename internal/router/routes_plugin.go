package router

import (
	"net/http"

	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// RegisterPluginRoutes mounts KnoraPlug's trusted platform control plane. OCI
// installation executes third-party code, so every route is SystemAdmin-only;
// platform API keys additionally need a narrow read/manage capability.
func RegisterPluginRoutes(r *gin.RouterGroup, h *handler.PluginHandler, g *rbacGuards) {
	plugins := r.Group("/system/admin/plugins", g.SystemAdmin())
	read := apiKeyPlatform(types.APIKeyCapabilitySystemPluginsRead, types.APIKeyCapabilitySystemPluginsManage)
	manage := apiKeyPlatform(types.APIKeyCapabilitySystemPluginsManage)

	g.apiKeyRoute(plugins, http.MethodGet, "", read, h.List)
	g.apiKeyRoute(plugins, http.MethodPost, "/install", manage, h.Install)
	g.apiKeyRoute(plugins, http.MethodGet, "/catalog/:plugin_id/revisions", read, h.Revisions)
	g.apiKeyRoute(plugins, http.MethodGet, "/:instance_id", read, h.Get)
	g.apiKeyRoute(plugins, http.MethodPut, "/:instance_id/config", manage, h.UpdateConfig)
	g.apiKeyRoute(plugins, http.MethodPost, "/:instance_id/start", manage, h.Start)
	g.apiKeyRoute(plugins, http.MethodPost, "/:instance_id/stop", manage, h.Stop)
	g.apiKeyRoute(plugins, http.MethodGet, "/:instance_id/health", read, h.Health)
	g.apiKeyRoute(plugins, http.MethodPost, "/:instance_id/upgrade", manage, h.Upgrade)
	g.apiKeyRoute(plugins, http.MethodPost, "/:instance_id/rollback", manage, h.Rollback)
	g.apiKeyRoute(plugins, http.MethodGet, "/:instance_id/events", read, h.Events)
}
