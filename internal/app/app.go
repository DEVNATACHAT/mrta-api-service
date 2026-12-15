package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"mrta/api-service/internal/adapters"
	"mrta/api-service/internal/adapters/aiagent"
	"mrta/api-service/internal/adapters/demo"
	"mrta/api-service/internal/adapters/keycloak"
	"mrta/api-service/internal/adapters/ollama"
	"mrta/api-service/internal/adapters/openmetadata"
	"mrta/api-service/internal/adapters/qdrant"
	redisadapter "mrta/api-service/internal/adapters/redis"
	"mrta/api-service/internal/adapters/storage"
	"mrta/api-service/internal/adapters/superset"
	"mrta/api-service/internal/adapters/trino"
	"mrta/api-service/internal/config"
	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/handler"
	"mrta/api-service/internal/middleware"
	"mrta/api-service/internal/repositories"
	"mrta/api-service/internal/responsex"
	"mrta/api-service/internal/service/access"
	"mrta/api-service/internal/service/admin"
	"mrta/api-service/internal/service/ai"
	"mrta/api-service/internal/service/catalog"
	"mrta/api-service/internal/service/dashboard"
	"mrta/api-service/internal/service/notify"
	"mrta/api-service/internal/service/voice"
)

// Dependencies bundles all wired components (also reusable in tests).
type Dependencies struct {
	Config       *config.Config
	Store        repositories.Store
	Limiter      adapters.RateLimiter
	Catalog      adapters.Catalog
	Query        adapters.Query
	BI           adapters.BI
	IdP          adapters.IdP
	LLM          adapters.LLM
	Vector       adapters.Vector
	Storage      adapters.Storage
	AIAgent      *aiagent.Adapter
	HealthChecks map[string]handler.HealthCheckFunc
}

func httpPingHealth(endpoint string) handler.HealthCheckFunc {
	client := &http.Client{Timeout: 3 * time.Second}
	return func(ctx context.Context) string {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return "degraded"
		}
		resp, err := client.Do(req)
		if err != nil {
			return "down"
		}
		_ = resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 400 {
			return "ok"
		}
		return "degraded"
	}
}

