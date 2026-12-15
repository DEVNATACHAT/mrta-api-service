package middleware

import (
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"

	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
)

// Metrics holds simple lock-free counters exposed on GET /metrics (Prometheus text format).
type Metrics struct {
	RequestsTotal atomic.Int64
	Errors4xx     atomic.Int64
	Errors5xx     atomic.Int64
	LatencyMsSum  atomic.Int64
}

// Logger logs every request in structured JSON via slog and records HTTP metrics.
func Logger(log *slog.Logger, m *Metrics) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		latMs := time.Since(start).Milliseconds()
		status := c.Writer.Status()
		if m != nil {
			m.RequestsTotal.Add(1)
			m.LatencyMsSum.Add(latMs)
			if status >= 400 && status < 500 {
				m.Errors4xx.Add(1)
			} else if status >= 500 {
				m.Errors5xx.Add(1)
			}
		}

		userID := ""
		if v, ok := c.Get(constants.CtxPrincipal); ok {
			if p, ok := v.(models.Principal); ok {
				userID = p.Sub
			}
		}
		reqID, _ := c.Get(constants.CtxRequestID)

		log.Info("http_request",
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", status,
			"latency_ms", latMs,
			"request_id", reqID,
			"user_id", userID,
			"ip", c.ClientIP(),
		)
	}
}
