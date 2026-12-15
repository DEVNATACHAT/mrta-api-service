package middleware

import (
	"fmt"

	"github.com/gin-gonic/gin"

	"mrta/api-service/internal/adapters"
	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/responsex"
)

// RateLimit enforces per-user token bucket rate limits (default 120 req/min).
func RateLimit(limiter adapters.RateLimiter, limitPerMin int) gin.HandlerFunc {
	return func(c *gin.Context) {
		if limiter == nil || limitPerMin <= 0 {
			c.Next()
			return
		}
		p := MustPrincipal(c)
		key := p.Sub
		if key == "" {
			key = c.ClientIP()
		}
		allowed, retryAfter, err := limiter.AllowRequest(c.Request.Context(), key, limitPerMin)
		if err == nil && !allowed {
			responsex.WriteError(c, responsex.TooManyRequests(
				constants.ProblemRateLimited,
				"เรียกใช้งานถี่เกินกำหนด",
				"Too Many Requests",
				fmt.Sprintf("เกินโควตา %d คำขอต่อนาที กรุณารอ %d วินาที", limitPerMin, retryAfter),
				fmt.Sprintf("Rate limit of %d req/min exceeded; retry after %ds", limitPerMin, retryAfter),
				retryAfter,
			))
			return
		}
		c.Next()
	}
}