// BuildDependencies wires demo or production stores & adapters from Config.
func BuildDependencies(ctx context.Context, cfg *config.Config, log *slog.Logger) (*Dependencies, error) {
	// 1. Operational DB (PostgreSQL 16 via GORM, or MemoryStore fallback in demo/test mode)
	var store repositories.Store
	if cfg.DBURL != "" {
		pg, err := repositories.NewPostgresStore(cfg.DBURL)
		if err != nil {
			if cfg.DataSource == "prod" {
				return nil, fmt.Errorf("connect postgres: %w", err)
			}
			log.Warn("postgres_unavailable_falling_back_to_memory", "error", err.Error())
			store = repositories.NewMemoryStore()
		} else {
			store = pg
		}
	} else {
		store = repositories.NewMemoryStore()
	}

	// 2. Rate limiter / Quota / Idempotency (Redis 7 with in-memory fallback)
	limiter, err := redisadapter.NewLimiter(cfg.RedisURL)
	if err != nil {
		if cfg.DataSource == "prod" {
			return nil, fmt.Errorf("init redis limiter: %w", err)
		}
		log.Warn("redis_init_failed_using_memory", "error", err.Error())
		limiter, _ = redisadapter.NewLimiter("")
	}

	// 3. MinIO Object Storage adapter (minio-go/v7)
	minioAdapter, err := storage.NewAdapter(cfg.MinIOEndpoint, cfg.MinIOAccessKey, cfg.MinIOSecretKey, cfg.MinIOBucket, cfg.MinIOUseSSL)
	if err != nil && cfg.DataSource == "prod" {
		return nil, fmt.Errorf("init minio adapter: %w", err)
	}

	deps := &Dependencies{
		Config:  cfg,
		Store:   store,
		Limiter: limiter,
		Storage: minioAdapter,
	}

	// Build real downstream clients whenever URLs are configured so /health reflects live stack tools.
	realKC := keycloak.NewAdapter(cfg.KeycloakAdminURL, cfg.KeycloakRealm, cfg.KeycloakAdminClientID, cfg.KeycloakAdminClientSec)
	realOM := openmetadata.NewAdapter(cfg.OpenMetadataURL, cfg.OpenMetadataToken)
	realTrino, _ := trino.NewAdapter(cfg.TrinoURL, cfg.TrinoCatalog, cfg.TrinoSchema)
	realSuperset := superset.NewAdapter(cfg.SupersetURL, cfg.SupersetPublicDomain, cfg.SupersetUser, cfg.SupersetPassword)
	realOllama := ollama.NewAdapter(cfg.OllamaBaseURL, cfg.OllamaAPIKey, cfg.OllamaChatModel, cfg.OllamaEmbedURL, cfg.OllamaEmbedModel)
	realQdrant := qdrant.NewAdapter(cfg.VectorDBURL, cfg.VectorCollection)

	// 4. Select active adapters (demo vs prod, with per-tool opt-in for real LLM/Vector)
	if cfg.DataSource == "demo" {
		demoCat, err := demo.NewCatalogAdapter(cfg.DemoDataDir, cfg.DataDictionaryCSV)
		if err != nil {
			return nil, fmt.Errorf("init demo catalog: %w", err)
		}
		demoRAG := demo.NewRAGAdapter(cfg.DemoDataDir, cfg.OllamaChatModel)
		deps.Catalog = demoCat
		deps.Query = demoCat
		deps.BI = demo.NewBIAdapter(cfg.SupersetPublicDomain)
		deps.IdP = demo.NewIdPAdapter()
		deps.Vector = demoRAG
		deps.LLM = demoRAG

		if cfg.AppEnv != "test" {
			if cfg.UseRealVector && cfg.VectorDBURL != "" {
				deps.Vector = realQdrant
			}
			if (cfg.UseRealLLM || cfg.OllamaAPIKey != "") && cfg.OllamaBaseURL != "" {
				deps.LLM = realOllama
			}
		}
	} else {
		deps.Catalog = realOM
		deps.Query = realTrino
		deps.BI = realSuperset
		deps.IdP = realKC
		deps.LLM = realOllama
		deps.Vector = realQdrant
	}

	// 5. Assemble health checks covering the full MRTA tech stack
	checks := map[string]handler.HealthCheckFunc{
		"db":           deps.Store.Health,
		"redis":        deps.Limiter.Health,
		"openmetadata": deps.Catalog.Health,
		"trino":        deps.Query.Health,
		"superset":     deps.BI.Health,
		"ollama":       deps.LLM.Health,
		"qdrant":       deps.Vector.Health,
	}
	if cfg.AppEnv != "test" {
		if cfg.KeycloakAdminURL != "" {
			checks["keycloak"] = realKC.Health
		}
		if cfg.MinIOEndpoint != "" && minioAdapter != nil {
			checks["minio"] = minioAdapter.Health
		}
		if cfg.TrinoURL != "" {
			checks["trino"] = httpPingHealth(strings.TrimRight(strings.Replace(cfg.TrinoURL, "trino@", "", 1), "/") + "/v1/info")
		}
		if cfg.SupersetURL != "" {
			checks["superset"] = realSuperset.Health
		}
		if cfg.VectorDBURL != "" {
			checks["qdrant"] = realQdrant.Health
		}
		if cfg.OllamaEmbedURL != "" {
			checks["ollama"] = httpPingHealth(strings.TrimRight(cfg.OllamaEmbedURL, "/") + "/api/tags")
		} else if cfg.OllamaBaseURL != "" {
			checks["ollama"] = realOllama.Health
		}
		if cfg.AirflowURL != "" {
			checks["airflow"] = httpPingHealth(strings.TrimRight(cfg.AirflowURL, "/") + "/health")
		}
		if cfg.AIAgentURL != "" {
			agentAdapter := aiagent.NewAdapter(cfg.AIAgentURL)
			deps.AIAgent = agentAdapter
			checks["ai_agent"] = agentAdapter.Health
		}
	}
	deps.HealthChecks = checks

	return deps, nil
}

