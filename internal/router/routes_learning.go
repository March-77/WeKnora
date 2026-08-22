package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

// RegisterLearningRoutes wires the caller-owned Learning Graph under a
// KB-scoped, permission-checked path. Viewer access is sufficient because all
// mutations affect only the caller's profile, never shared Wiki content.
func RegisterLearningRoutes(
	r *gin.RouterGroup, learningHandler *handler.LearningHandler, g *rbacGuards,
) {
	if learningHandler == nil {
		return
	}
	learningGroup := g.apiKeyGroup(
		r.Group("/knowledgebase/:kb_id/learning"),
		apiKeyRetrieve(apiKeyFullAccess()),
	)
	{
		learningGroup.GET("/profile", g.Viewer(), g.KBAccessRead("kb_id"), learningHandler.GetProfile)
		learningGroup.DELETE("/profile", g.Viewer(), g.KBAccessRead("kb_id"), learningHandler.Clear)
		learningGroup.GET("/evidence", g.Viewer(), g.KBAccessRead("kb_id"), learningHandler.ListEvidence)
		learningGroup.POST("/evidence", g.Viewer(), g.KBAccessRead("kb_id"), learningHandler.RecordEvidence)
		learningGroup.DELETE("/evidence/:id", g.Viewer(), g.KBAccessRead("kb_id"), learningHandler.DeleteEvidence)
		learningGroup.POST("/sync", g.Viewer(), g.KBAccessRead("kb_id"), learningHandler.Sync)
		learningGroup.POST("/recompute", g.Viewer(), g.KBAccessRead("kb_id"), learningHandler.Recompute)
		learningGroup.GET("/recommendations", g.Viewer(), g.KBAccessRead("kb_id"), learningHandler.Recommendations)
		learningGroup.POST("/recommendations/:id/feedback", g.Viewer(), g.KBAccessRead("kb_id"), learningHandler.Feedback)
		learningGroup.POST("/sessions", g.Viewer(), g.KBAccessRead("kb_id"), learningHandler.StartSession)
		learningGroup.POST("/sessions/:id/complete", g.Viewer(), g.KBAccessRead("kb_id"), learningHandler.CompleteSession)
		learningGroup.GET("/export", g.Viewer(), g.KBAccessRead("kb_id"), learningHandler.Export)
	}
}
