package router

import (
	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/handler"
)

// RegisterSandboxStudioPublicRoutes installs the ticket-authenticated
// WebSocket upgrade before the global Authorization middleware. The opaque
// ticket is short-lived, one-use, origin-bound, and contains no bearer token.
func RegisterSandboxStudioPublicRoutes(r *gin.Engine, h *handler.SandboxStudioHandler) {
	if r == nil || h == nil {
		return
	}
	r.GET("/api/v1/sandbox-studio/ws", h.WebSocket)
}

// RegisterSandboxStudioRoutes exposes session-owned Studio REST operations.
// Chat-capable API keys may use them, but every handler still performs strict
// GetOwnedSession authorization before resolving a sandbox.
func RegisterSandboxStudioRoutes(
	r *gin.RouterGroup, h *handler.SandboxStudioHandler, g *rbacGuards,
) {
	if r == nil || h == nil || g == nil {
		return
	}
	studio := g.apiKeyGroup(
		r.Group("/sandbox-studio/sessions/:id", g.Viewer()),
		apiKeyChat(apiKeyFullAccess()),
	)
	studio.GET("/capabilities", h.Capabilities)
	studio.POST("/tickets", h.IssueTicket)
	studio.GET("/files", h.ListFiles)
	studio.GET("/files/content", h.FileContent)
	studio.POST("/files/upload", h.UploadFile)
	studio.PATCH("/files", h.MoveFile)
	studio.DELETE("/files", h.DeleteFile)
	studio.POST("/directories", h.CreateDirectory)
	studio.GET("/artifacts", h.ListArtifacts)
	studio.GET("/audit", h.ListAudit)
}
