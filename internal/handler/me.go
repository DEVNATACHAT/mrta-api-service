package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"mrta/api-service/internal/middleware"
	"mrta/api-service/internal/responsex"
	"mrta/api-service/internal/service/admin"
)

type MeHandler struct {
	svc *admin.Service
}

func NewMeHandler(svc *admin.Service) *MeHandler {
	return &MeHandler{svc: svc}
}

func (h *MeHandler) GetMe(c *gin.Context) {
	p := middleware.MustPrincipal(c)
	me, err := h.svc.GetMe(c.Request.Context(), p)
	if err != nil {
		responsex.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, me)
}
