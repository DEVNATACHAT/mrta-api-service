package handler

import (
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/middleware"
	"mrta/api-service/internal/models"
	"mrta/api-service/internal/responsex"
	"mrta/api-service/internal/service/access"
)

type AccessHandler struct {
	svc *access.Service
}

func NewAccessHandler(svc *access.Service) *AccessHandler {
	return &AccessHandler{svc: svc}
}

func (h *AccessHandler) CreateRequest(c *gin.Context) {
	var body models.AccessRequestCreate
	if err := c.ShouldBindJSON(&body); err != nil {
		responsex.WriteError(c, responsex.Validation("รูปแบบ JSON ไม่ถูกต้อง", "Invalid JSON payload"))
		return
	}
	created, err := h.svc.Create(
		c.Request.Context(),
		middleware.MustPrincipal(c),
		body,
		c.GetHeader(constants.HeaderIdempotencyKey),
		c.ClientIP(),
		responsex.RequestID(c),
	)
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.Header("Location", "/v1/access-requests/"+created.ID)
	c.JSON(http.StatusCreated, created)
}

func (h *AccessHandler) ListRequests(c *gin.Context) {
	page, pageSize, pageErr := responsex.ParsePage(c)
	if pageErr != nil {
		responsex.WriteError(c, pageErr)
		return
	}
	items, total, err := h.svc.List(
		c.Request.Context(),
		middleware.MustPrincipal(c),
		c.DefaultQuery("scope", "mine"),
		c.Query("status"),
		page,
		pageSize,
	)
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

func (h *AccessHandler) GetRequest(c *gin.Context) {
	req, err := h.svc.Get(c.Request.Context(), middleware.MustPrincipal(c), c.Param("id"))
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, req)
}

func (h *AccessHandler) ApproveRequest(c *gin.Context) {
	var body models.ApproveRequest
	if err := c.ShouldBindJSON(&body); err != nil && err != io.EOF {
		responsex.WriteError(c, responsex.Validation("รูปแบบ JSON ไม่ถูกต้อง", "Invalid JSON payload"))
		return
	}
	req, grant, err := h.svc.Approve(c.Request.Context(), middleware.MustPrincipal(c), c.Param("id"), body, c.ClientIP(), responsex.RequestID(c))
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"request": req,
		"grant":   grant,
	})
}

func (h *AccessHandler) RejectRequest(c *gin.Context) {
	var body models.RejectRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		responsex.WriteError(c, responsex.Validation("กรุณาระบุเหตุผลการปฏิเสธ", "Rejection body is required"))
		return
	}
	req, err := h.svc.Reject(c.Request.Context(), middleware.MustPrincipal(c), c.Param("id"), body, c.ClientIP(), responsex.RequestID(c))
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, req)
}

func (h *AccessHandler) ListMyGrants(c *gin.Context) {
	page, pageSize, pageErr := responsex.ParsePage(c)
	if pageErr != nil {
		responsex.WriteError(c, pageErr)
		return
	}
	items, total, err := h.svc.ListMyGrants(c.Request.Context(), middleware.MustPrincipal(c), c.Query("status"), page, pageSize)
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

func (h *AccessHandler) RevokeGrant(c *gin.Context) {
	if err := h.svc.RevokeGrant(c.Request.Context(), middleware.MustPrincipal(c), c.Param("id"), c.ClientIP(), responsex.RequestID(c)); err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
