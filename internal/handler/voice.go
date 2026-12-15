package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"mrta/api-service/internal/middleware"
	"mrta/api-service/internal/models"
	"mrta/api-service/internal/responsex"
	"mrta/api-service/internal/service/voice"
)

type VoiceHandler struct {
	svc *voice.Service
}

func NewVoiceHandler(svc *voice.Service) *VoiceHandler {
	return &VoiceHandler{svc: svc}
}

// GetSummary serves GET /v1/voice/summary?period=&line=&topic=
func (h *VoiceHandler) GetSummary(c *gin.Context) {
	summary, err := h.svc.GetSummary(c.Request.Context(), c.Query("period"), c.Query("line"), c.Query("topic"))
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, summary)
}

// ListTopics serves GET /v1/voice/topics?period=&line=&topic=
func (h *VoiceHandler) ListTopics(c *gin.Context) {
	items, period, line, topic, err := h.svc.ListTopics(c.Request.Context(), c.Query("period"), c.Query("line"), c.Query("topic"))
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"items":  items,
		"total":  len(items),
		"period": period,
		"line":   line,
		"topic":  topic,
	})
}

// PatchTopic serves PATCH /v1/voice/topics/{topicId}
func (h *VoiceHandler) PatchTopic(c *gin.Context) {
	var body models.VoiceTopicPatch
	if err := c.ShouldBindJSON(&body); err != nil {
		responsex.WriteError(c, responsex.Validation("รูปแบบ JSON ไม่ถูกต้อง", "Invalid JSON payload"))
		return
	}
	updated, err := h.svc.PatchTopic(
		c.Request.Context(),
		middleware.MustPrincipal(c),
		c.Param("topicId"),
		body,
		c.ClientIP(),
		responsex.RequestID(c),
	)
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, updated)
}
