package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"mrta/api-service/internal/middleware"
	"mrta/api-service/internal/models"
	"mrta/api-service/internal/responsex"
	"mrta/api-service/internal/service/ai"
)

type AIHandler struct {
	svc *ai.Service
}

func NewAIHandler(svc *ai.Service) *AIHandler {
	return &AIHandler{svc: svc}
}

func (h *AIHandler) CreateSession(c *gin.Context) {
	var body models.AiSessionCreate
	if err := c.ShouldBindJSON(&body); err != nil && err != io.EOF {
		responsex.WriteError(c, responsex.Validation("รูปแบบ JSON ไม่ถูกต้อง", "Invalid JSON payload"))
		return
	}
	sess, err := h.svc.CreateSession(c.Request.Context(), middleware.MustPrincipal(c), body)
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, sess)
}

func (h *AIHandler) ListSessions(c *gin.Context) {
	page, pageSize, pageErr := responsex.ParsePage(c)
	if pageErr != nil {
		responsex.WriteError(c, pageErr)
		return
	}
	items, total, err := h.svc.ListSessions(c.Request.Context(), middleware.MustPrincipal(c), page, pageSize)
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

func (h *AIHandler) GetSession(c *gin.Context) {
	sess, err := h.svc.GetSession(c.Request.Context(), middleware.MustPrincipal(c), c.Param("sessionId"))
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, sess)
}

func (h *AIHandler) DeleteSession(c *gin.Context) {
	if err := h.svc.DeleteSession(c.Request.Context(), middleware.MustPrincipal(c), c.Param("sessionId"), c.ClientIP(), responsex.RequestID(c)); err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *AIHandler) ListMessages(c *gin.Context) {
	page, pageSize, pageErr := responsex.ParsePage(c)
	if pageErr != nil {
		responsex.WriteError(c, pageErr)
		return
	}
	items, total, err := h.svc.ListMessages(c.Request.Context(), middleware.MustPrincipal(c), c.Param("sessionId"), page, pageSize)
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

// SendMessage implements SSE streaming: meta -> sources -> token* -> done|error, plus 15s `: ping` keepalive.
func (h *AIHandler) SendMessage(c *gin.Context) {
	var body models.AiMessageCreate
	if err := c.ShouldBindJSON(&body); err != nil {
		responsex.WriteError(c, responsex.Validation("รูปแบบ JSON ไม่ถูกต้อง", "Invalid JSON payload"))
		return
	}

	p := middleware.MustPrincipal(c)
	sess, err := h.svc.ValidateAsk(c.Request.Context(), p, c.Param("sessionId"), body)
	if err != nil {
		// Pre-stream errors (401/403/404/422/429) MUST return application/problem+json, not SSE.
		responsex.WriteError(c, err)
		return
	}

	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	c.Writer.Flush()

	var writeMu sync.Mutex
	emit := func(event string, data any) error {
		b, err := json.Marshal(data)
		if err != nil {
			return err
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		if _, err := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, b); err != nil {
			return err
		}
		c.Writer.Flush()
		return nil
	}

	// Keepalive comment `: ping` every 15s to prevent reverse-proxy disconnects.
	donePing := make(chan struct{})
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-donePing:
				return
			case <-c.Request.Context().Done():
				return
			case <-ticker.C:
				writeMu.Lock()
				_, _ = fmt.Fprint(c.Writer, ": ping\n\n")
				c.Writer.Flush()
				writeMu.Unlock()
			}
		}
	}()
	defer close(donePing)

	err = h.svc.StreamAsk(c.Request.Context(), p, sess, body, emit, c.ClientIP(), responsex.RequestID(c))
	if err != nil && !errors.Is(err, context.Canceled) {
		prob, _ := responsex.ProblemOf(c, err)
		_ = emit("error", models.SseError{Problem: prob})
	}
}

func (h *AIHandler) GetQuota(c *gin.Context) {
	q, err := h.svc.GetQuota(c.Request.Context(), middleware.MustPrincipal(c))
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, q)
}
