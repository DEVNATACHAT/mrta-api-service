package middleware

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/responsex"
)

// Recover catches panics and returns an RFC 9457 500 problem response without leaking stack traces.
func Recover(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				log.Error("panic_recovered",
					"panic", r,
					"path", c.Request.URL.Path,
					"request_id", responsex.RequestID(c),
				)
				title := "เกิดข้อผิดพลาดภายในระบบ"
				detail := "ระบบไม่สามารถประมวลผลคำขอได้ กรุณาลองใหม่ภายหลัง"
				if responsex.Lang(c) == "en" {
					title = "Internal Server Error"
					detail = "An unexpected error occurred."
				}
				responsex.WriteProblem(c, http.StatusInternalServerError, constants.ProblemInternal, title, detail)
			}
		}()
		c.Next()
	}
}
