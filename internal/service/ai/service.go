package ai

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"mrta/api-service/internal/adapters"
	"mrta/api-service/internal/adapters/aiagent"
	redisadapter "mrta/api-service/internal/adapters/redis"
	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
	"mrta/api-service/internal/repositories"
	"mrta/api-service/internal/responsex"
	"mrta/api-service/internal/service/policy"
)

// EmitFunc sends a single SSE event (`meta`, `sources`, `token`, `done`, `error`).
type EmitFunc func(event string, data any) error

type Service struct {
	store            repositories.Store
	llm              adapters.LLM
	vector           adapters.Vector
	limiter          adapters.RateLimiter
	agent            *aiagent.Adapter
	llmExternal      bool
	dailyQuestionCap int
}

func NewService(store repositories.Store, llm adapters.LLM, vector adapters.Vector, limiter adapters.RateLimiter, agent *aiagent.Adapter, llmExternal bool, dailyQuestionCap int) *Service {
	return &Service{
		store:            store,
		llm:              llm,
		vector:           vector,
		limiter:          limiter,
		agent:            agent,
		llmExternal:      llmExternal,
		dailyQuestionCap: dailyQuestionCap,
	}
}

func (s *Service) isAIEnabled(ctx context.Context) (bool, int) {
	settings, err := s.store.GetSettings(ctx)
	if err != nil || settings == nil {
		return true, 50000
	}
	return settings.AIDailyTokenQuota > 0, settings.AIDailyTokenQuota
}

func (s *Service) CreateSession(ctx context.Context, p models.Principal, in models.AiSessionCreate) (*models.AiSession, error) {
	enabled, _ := s.isAIEnabled(ctx)
	if !enabled {
		return nil, responsex.Forbidden("ระบบผู้ช่วย AI ถูกปิดใช้งานชั่วคราวโดยผู้ดูแลระบบ", "AI assistant is disabled by administrator")
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = "แชตใหม่"
	}
	if len([]rune(title)) > 200 {
		return nil, responsex.Validation("ชื่อห้องสนทนายาวเกิน 200 ตัวอักษร", "Session title exceeds 200 characters", models.FieldError{
			Field: "title", Code: "too_long", Message: "title ต้องไม่เกิน 200 ตัวอักษร",
		})
	}
	retentionDays := 90
	if settings, err := s.store.GetSettings(ctx); err == nil && settings != nil && settings.ChatRetentionDays > 0 {
		retentionDays = settings.ChatRetentionDays
	}
	exp := time.Now().UTC().Add(time.Duration(retentionDays) * 24 * time.Hour)
	return s.store.CreateAISession(ctx, p.Sub, title, s.llm.ModelName(), exp)
}

func (s *Service) ListSessions(ctx context.Context, p models.Principal, page, pageSize int) ([]models.AiSession, int, error) {
	return s.store.ListAISessions(ctx, p.Sub, page, pageSize)
}

func (s *Service) GetSession(ctx context.Context, p models.Principal, sessionID string) (*models.AiSession, error) {
	sess, err := s.store.GetAISession(ctx, p.Sub, sessionID)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		// Return 404 for both missing and non-owned sessions per OpenAPI spec.
		return nil, responsex.NotFound("ไม่พบห้องสนทนาที่ระบุ", "AI session not found")
	}
	return sess, nil
}

func (s *Service) DeleteSession(ctx context.Context, p models.Principal, sessionID, ip, reqID string) error {
	deleted, err := s.store.DeleteAISession(ctx, p.Sub, sessionID)
	if err != nil {
		return err
	}
	if !deleted {
		return responsex.NotFound("ไม่พบห้องสนทนาที่ระบุ", "AI session not found")
	}
	id := sessionID
	_ = s.store.CreateAuditLog(ctx, models.AuditLog{
		OccurredAt:   time.Now().UTC(),
		Actor:        models.AuditActor{ID: p.Sub, Username: p.Username},
		Action:       "ai.session_delete",
		ResourceType: "ai_session",
		ResourceID:   &id,
		Result:       "success",
		IP:           ip,
		RequestID:    reqID,
		Details:      map[string]any{"soft_delete": true},
	})
	return nil
}

func (s *Service) ListMessages(ctx context.Context, p models.Principal, sessionID string, page, pageSize int) ([]models.AiMessage, int, error) {
	if _, err := s.GetSession(ctx, p, sessionID); err != nil {
		return nil, 0, err
	}
	return s.store.ListAIMessages(ctx, sessionID, page, pageSize)
}