// NewRouter constructs the gin.Engine with the full middleware chain and all 35 OpenAPI endpoints.
func NewRouter(ctx context.Context, deps *Dependencies, log *slog.Logger) (*gin.Engine, error) {
	if deps.Config.AppEnv == "prod" || deps.Config.AppEnv == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	auth, err := middleware.NewAuthenticator(ctx, deps.Config, deps.Store, log)
	if err != nil {
		return nil, err
	}

	metrics := &middleware.Metrics{}

	// Services
	catalogSvc := catalog.NewService(deps.Catalog, deps.Query, deps.Store)
	dashSvc := dashboard.NewService(deps.BI, deps.Store)
	accessSvc := access.NewService(deps.Store, deps.Catalog, deps.Limiter)
	notifySvc := notify.NewService(deps.Store)
	aiSvc := ai.NewService(deps.Store, deps.LLM, deps.Vector, deps.Limiter, deps.AIAgent, deps.Config.LLMExternal, deps.Config.AIDailyQuestionCap)
	adminSvc := admin.NewService(deps.Store, deps.IdP, deps.Catalog)
	voiceSvc := voice.NewService(deps.Store)

	// Handlers
	healthH := handler.NewHealthHandler(deps.Config.AppVersion, deps.HealthChecks, metrics)
	meH := handler.NewMeHandler(adminSvc)
	datasetH := handler.NewDatasetHandler(catalogSvc)
	dashH := handler.NewDashboardHandler(dashSvc)
	accessH := handler.NewAccessHandler(accessSvc)
	notifyH := handler.NewNotificationHandler(notifySvc)
	aiH := handler.NewAIHandler(aiSvc)
	adminH := handler.NewAdminHandler(adminSvc)
	voiceH := handler.NewVoiceHandler(voiceSvc)

	r := gin.New()
	r.HandleMethodNotAllowed = true
	r.Use(
		middleware.RequestID(),
		middleware.Logger(log, metrics),
		middleware.Recover(log),
		middleware.CORS(deps.Config.CORSOrigins),
	)

	// RFC 9457 fallback for unknown routes & methods
	r.NoRoute(func(c *gin.Context) {
		responsex.WriteError(c, responsex.NotFound("ไม่พบเส้นทาง API ที่ร้องขอ", "API endpoint not found"))
	})
	r.NoMethod(func(c *gin.Context) {
		responsex.WriteProblem(c, http.StatusMethodNotAllowed, constants.ProblemValidation, "ไม่รองรับ HTTP method นี้", "Method not allowed")
	})

	// System (no auth)
	r.GET("/health", healthH.GetHealth)
	r.GET("/metrics", healthH.GetMetrics)

	// Authenticated /v1 routes
	v1 := r.Group("/v1")
	v1.Use(
		auth.Middleware(),
		middleware.RateLimit(deps.Limiter, deps.Config.RateLimitPerMinute),
		middleware.MaintenanceMode(deps.Store),
	)

	allRoles := []string{constants.RoleViewer, constants.RoleAnalyst, constants.RoleDataOwner, constants.RoleAdmin}
	reviewRoles := []string{constants.RoleDataOwner, constants.RoleAdmin}

	// Me (1)
	v1.GET("/me", middleware.RequireRoles(deps.Store, allRoles...), meH.GetMe)

	// Datasets (5)
	ds := v1.Group("/datasets", middleware.RequireRoles(deps.Store, allRoles...))
	{
		ds.GET("", datasetH.List)
		ds.GET("/:datasetId", datasetH.Get)
		ds.GET("/:datasetId/lineage", datasetH.Lineage)
		ds.GET("/:datasetId/preview", datasetH.Preview)
		ds.GET("/:datasetId/download", datasetH.Download)
	}

	// Dashboards (3)
	db := v1.Group("/dashboards", middleware.RequireRoles(deps.Store, allRoles...))
	{
		db.GET("", dashH.List)
		db.GET("/:dashboardId", dashH.Get)
		db.POST("/:dashboardId/guest-token", dashH.CreateGuestToken)
	}

	// Access Requests & Grants (7)
	ar := v1.Group("/access-requests", middleware.RequireRoles(deps.Store, allRoles...))
	{
		ar.POST("", middleware.Idempotency(deps.Limiter), accessH.CreateRequest)
		ar.GET("", accessH.ListRequests)
		ar.GET("/:id", accessH.GetRequest)
		ar.POST("/:id/approve", middleware.RequireRoles(deps.Store, reviewRoles...), middleware.Idempotency(deps.Limiter), accessH.ApproveRequest)
		ar.POST("/:id/reject", middleware.RequireRoles(deps.Store, reviewRoles...), accessH.RejectRequest)
	}
	ag := v1.Group("/access-grants", middleware.RequireRoles(deps.Store, allRoles...))
	{
		ag.GET("", accessH.ListMyGrants)
		ag.DELETE("/:id", accessH.RevokeGrant)
	}

	// Notifications (3)
	nt := v1.Group("/notifications", middleware.RequireRoles(deps.Store, allRoles...))
	{
		nt.GET("", notifyH.List)
		nt.POST("/:id/read", notifyH.MarkRead)
		nt.POST("/read-all", notifyH.MarkAllRead)
	}

	// AI Chat & Quota (7)
	aiGrp := v1.Group("/ai", middleware.RequireRoles(deps.Store, allRoles...))
	{
		aiGrp.POST("/sessions", middleware.Idempotency(deps.Limiter), aiH.CreateSession)
		aiGrp.GET("/sessions", aiH.ListSessions)
		aiGrp.GET("/sessions/:sessionId", aiH.GetSession)
		aiGrp.DELETE("/sessions/:sessionId", aiH.DeleteSession)
		aiGrp.GET("/sessions/:sessionId/messages", aiH.ListMessages)
		aiGrp.POST("/sessions/:sessionId/messages", aiH.SendMessage)
		aiGrp.GET("/quota", aiH.GetQuota)
	}

	// Voice Analytics (3 — วิเคราะห์เสียงผู้ใช้บริการ)
	vc := v1.Group("/voice", middleware.RequireRoles(deps.Store, allRoles...))
	{
		vc.GET("/summary", voiceH.GetSummary)
		vc.GET("/topics", voiceH.ListTopics)
		vc.PATCH("/topics/:topicId", middleware.RequireRoles(deps.Store, constants.RoleAnalyst, constants.RoleDataOwner, constants.RoleAdmin), voiceH.PatchTopic)
	}

	// Admin (8)
	adm := v1.Group("/admin", middleware.RequireRoles(deps.Store, constants.RoleAdmin))
	{
		adm.GET("/users", adminH.ListUsers)
		adm.GET("/users/:userId", adminH.GetUser)
		adm.PUT("/users/:userId/roles", adminH.SetUserRoles)
		adm.POST("/users/sync", middleware.Idempotency(deps.Limiter), adminH.SyncUsers)
		adm.GET("/roles", adminH.ListRoles)
		adm.GET("/audit-logs", adminH.ListAuditLogs)
		adm.GET("/settings", adminH.GetSettings)
		adm.PUT("/settings", adminH.UpdateSettings)
	}

	return r, nil
}
