package middleware

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
	"mrta/api-service/internal/repositories"
	"mrta/api-service/internal/responsex"
)

// RequireRoles enforces route-level RBAC and records denied attempts to audit_logs.
func RequireRoles(store repositories.Store, allowedRoles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := MustPrincipal(c)
		if p.HasAnyRole(allowedRoles...) {
			c.Next()
			return
		}
		if store != nil {
			path := c.Request.URL.Path
			_ = store.CreateAuditLog(c.Request.Context(), models.AuditLog{
				OccurredAt:   time.Now().UTC(),
				Actor:        models.AuditActor{ID: p.Sub, Username: p.Username},
				Action:       "rbac.denied",
				ResourceType: "route",
				ResourceID:   &path,
				Result:       "denied",
				IP:           c.ClientIP(),
				RequestID:    responsex.RequestID(c),
				Details: map[string]any{
					"method":         c.Request.Method,
					"required_roles": allowedRoles,
					"user_roles":     p.Roles,
				},
			})
		}
		responsex.WriteError(c, responsex.Forbidden(
			"บทบาทของคุณไม่มีสิทธิ์ใช้งานส่วนนี้",
			"Your role does not have permission for this endpoint",
		))
	}
}

// MaintenanceMode returns 503 on non-admin endpoints when system setting maintenanceMode == true.
func MaintenanceMode(store repositories.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		if store == nil || strings.HasPrefix(c.Request.URL.Path, "/v1/admin") {
			c.Next()
			return
		}
		settings, err := store.GetSettings(c.Request.Context())
		if err == nil && settings != nil && settings.MaintenanceMode {
			p := MustPrincipal(c)
			if !p.HasRole(constants.RoleAdmin) {
				title := "ระบบอยู่ระหว่างปิดปรับปรุง"
				detail := "ระบบปิดปรับปรุงชั่วคราว กรุณากลับมาใช้งานใหม่ภายหลัง"
				if responsex.Lang(c) == "en" {
					title = "System Under Maintenance"
					detail = "The portal is currently in maintenance mode."
				}
				responsex.WriteProblem(c, http.StatusServiceUnavailable, constants.ProblemMaintenance, title, detail)
				return
			}
		}
		c.Next()
	}
}