func (s *Service) GetQuota(ctx context.Context, p models.Principal) (*models.AiQuota, error) {
	_, limit := s.isAIEnabled(ctx)
	used := 0
	if s.limiter != nil {
		if u, err := s.limiter.GetAITokensUsedToday(ctx, p.Sub); err == nil {
			used = u
		}
	}
	rem := limit - used
	if rem < 0 {
		rem = 0
	}
	return &models.AiQuota{
		DailyTokenLimit: limit,
		UsedTokens:      used,
		RemainingTokens: rem,
		ResetsAt:        redisadapter.NextBangkokMidnightUTC(time.Now().UTC()),
	}, nil
}

// ValidateAsk performs pre-stream checks (session ownership, input validation, quota 429) BEFORE SSE headers are committed.
func (s *Service) ValidateAsk(ctx context.Context, p models.Principal, sessionID string, in models.AiMessageCreate) (*models.AiSession, error) {
	enabled, tokenLimit := s.isAIEnabled(ctx)
	if !enabled {
		return nil, responsex.Forbidden("ระบบผู้ช่วย AI ถูกปิดใช้งาน", "AI assistant is disabled")
	}

	content := strings.TrimSpace(in.Content)
	if content == "" || len([]rune(content)) > 4000 {
		return nil, responsex.Validation("คำถามต้องมีความยาว 1–4,000 ตัวอักษร", "Content must be 1–4000 characters", models.FieldError{
			Field: "content", Code: "out_of_range", Message: "กรุณาระบุคำถามความยาว 1–4,000 ตัวอักษร",
		})
	}
	if len(in.DatasetIDs) > 10 {
		return nil, responsex.Validation("เลือกชุดข้อมูลได้สูงสุด 10 ชุด", "At most 10 dataset_ids allowed", models.FieldError{
			Field: "dataset_ids", Code: "too_many", Message: "dataset_ids สูงสุด 10 รายการ",
		})
	}

	sess, err := s.GetSession(ctx, p, sessionID)
	if err != nil {
		return nil, err
	}

	if s.limiter != nil {
		used, _ := s.limiter.GetAITokensUsedToday(ctx, p.Sub)
		if used >= tokenLimit {
			retryAfter := int(time.Until(redisadapter.NextBangkokMidnightUTC(time.Now().UTC())).Seconds())
			if retryAfter < 1 {
				retryAfter = 60
			}
			return nil, responsex.TooManyRequests(
				constants.ProblemAIQuotaExceeded,
				"ใช้ AI ครบโควตาวันนี้แล้ว",
				"Daily AI token quota exceeded",
				fmt.Sprintf("ใช้ไป %d จาก %d token จะรีเซ็ตเวลา 00:00 น.", used, tokenLimit),
				fmt.Sprintf("Used %d of %d daily tokens; resets at 00:00 Asia/Bangkok", used, tokenLimit),
				retryAfter,
			)
		}
		allowed, retryAfter, _ := s.limiter.CheckAndReserveAIQuestion(ctx, p.Sub, s.dailyQuestionCap)
		if !allowed {
			return nil, responsex.TooManyRequests(
				constants.ProblemAIQuotaExceeded,
				"ส่งคำถาม AI ครบโควตาวันนี้แล้ว",
				"Daily AI question limit exceeded",
				fmt.Sprintf("ส่งคำถามครบ %d ครั้งต่อวันแล้ว จะรีเซ็ตเวลา 00:00 น.", s.dailyQuestionCap),
				fmt.Sprintf("Reached %d daily AI questions; resets at 00:00 Asia/Bangkok", s.dailyQuestionCap),
				retryAfter,
			)
		}
	}

	return sess, nil
}

