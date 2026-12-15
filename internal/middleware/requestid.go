package middleware

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"mrta/api-service/internal/constants"
)

// RequestID sets or propagates X-Request-Id (UUID v7 if missing) and resolves Accept-Language (th|en).
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		reqID := strings.TrimSpace(c.GetHeader(constants.HeaderRequestID))
		if reqID == "" || len(reqID) > 64 {
			if id, err := uuid.NewV7(); err == nil {
				reqID = id.String()
			} else {
				reqID = uuid.NewString()
			}
		}
		c.Set(constants.CtxRequestID, reqID)
		c.Header(constants.HeaderRequestID, reqID)

		lang := "th"
		al := strings.ToLower(strings.TrimSpace(c.GetHeader(constants.HeaderAcceptLanguage)))
		if strings.HasPrefix(al, "en") {
			lang = "en"
		}
		c.Set(constants.CtxLanguage, lang)
		c.Next()
	}
}
