package handler

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"mrta/api-service/internal/adapters"
	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/middleware"
	"mrta/api-service/internal/models"
	"mrta/api-service/internal/responsex"
	"mrta/api-service/internal/service/catalog"
)

var datasetIDRe = regexp.MustCompile(`^[a-z0-9_.-]{1,200}$`)

type DatasetHandler struct {
	svc *catalog.Service
}

func NewDatasetHandler(svc *catalog.Service) *DatasetHandler {
	return &DatasetHandler{svc: svc}
}

func (h *DatasetHandler) List(c *gin.Context) {
	page, pageSize, pageErr := responsex.ParsePage(c)
	if pageErr != nil {
		responsex.WriteError(c, pageErr)
		return
	}
	qStr := c.Query("q")
	if len([]rune(qStr)) > 200 {
		responsex.WriteError(c, responsex.Validation("คำค้นยาวเกิน 200 ตัวอักษร", "Query q exceeds 200 characters", models.FieldError{
			Field: "q", Code: "too_long", Message: "q ต้องไม่เกิน 200 ตัวอักษร",
		}))
		return
	}
	cls := c.Query("classification")
	if cls != "" && !constants.ValidClassification(cls) {
		responsex.WriteError(c, responsex.Validation("classification ไม่ถูกต้อง", "Invalid classification", models.FieldError{
			Field: "classification", Code: "invalid_enum", Message: "classification ต้องเป็น public, internal, confidential หรือ secret",
		}))
		return
	}

	items, total, err := h.svc.List(c.Request.Context(), middleware.MustPrincipal(c), adapters.CatalogSearchQuery{
		Q:              qStr,
		Category:       c.Query("category"),
		Classification: cls,
		Owner:          c.Query("owner"),
	}, page, pageSize)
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

func (h *DatasetHandler) Get(c *gin.Context) {
	id := c.Param("datasetId")
	if !datasetIDRe.MatchString(id) {
		responsex.WriteError(c, responsex.NotFound("ไม่พบชุดข้อมูลที่ระบุ", "Dataset not found"))
		return
	}
	detail, err := h.svc.Get(c.Request.Context(), middleware.MustPrincipal(c), id)
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, detail)
}

func (h *DatasetHandler) Lineage(c *gin.Context) {
	id := c.Param("datasetId")
	depth := 2
	if raw := c.Query("depth"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 5 {
			responsex.WriteError(c, responsex.Validation("depth ต้องอยู่ระหว่าง 1–5", "depth must be between 1 and 5", models.FieldError{
				Field: "depth", Code: "out_of_range", Message: "depth ต้องอยู่ระหว่าง 1–5",
			}))
			return
		}
		depth = v
	}
	lin, err := h.svc.Lineage(c.Request.Context(), middleware.MustPrincipal(c), id, depth)
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, lin)
}

func (h *DatasetHandler) Preview(c *gin.Context) {
	id := c.Param("datasetId")
	limit := 100
	if raw := c.Query("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 100 {
			responsex.WriteError(c, responsex.Validation("limit ต้องอยู่ระหว่าง 1–100", "limit must be between 1 and 100", models.FieldError{
				Field: "limit", Code: "out_of_range", Message: "limit ต้องอยู่ระหว่าง 1–100",
			}))
			return
		}
		limit = v
	}

	preview, err := h.svc.Preview(c.Request.Context(), middleware.MustPrincipal(c), id, limit, c.ClientIP(), responsex.RequestID(c))
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.Header(constants.HeaderMaskedColumns, strings.Join(preview.MaskedColumns, ","))
	c.JSON(http.StatusOK, preview)
}

func (h *DatasetHandler) Download(c *gin.Context) {
	id := c.Param("datasetId")
	format := strings.ToLower(strings.TrimSpace(c.DefaultQuery("format", "csv")))
	p := middleware.MustPrincipal(c)

	rec, maskedCols, err := h.svc.DownloadPrepare(c.Request.Context(), p, id, format, c.ClientIP(), responsex.RequestID(c))
	if err != nil {
		responsex.WriteError(c, err)
		return
	}

	stamp := time.Now().UTC().Format("20060102")
	filename := fmt.Sprintf("%s_%s.%s", rec.Detail.ID, stamp, format)
	c.Header(constants.HeaderMaskedColumns, strings.Join(maskedCols, ","))
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	if format == "csv" {
		c.Header("Content-Type", "text/csv; charset=utf-8")
	} else {
		c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	}
	c.Status(http.StatusOK)

	_ = h.svc.StreamDownload(c.Request.Context(), p, rec, format, c.Writer, c.ClientIP(), responsex.RequestID(c))
}