// StreamAsk runs permission-aware RAG and emits SSE events: meta -> sources -> token* -> done (or error).
func (s *Service) StreamAsk(ctx context.Context, p models.Principal, sess *models.AiSession, in models.AiMessageCreate, emit EmitFunc, ip, reqID string) error {
	start := time.Now()
	question := strings.TrimSpace(in.Content)

	// Persist user message & auto-title new sessions from first question.
	_, _ = s.store.CreateAIMessage(ctx, sess.ID, models.AiMessage{
		ID:        uuid.NewString(),
		Role:      "user",
		Content:   question,
		Status:    "completed",
		CreatedAt: time.Now().UTC(),
	})
	if sess.MessageCount == 0 && (sess.Title == "" || sess.Title == "แชตใหม่") {
		title := question
		if runes := []rune(title); len(runes) > 60 {
			title = string(runes[:60]) + "…"
		}
		_ = s.store.UpdateAISessionTitle(ctx, sess.ID, title)
	}

	// If MRTA-AI-Backend (SQL tool-calling agent + mrta_demo.sqlite + docs) is ready with an LLM, delegate to it.
	if s.agent != nil && s.agent.ReadyForLLM(ctx) {
		msgID := uuid.NewString()
		agentRes, agentErr := s.agent.StreamAsk(ctx, p, question, emit, msgID)
		if agentErr == nil && agentRes != nil && strings.TrimSpace(agentRes.Content) != "" {
			latency := int(time.Since(start).Milliseconds())
			usedDS := make([]string, 0, len(agentRes.Sources))
			for _, src := range agentRes.Sources {
				usedDS = append(usedDS, src.DatasetID)
			}
			s.persistAssistant(ctx, sess.ID, msgID, agentRes.Model, agentRes.Content, "completed", agentRes.Sources, agentRes.Usage, latency)
			s.recordAuditAndQuota(ctx, p, sess.ID, question, usedDS, agentRes.Usage, "completed", ip, reqID)
			return emit("done", models.SseDone{Usage: agentRes.Usage, LatencyMs: latency})
		}
		if errors.Is(agentErr, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			content := ""
			var srcs []models.Source
			var usage models.AiUsageStats
			model := s.llm.ModelName()
			if agentRes != nil {
				content, srcs, usage = agentRes.Content, agentRes.Sources, agentRes.Usage
				if agentRes.Model != "" {
					model = agentRes.Model
				}
			}
			latency := int(time.Since(start).Milliseconds())
			s.persistAssistant(context.Background(), sess.ID, msgID, model, content, "cancelled", srcs, usage, latency)
			s.recordAuditAndQuota(context.Background(), p, sess.ID, question, nil, usage, "cancelled", ip, reqID)
			return context.Canceled
		}
		// If ai-agent failed before streaming (e.g. Ollama model not pulled yet), fall back cleanly to built-in grounded RAG.
	}

	// Build permission-aware vector filter (C4 & C5: NEVER include secret!).
	grants, _ := s.store.ListActiveGrantsForUser(ctx, p.Sub)
	grantedSet := map[string]bool{}
	var grantedIDs []string
	for _, g := range grants {
		if !grantedSet[g.DatasetID] {
			grantedSet[g.DatasetID] = true
			grantedIDs = append(grantedIDs, g.DatasetID)
		}
	}

	allowedClasses := []string{constants.ClassPublic, constants.ClassInternal}
	if p.HasRole(constants.RoleAdmin) {
		allowedClasses = append(allowedClasses, constants.ClassConfidential)
	}

	vec, err := s.llm.Embed(ctx, question)
	if err != nil {
		if s.limiter != nil {
			s.limiter.RefundAIQuestion(ctx, p.Sub)
		}
		return responsex.DependencyUnavailable("บริการ embedding ไม่พร้อมใช้งานชั่วคราว", "Embedding service unavailable")
	}

	rawHits, err := s.vector.Search(ctx, question, vec, adapters.VectorFilter{
		AllowedClassifications: allowedClasses,
		GrantedDatasetIDs:      grantedIDs,
		FilterDatasetIDs:       in.DatasetIDs,
		OnlySynthetic:          s.llmExternal,
		Principal:              p,
	}, 8)
	if err != nil {
		if s.limiter != nil {
			s.limiter.RefundAIQuestion(ctx, p.Sub)
		}
		return responsex.DependencyUnavailable("บริการค้นหา Vector DB ไม่พร้อมใช้งานชั่วคราว", "Vector search service unavailable")
	}

	// Double-layer C5 & AuthZ enforcement on every retrieved chunk.
	gl := policy.GrantLookupFunc(func(_, datasetID string, _ policy.Action) bool {
		return grantedSet[datasetID]
	})
	var safeHits []adapters.VectorHit
	for _, h := range rawHits {
		if h.Classification == constants.ClassSecret {
			continue // C5 hard block
		}
		dm := policy.DatasetMeta{ID: h.DatasetID, Classification: h.Classification, OwnerOrg: h.OwnerOrg}
		if !policy.Allow(p, dm, policy.ActionAIContext, gl) {
			continue
		}
		safeHits = append(safeHits, h)
	}

	msgID := uuid.NewString()
	modelName := s.llm.ModelName()

	if err := emit("meta", models.SseMeta{MessageID: msgID, Model: modelName}); err != nil {
		return err
	}

	sources := make([]models.Source, 0, len(safeHits))
	usedDatasets := make([]string, 0, len(safeHits))
	seenDS := map[string]bool{}
	for _, h := range safeHits {
		sources = append(sources, models.Source{
			DatasetID:      h.DatasetID,
			Title:          h.Title,
			Classification: h.Classification,
			Snippet:        h.Snippet,
			DocID:          h.DocID,
		})
		if !seenDS[h.DatasetID] {
			seenDS[h.DatasetID] = true
			usedDatasets = append(usedDatasets, h.DatasetID)
		}
	}
	if len(sources) > 0 {
		if err := emit("sources", sources); err != nil {
			return err
		}
	}

	// If no authorized context found -> do NOT call LLM to prevent hallucination (design §10).
	if len(safeHits) == 0 {
		noDataMsg := "ไม่พบข้อมูลในชุดข้อมูลที่คุณมีสิทธิ์"
		_ = emit("token", models.SseToken{Text: noDataMsg})
		latency := int(time.Since(start).Milliseconds())
		usage := models.AiUsageStats{PromptTokens: 20, CompletionTokens: 12}
		s.persistAssistant(ctx, sess.ID, msgID, modelName, noDataMsg, "completed", sources, usage, latency)
		s.recordAuditAndQuota(ctx, p, sess.ID, question, usedDatasets, usage, "completed", ip, reqID)
		return emit("done", models.SseDone{Usage: usage, LatencyMs: latency})
	}

	// Load last 6 messages for conversational context.
	hist, _, _ := s.store.ListAIMessages(ctx, sess.ID, 1, 50)
	if len(hist) > 6 {
		hist = hist[len(hist)-6:]
	}
	chatMsgs := []adapters.ChatMessage{
		{Role: "system", Content: BuildSystemPrompt(time.Now(), safeHits, 6000)},
	}
	for _, m := range hist {
		chatMsgs = append(chatMsgs, adapters.ChatMessage{Role: m.Role, Content: m.Content})
	}

	var answerBuf strings.Builder
	usage, streamErr := s.llm.ChatStream(ctx, adapters.ChatRequest{
		Model:    modelName,
		Messages: chatMsgs,
		Sources:  safeHits,
	}, func(tok string) error {
		answerBuf.WriteString(tok)
		return emit("token", models.SseToken{Text: tok})
	})

	latency := int(time.Since(start).Milliseconds())
	if errors.Is(streamErr, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		// Persist partial message with status=cancelled and count consumed tokens (OpenAPI SSE contract).
		bgCtx := context.Background()
		s.persistAssistant(bgCtx, sess.ID, msgID, modelName, answerBuf.String(), "cancelled", sources, usage, latency)
		s.recordAuditAndQuota(bgCtx, p, sess.ID, question, usedDatasets, usage, "cancelled", ip, reqID)
		return context.Canceled
	}
	if streamErr != nil {
		s.persistAssistant(context.Background(), sess.ID, msgID, modelName, answerBuf.String(), "error", sources, usage, latency)
		s.recordAuditAndQuota(context.Background(), p, sess.ID, question, usedDatasets, usage, "error", ip, reqID)
		return responsex.DependencyUnavailable("การสร้างคำตอบจากโมเดล AI ขัดข้อง", "LLM streaming failed")
	}

	s.persistAssistant(ctx, sess.ID, msgID, modelName, answerBuf.String(), "completed", sources, usage, latency)
	s.recordAuditAndQuota(ctx, p, sess.ID, question, usedDatasets, usage, "completed", ip, reqID)
	return emit("done", models.SseDone{Usage: usage, LatencyMs: latency})
}

