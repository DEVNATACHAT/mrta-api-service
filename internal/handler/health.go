package handler

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"mrta/api-service/internal/middleware"
	"mrta/api-service/internal/models"
)

type HealthCheckFunc func(ctx context.Context) string

type HealthHandler struct {
	version string
	checks  map[string]HealthCheckFunc
	metrics *middleware.Metrics
}

func NewHealthHandler(version string, checks map[string]HealthCheckFunc, m *middleware.Metrics) *HealthHandler {
	return &HealthHandler{
		version: version,
		checks:  checks,
		metrics: m,
	}
}

func (h *HealthHandler) GetHealth(c *gin.Context) {
	ctx := c.Request.Context()
	results := make(map[string]string, len(h.checks))
	for name, fn := range h.checks {
		if fn != nil {
			results[name] = fn(ctx)
		}
	}

	status := "ok"
	httpCode := http.StatusOK
	if results["db"] == "down" || results["redis"] == "down" {
		status = "down"
		httpCode = http.StatusServiceUnavailable
	} else {
		for _, v := range results {
			if v != "ok" {
				status = "degraded"
				break
			}
		}
	}

	c.JSON(httpCode, models.Health{
		Status:  status,
		Version: h.version,
		Checks:  results,
	})
}

func (h *HealthHandler) GetMetrics(c *gin.Context) {
	c.Header("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	if h.metrics == nil {
		c.String(http.StatusOK, "")
		return
	}
	body := fmt.Sprintf(
		"# TYPE mrta_http_requests_total counter\nmrta_http_requests_total %d\n"+
			"# TYPE mrta_http_errors_4xx_total counter\nmrta_http_errors_4xx_total %d\n"+
			"# TYPE mrta_http_errors_5xx_total counter\nmrta_http_errors_5xx_total %d\n"+
			"# TYPE mrta_http_latency_ms_sum counter\nmrta_http_latency_ms_sum %d\n",
		h.metrics.RequestsTotal.Load(),
		h.metrics.Errors4xx.Load(),
		h.metrics.Errors5xx.Load(),
		h.metrics.LatencyMsSum.Load(),
	)
	c.String(http.StatusOK, body)
}
