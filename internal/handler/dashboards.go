package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"mrta/api-service/internal/middleware"
	"mrta/api-service/internal/responsex"
	"mrta/api-service/internal/service/dashboard"
)

type DashboardHandler struct {
	svc *dashboard.Service
}

func NewDashboardHandler(svc *dashboard.Service) *DashboardHandler {
	return &DashboardHandler{svc: svc}
}

func (h *DashboardHandler) List(c *gin.Context) {
	page, pageSize, pageErr := responsex.ParsePage(c)
	if pageErr != nil {
		responsex.WriteError(c, pageErr)
		return
	}
	items, total, err := h.svc.List(c.Request.Context(), middleware.MustPrincipal(c), c.Query("q"), page, pageSize)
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

func (h *DashboardHandler) Get(c *gin.Context) {
	d, err := h.svc.Get(c.Request.Context(), middleware.MustPrincipal(c), c.Param("dashboardId"))
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, d)
}

func (h *DashboardHandler) CreateGuestToken(c *gin.Context) {
	tok, err := h.svc.CreateGuestToken(c.Request.Context(), middleware.MustPrincipal(c), c.Param("dashboardId"), c.ClientIP(), responsex.RequestID(c))
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, tok)
}