func (s *Service) persistAssistant(ctx context.Context, sessionID, msgID, modelName, content, status string, sources []models.Source, usage models.AiUsageStats, latencyMs int) {
	m := modelName
	lat := latencyMs
	u := usage
	_, _ = s.store.CreateAIMessage(ctx, sessionID, models.AiMessage{
		ID:        msgID,
		Role:      "assistant",
		Content:   content,
		Status:    status,
		Model:     &m,
		Sources:   sources,
		Usage:     &u,
		LatencyMs: &lat,
		CreatedAt: time.Now().UTC(),
	})
}

func (s *Service) recordAuditAndQuota(ctx context.Context, p models.Principal, sessionID, question string, datasets []string, usage models.AiUsageStats, status, ip, reqID string) {
	totalTokens := usage.PromptTokens + usage.CompletionTokens
	if s.limiter != nil && totalTokens > 0 {
		_ = s.limiter.AddAITokensUsedToday(ctx, p.Sub, totalTokens)
	}
	_ = s.store.RecordAIUsage(ctx, p.Sub, time.Now().UTC(), usage.PromptTokens, usage.CompletionTokens)

	res := "success"
	if status == "error" {
		res = "error"
	}
	id := sessionID
	_ = s.store.CreateAuditLog(ctx, models.AuditLog{
		OccurredAt:   time.Now().UTC(),
		Actor:        models.AuditActor{ID: p.Sub, Username: p.Username},
		Action:       "ai.query",
		ResourceType: "ai_session",
		ResourceID:   &id,
		Result:       res,
		IP:           ip,
		RequestID:    reqID,
		Details: map[string]any{
			"question_len":  len([]rune(question)),
			"datasets_used": datasets,
			"status":        status,
			"tokens":        totalTokens,
			"prompt_ver":    PromptVersion,
		},
	})
}
