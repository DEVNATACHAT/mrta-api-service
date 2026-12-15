package responsex

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
)

// AppError carries a structured RFC 9457 problem from services to HTTP handlers.
type AppError struct {
	Status     int
	Type       string
	TitleTH    string
	TitleEN    string
	DetailTH   string
	DetailEN   string
	Errors     []models.FieldError
	RetryAfter int
}

func (e *AppError) Error() string {
	if e.DetailEN != "" {
		return e.DetailEN
	}
	return e.DetailTH
}

func Lang(c *gin.Context) string {
	if v, ok := c.Get(constants.CtxLanguage); ok {
		if s, ok := v.(string); ok && s == "en" {
			return "en"
		}
	}
	return "th"
}

func RequestID(c *gin.Context) string {
	if v, ok := c.Get(constants.CtxRequestID); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// WriteProblem writes an RFC 9457 application/problem+json response.
func WriteProblem(c *gin.Context, status int, problemType, title, detail string, fieldErrors ...models.FieldError) {
	if problemType == "" {
		problemType = "about:blank"
	}
	p := models.Problem{
		Type:      problemType,
		Title:     title,
		Status:    status,
		Detail:    detail,
		Instance:  c.Request.URL.Path,
		RequestID: RequestID(c),
		Errors:    fieldErrors,
	}
	c.Header("Content-Type", "application/problem+json; charset=utf-8")
	c.AbortWithStatusJSON(status, p)
}

// WriteError converts any error (including *AppError) into an RFC 9457 problem response.
func WriteError(c *gin.Context, err error) {
	p, retryAfter := ProblemOf(c, err)
	if retryAfter > 0 {
		c.Header(constants.HeaderRetryAfter, strconv.Itoa(retryAfter))
	}
	if p.Status == http.StatusUnauthorized {
		c.Header("WWW-Authenticate", `Bearer error="invalid_token"`)
	}
	c.Header("Content-Type", "application/problem+json; charset=utf-8")
	c.AbortWithStatusJSON(p.Status, p)
}

// ProblemOf converts an error into models.Problem + optional Retry-After seconds.
func ProblemOf(c *gin.Context, err error) (models.Problem, int) {
	lang := Lang(c)
	reqID := RequestID(c)
	instance := ""
	if c != nil && c.Request != nil {
		instance = c.Request.URL.Path
	}

	var appErr *AppError
	if errors.As(err, &appErr) {
		title := appErr.TitleTH
		detail := appErr.DetailTH
		if lang == "en" {
			if appErr.TitleEN != "" {
				title = appErr.TitleEN
			}
			if appErr.DetailEN != "" {
				detail = appErr.DetailEN
			}
		}
		return models.Problem{
			Type:      appErr.Type,
			Title:     title,
			Status:    appErr.Status,
			Detail:    detail,
			Instance:  instance,
			RequestID: reqID,
			Errors:    appErr.Errors,
		}, appErr.RetryAfter
	}

	title := "เกิดข้อผิดพลาดภายในระบบ"
	detail := "กรุณาลองใหม่อีกครั้ง หรือติดต่อผู้ดูแลระบบพร้อมรหัสคำขอ"
	if lang == "en" {
		title = "Internal Server Error"
		detail = "Please try again or contact an administrator with the request ID."
	}
	return models.Problem{
		Type:      constants.ProblemInternal,
		Title:     title,
		Status:    http.StatusInternalServerError,
		Detail:    detail,
		Instance:  instance,
		RequestID: reqID,
	}, 0
}

// Helper constructors for common domain errors.

func Unauthorized(detailTH, detailEN string) *AppError {
	return &AppError{
		Status:   http.StatusUnauthorized,
		Type:     constants.ProblemUnauthorized,
		TitleTH:  "ต้องเข้าสู่ระบบ",
		TitleEN:  "Unauthorized",
		DetailTH: detailTH,
		DetailEN: detailEN,
	}
}

func Forbidden(detailTH, detailEN string) *AppError {
	return &AppError{
		Status:   http.StatusForbidden,
		Type:     constants.ProblemAccessDenied,
		TitleTH:  "ไม่มีสิทธิ์เข้าถึงข้อมูล",
		TitleEN:  "Access Denied",
		DetailTH: detailTH,
		DetailEN: detailEN,
	}
}

func NotFound(detailTH, detailEN string) *AppError {
	return &AppError{
		Status:   http.StatusNotFound,
		Type:     constants.ProblemNotFound,
		TitleTH:  "ไม่พบข้อมูลที่ร้องขอ",
		TitleEN:  "Not Found",
		DetailTH: detailTH,
		DetailEN: detailEN,
	}
}

func Conflict(detailTH, detailEN string) *AppError {
	return &AppError{
		Status:   http.StatusConflict,
		Type:     constants.ProblemConflict,
		TitleTH:  "ไม่สามารถดำเนินการได้เนื่องจากข้อมูลซ้ำซ้อนหรือสถานะไม่ถูกต้อง",
		TitleEN:  "Conflict",
		DetailTH: detailTH,
		DetailEN: detailEN,
	}
}

func Validation(detailTH, detailEN string, errs ...models.FieldError) *AppError {
	return &AppError{
		Status:   http.StatusUnprocessableEntity,
		Type:     constants.ProblemValidation,
		TitleTH:  "ข้อมูลไม่ถูกต้อง",
		TitleEN:  "Validation Error",
		DetailTH: detailTH,
		DetailEN: detailEN,
		Errors:   errs,
	}
}

func TooManyRequests(problemType, titleTH, titleEN, detailTH, detailEN string, retryAfter int) *AppError {
	if problemType == "" {
		problemType = constants.ProblemRateLimited
	}
	return &AppError{
		Status:     http.StatusTooManyRequests,
		Type:       problemType,
		TitleTH:    titleTH,
		TitleEN:    titleEN,
		DetailTH:   detailTH,
		DetailEN:   detailEN,
		RetryAfter: retryAfter,
	}
}

func DependencyUnavailable(detailTH, detailEN string) *AppError {
	return &AppError{
		Status:   http.StatusServiceUnavailable,
		Type:     constants.ProblemDependencyUnavailable,
		TitleTH:  "บริการปลายทางไม่พร้อมใช้งานชั่วคราว",
		TitleEN:  "Service Unavailable",
		DetailTH: detailTH,
		DetailEN: detailEN,
	}
}

func QueryTimeout(detailTH, detailEN string) *AppError {
	return &AppError{
		Status:   http.StatusGatewayTimeout,
		Type:     constants.ProblemQueryTimeout,
		TitleTH:  "คำสั่งดึงข้อมูลใช้เวลานานเกินกำหนด",
		TitleEN:  "Gateway Timeout",
		DetailTH: detailTH,
		DetailEN: detailEN,
	}
}

// ParsePage extracts and validates standard page / page_size query params.
func ParsePage(c *gin.Context) (int, int, *AppError) {
	page := 1
	pageSize := 20
	var fieldErrs []models.FieldError

	if raw := c.Query("page"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 {
			fieldErrs = append(fieldErrs, models.FieldError{
				Field:   "page",
				Code:    "invalid_integer",
				Message: "page ต้องเป็นจำนวนเต็มตั้งแต่ 1 ขึ้นไป",
			})
		} else {
			page = v
		}
	}
	if raw := c.Query("page_size"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 100 {
			fieldErrs = append(fieldErrs, models.FieldError{
				Field:   "page_size",
				Code:    "out_of_range",
				Message: "page_size ต้องอยู่ระหว่าง 1–100",
			})
		} else {
			pageSize = v
		}
	}
	if len(fieldErrs) > 0 {
		return 0, 0, Validation("พารามิเตอร์แบ่งหน้าไม่ถูกต้อง", "Invalid pagination parameters", fieldErrs...)
	}
	return page, pageSize, nil
}
