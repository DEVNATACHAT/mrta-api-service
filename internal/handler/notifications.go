package handler

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"mrta/api-service/internal/middleware"
	"mrta/api-service/internal/models"
	"mrta/api-service/internal/responsex"
	"mrta/api-service/internal/service/notify"
)

type NotificationHandler struct {
	svc *notify.Service
}

func NewNotificationHandler(svc *notify.Service) *NotificationHandler {
	return &NotificationHandler{svc: svc}
}

func (h *NotificationHandler) List(c *gin.Context) {
	page, pageSize, pageErr := responsex.ParsePage(c)
	if pageErr != nil {
		responsex.WriteError(c, pageErr)
		return
	}
	var unread *bool
	if raw := c.Query("unread"); raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			responsex.WriteError(c, responsex.Validation("unread ต้องเป็น true หรือ false", "unread must be boolean", models.FieldError{
				Field: "unread", Code: "invalid_boolean", Message: "unread ต้องเป็น true หรือ false",
			}))
			return
		}
		unread = &b
	}

	items, total, unreadCount, err := h.svc.List(c.Request.Context(), middleware.MustPrincipal(c), responsex.Lang(c), unread, page, pageSize)
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"items":        items,
		"unread_count": unreadCount,
		"total":        total,
		"page":         page,
		"page_size":    pageSize,
	})
}

func (h *NotificationHandler) MarkRead(c *gin.Context) {
	if err := h.svc.MarkRead(c.Request.Context(), middleware.MustPrincipal(c), c.Param("id")); err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *NotificationHandler) MarkAllRead(c *gin.Context) {
	updated, err := h.svc.MarkAllRead(c.Request.Context(), middleware.MustPrincipal(c))
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"updated": updated})
}
