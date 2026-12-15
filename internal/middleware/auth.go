package middleware

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	"mrta/api-service/internal/config"
	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
	"mrta/api-service/internal/repositories"
	"mrta/api-service/internal/responsex"
)

var demoPersonas = map[string]models.Principal{
	constants.RoleAdmin: {
		Sub:         repositories.DemoAdminID,
		Username:    "admin1",
		DisplayName: "ศิริพร แสงทอง",
		Email:       "siriporn.s@mrta.go.th",
		Department:  "ฝทส.",
		OrgCode:     "ฝทส.",
		Roles:       []string{constants.RoleAdmin, constants.RoleDataOwner, constants.RoleAnalyst},
	},
	constants.RoleDataOwner: {
		Sub:         repositories.DemoOwnerID,
		Username:    "owner1",
		DisplayName: "ประเสริฐ อินทร์แก้ว",
		Email:       "prasert.i@mrta.go.th",
		Department:  "ฝปก.",
		OrgCode:     "ฝปก.",
		Roles:       []string{constants.RoleDataOwner, constants.RoleAnalyst},
	},
	"hr_owner": {
		Sub:         repositories.DemoHROwnerID,
		Username:    "malee.t",
		DisplayName: "มาลี ทองดี",
		Email:       "malee.t@mrta.go.th",
		Department:  "ฝทบ.",
		OrgCode:     "ฝทบ.",
		Roles:       []string{constants.RoleDataOwner},
	},
	constants.RoleAnalyst: {
		Sub:         repositories.DemoAnalystID,
		Username:    "analyst1",
		DisplayName: "นที สมใจ",
		Email:       "natee.s@mrta.go.th",
		Department:  "ฝทส.",
		OrgCode:     "ฝทส.",
		Roles:       []string{constants.RoleAnalyst},
	},
	constants.RoleViewer: {
		Sub:         repositories.DemoViewerID,
		Username:    "viewer1",
		DisplayName: "ธนกร วงศ์ใหญ่",
		Email:       "thanakorn.w@mrta.go.th",
		Department:  "ฝรด.",
		OrgCode:     "ฝรด.",
		Roles:       []string{constants.RoleViewer},
	},
}

// Authenticator verifies Keycloak RS256 JWTs via JWKS (and supports dev personas when AUTH_MODE=dev).
type Authenticator struct {
	cfg   *config.Config
	store repositories.Store
	kf    keyfunc.Keyfunc
	log   *slog.Logger
}

func NewAuthenticator(ctx context.Context, cfg *config.Config, store repositories.Store, log *slog.Logger) (*Authenticator, error) {
	a := &Authenticator{cfg: cfg, store: store, log: log}
	if cfg.KeycloakIssuer != "" {
		jwksURL := strings.TrimRight(cfg.KeycloakIssuer, "/") + "/protocol/openid-connect/certs"
		kf, err := keyfunc.NewDefaultCtx(ctx, []string{jwksURL})
		if err != nil {
			if cfg.AuthMode == "keycloak" {
				return nil, fmt.Errorf("init keycloak jwks (%s): %w", jwksURL, err)
			}
			log.Warn("jwks_init_skipped_in_dev_mode", "url", jwksURL, "error", err.Error())
		} else {
			a.kf = kf
		}
	}
	return a, nil
}

