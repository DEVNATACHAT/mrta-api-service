package middleware

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"mrta/api-service/internal/adapters"
	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
	"mrta/api-service/internal/responsex"
)

type bodyCaptureWriter struct {
	gin.ResponseWriter
	buf bytes.Buffer
}

func (w *bodyCaptureWriter) Write(b []byte) (int, error) {
	w.buf.Write(b)
	return w.ResponseWriter.Write(b)
}

// Idempotency enforces OpenAPI Idempotency-Key semantics (24h replay on identical body, 409 on different body).
func Idempotency(limiter adapters.RateLimiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		if limiter == nil || c.Request.Method != http.MethodPost {
			c.Next()
			return
		}
		key := strings.TrimSpace(c.GetHeader(constants.HeaderIdempotencyKey))
		if key == "" {
			c.Next()
			return
		}
		if _, err := uuid.Parse(key); err != nil {
			responsex.WriteError(c, responsex.Validation(
				"Idempotency-Key ต้องเป็นรูปแบบ UUID",
				"Idempotency-Key must be a valid UUID",
				models.FieldError{Field: "Idempotency-Key", Code: "invalid_uuid", Message: "Idempotency-Key ต้องเป็น UUID"},
			))
			return
		}

		rawBody, _ := io.ReadAll(c.Request.Body)
		c.Request.Body = io.NopCloser(bytes.NewReader(rawBody))
		sum := sha256.Sum256(rawBody)
		bodyHash := hex.EncodeToString(sum[:])

		p := MustPrincipal(c)
		scope := p.Sub + ":" + c.Request.URL.Path

		if prevHash, prevStatus, prevBody, ok := limiter.GetIdempotency(c.Request.Context(), scope, key); ok {
			if prevHash != bodyHash {
				responsex.WriteError(c, responsex.Conflict(
					"Idempotency-Key ซ้ำแต่เนื้อหาคำขอแตกต่างจากเดิม",
					"Idempotency-Key already used with a different request payload",
				))
				return
			}
			c.Data(prevStatus, "application/json; charset=utf-8", prevBody)
			c.Abort()
			return
		}

		cw := &bodyCaptureWriter{ResponseWriter: c.Writer}
		c.Writer = cw
		c.Next()

		status := c.Writer.Status()
		if status >= 200 && status < 300 && !strings.Contains(c.Writer.Header().Get("Content-Type"), "text/event-stream") {
			limiter.SetIdempotency(c.Request.Context(), scope, key, bodyHash, status, cw.buf.Bytes(), 24*time.Hour)
		}
	}
}
