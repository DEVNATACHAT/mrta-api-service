package handler

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"mrta/api-service/internal/middleware"
	"mrta/api-service/internal/models"
	"mrta/api-service/internal/repositories"
	"mrta/api-service/internal/responsex"
	"mrta/api-service/internal/service/admin"
)

type AdminHandler struct {
	svc *admin.Service
}

func NewAdminHandler(svc *admin.Service) *AdminHandler {
	return &AdminHandler{svc: svc}
}

func (h *AdminHandler) ListUsers(c *gin.Context) {
	page, pageSize, pageErr := responsex.ParsePage(c)
	if pageErr != nil {
		responsex.WriteError(c, pageErr)
		return
	}
	items, total, err := h.svc.ListUsers(c.Request.Context(), repositories.UserFilter{
		Q:          c.Query("q"),
		Role:       c.Query("role"),
		Department: c.Query("department"),
		Status:     c.Query("status"),
		Page:       page,
		PageSize:   pageSize,
	})
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"items":     items,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

func (h *AdminHandler) GetUser(c *gin.Context) {
	u, err := h.svc.GetUser(c.Request.Context(), c.Param("userId"))
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, u)
}

func (h *AdminHandler) SetUserRoles(c *gin.Context) {
	var body models.SetUserRolesRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		responsex.WriteError(c, responsex.Validation("รูปแบบ JSON ไม่ถูกต้อง", "Invalid JSON payload"))
		return
	}
	updated, err := h.svc.SetUserRoles(c.Request.Context(), middleware.MustPrincipal(c), c.Param("userId"), body, c.ClientIP(), responsex.RequestID(c))
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, updated)
}

func (h *AdminHandler) SyncUsers(c *gin.Context) {
	res, err := h.svc.SyncUsers(c.Request.Context(), middleware.MustPrincipal(c), c.ClientIP(), responsex.RequestID(c))
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *AdminHandler) ListRoles(c *gin.Context) {
	roles, err := h.svc.ListRoles(c.Request.Context(), responsex.Lang(c))
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": roles})
}

func (h *AdminHandler) ListAuditLogs(c *gin.Context) {
	page, pageSize, pageErr := responsex.ParsePage(c)
	if pageErr != nil {
		responsex.WriteError(c, pageErr)
		return
	}

	var fromPtr, toPtr *time.Time
	if raw := c.Query("from"); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			responsex.WriteError(c, responsex.Validation("รูปแบบวันที่ from ไม่ถูกต้อง (ใช้ ISO 8601)", "Invalid from date-time", models.FieldError{
				Field: "from", Code: "invalid_datetime", Message: "from ต้องเป็น ISO 8601 (RFC3339)",
			}))
			return
		}
		fromPtr = &t
	}
	if raw := c.Query("to"); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			responsex.WriteError(c, responsex.Validation("รูปแบบวันที่ to ไม่ถูกต้อง (ใช้ ISO 8601)", "Invalid to date-time", models.FieldError{
				Field: "to", Code: "invalid_datetime", Message: "to ต้องเป็น ISO 8601 (RFC3339)",
			}))
			return
		}
		toPtr = &t
	}

	filter := repositories.AuditFilter{
		Actor:        c.Query("actor"),
		Action:       c.Query("action"),
		ResourceType: c.Query("resource_type"),
		From:         fromPtr,
		To:           toPtr,
		Page:         page,
		PageSize:     pageSize,
	}

	// OpenAPI contract: `Accept: text/csv` streams UTF-8 with BOM CSV (ignores pagination) + logs audit.export.
	if strings.Contains(strings.ToLower(c.GetHeader("Accept")), "text/csv") {
		if err := h.svc.ValidateAuditFilter(filter); err != nil {
			responsex.WriteError(c, err)
			return
		}
		filename := fmt.Sprintf("mrta_audit_logs_%s.csv", time.Now().UTC().Format("20060102"))
		c.Header("Content-Type", "text/csv; charset=utf-8")
		c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		c.Status(http.StatusOK)
		_ = h.svc.ExportAuditCSV(c.Request.Context(), middleware.MustPrincipal(c), filter, c.Writer, c.ClientIP(), responsex.RequestID(c))
		return
	}

	items, total, err := h.svc.ListAuditLogs(c.Request.Context(), filter)
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"items":     items,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

func (h *AdminHandler) GetSettings(c *gin.Context) {
	s, err := h.svc.GetSettings(c.Request.Context())
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, s)
}

func (h *AdminHandler) UpdateSettings(c *gin.Context) {
	var body models.SettingsUpdate
	if err := c.ShouldBindJSON(&body); err != nil {
		responsex.WriteError(c, responsex.Validation("รูปแบบ JSON ไม่ถูกต้อง", "Invalid JSON payload"))
		return
	}
	updated, err := h.svc.UpdateSettings(c.Request.Context(), middleware.MustPrincipal(c), body, c.ClientIP(), responsex.RequestID(c))
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, updated)
}