func (a *Authenticator) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
		demoRoleHeader := strings.ToLower(strings.TrimSpace(c.GetHeader(constants.HeaderDemoRole)))

		// Dev/Demo mode: accept `Bearer demo:<role>` or `X-Demo-Role: <role>`
		if a.cfg.AuthMode == "dev" {
			if strings.HasPrefix(strings.ToLower(authHeader), "bearer demo:") {
				roleKey := strings.ToLower(strings.TrimSpace(authHeader[len("bearer demo:"):]))
				if p, ok := demoPersonas[roleKey]; ok {
					a.attachPrincipal(c, p)
					c.Next()
					return
				}
			}
			if demoRoleHeader != "" {
				if p, ok := demoPersonas[demoRoleHeader]; ok {
					a.attachPrincipal(c, p)
					c.Next()
					return
				}
			}
		}

		if !strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
			responsex.WriteError(c, responsex.Unauthorized("ไม่พบ access token กรุณาเข้าสู่ระบบ", "Missing Bearer access token"))
			return
		}
		tokenStr := strings.TrimSpace(authHeader[len("bearer "):])
		if tokenStr == "" || a.kf == nil {
			responsex.WriteError(c, responsex.Unauthorized("token ไม่ถูกต้องหรือหมดอายุ กรุณาเข้าสู่ระบบใหม่", "Invalid or expired access token"))
			return
		}

		claims := jwt.MapClaims{}
		parserOpts := []jwt.ParserOption{
			jwt.WithValidMethods([]string{"RS256"}),
			jwt.WithLeeway(30 * time.Second),
			jwt.WithExpirationRequired(),
		}
		if a.cfg.KeycloakIssuer != "" {
			parserOpts = append(parserOpts, jwt.WithIssuer(a.cfg.KeycloakIssuer))
		}
		if a.cfg.KeycloakAudience != "" {
			parserOpts = append(parserOpts, jwt.WithAudience(a.cfg.KeycloakAudience))
		}

		tok, err := jwt.ParseWithClaims(tokenStr, claims, a.kf.Keyfunc, parserOpts...)
		if err != nil || !tok.Valid {
			responsex.WriteError(c, responsex.Unauthorized("token ไม่ถูกต้องหรือหมดอายุ กรุณาเข้าสู่ระบบใหม่", "Invalid or expired JWT token"))
			return
		}

		p := principalFromClaims(claims)
		if p.Sub == "" {
			responsex.WriteError(c, responsex.Unauthorized("ไม่พบข้อมูลผู้ใช้ (sub) ใน token", "Missing subject claim in token"))
			return
		}
		a.attachPrincipal(c, p)
		c.Next()
	}
}

func (a *Authenticator) attachPrincipal(c *gin.Context, p models.Principal) {
	c.Set(constants.CtxPrincipal, p)
	if a.store != nil {
		now := time.Now().UTC()
		var dept *string
		if p.Department != "" {
			d := p.Department
			dept = &d
		}
		_ = a.store.UpsertUser(c.Request.Context(), models.AdminUser{
			ID:          p.Sub,
			Username:    p.Username,
			DisplayName: p.DisplayName,
			Email:       p.Email,
			Department:  dept,
			Roles:       p.Roles,
			Status:      "active",
			LastLoginAt: &now,
		}, p.OrgCode)
	}
}

func principalFromClaims(claims jwt.MapClaims) models.Principal {
	str := func(k string) string {
		if v, ok := claims[k].(string); ok {
			return v
		}
		return ""
	}
	sub := str("sub")
	username := str("preferred_username")
	if username == "" {
		username = sub
	}
	displayName := str("name")
	if displayName == "" {
		displayName = username
	}
	dept := str("department")
	orgCode := str("org_code")
	if orgCode == "" {
		orgCode = dept
	}

	var roles []string
	if ra, ok := claims["realm_access"].(map[string]any); ok {
		if rawRoles, ok := ra["roles"].([]any); ok {
			for _, r := range rawRoles {
				if rs, ok := r.(string); ok && constants.ValidRole(rs) {
					roles = append(roles, rs)
				}
			}
		}
	}
	if len(roles) == 0 {
		roles = []string{constants.RoleViewer}
	}

	return models.Principal{
		Sub:         sub,
		Username:    username,
		DisplayName: displayName,
		Email:       str("email"),
		Department:  dept,
		OrgCode:     orgCode,
		Roles:       roles,
	}
}

// MustPrincipal extracts the authenticated Principal from gin.Context.
func MustPrincipal(c *gin.Context) models.Principal {
	v, _ := c.Get(constants.CtxPrincipal)
	p, _ := v.(models.Principal)
	return p
}
