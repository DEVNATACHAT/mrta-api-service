package aiagent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
)

// StreamResult captures the completed answer, sources, model, and usage from the MRTA AI Agent.
type StreamResult struct {
	Model   string
	Content string
	Sources []models.Source
	Usage   models.AiUsageStats
}

// Adapter connects Go mrta-api-service to the MRTA-AI-Backend tool-calling agent (mrta_demo.sqlite + Thai bigram docs + Ollama).
type Adapter struct {
	baseURL      string
	httpClient   *http.Client
	streamClient *http.Client
}

func NewAdapter(baseURL string) *Adapter {
	return &Adapter{
		baseURL:      strings.TrimRight(baseURL, "/"),
		httpClient:   &http.Client{Timeout: 5 * time.Second},
		streamClient: &http.Client{}, // governed by request ctx cancellation
	}
}

type healthResp struct {
	Status        string `json:"status"`
	DB            string `json:"db"`
	Model         string `json:"model"`
	LLMConfigured bool   `json:"llm_configured"`
}

func (a *Adapter) fetchHealth(ctx context.Context) (*healthResp, error) {
	if a.baseURL == "" {
		return nil, fmt.Errorf("ai-agent not configured")
	}
	hCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(hCtx, http.MethodGet, a.baseURL+"/health", nil)
	if err != nil {
		return nil, err
	}
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("ai-agent health status %d", resp.StatusCode)
	}
	var hr healthResp
	if err := json.NewDecoder(resp.Body).Decode(&hr); err != nil {
		return nil, err
	}
	return &hr, nil
}

func (a *Adapter) Health(ctx context.Context) string {
	hr, err := a.fetchHealth(ctx)
	if err != nil {
		return "down"
	}
	if hr.Status == "ok" {
		return "ok"
	}
	return "degraded"
}

// ReadyForLLM returns true only when ai-agent is healthy AND has an LLM API key or local Ollama configured.
func (a *Adapter) ReadyForLLM(ctx context.Context) bool {
	hr, err := a.fetchHealth(ctx)
	return err == nil && hr.Status == "ok" && hr.LLMConfigured
}

func roleForAgent(p models.Principal) string {
	if p.HasRole(constants.RoleAdmin) {
		return "admin"
	}
	if p.HasAnyRole(constants.RoleDataOwner, constants.RoleAnalyst) {
		return "analyst"
	}
	return "viewer"
}

// StreamAsk delegates a question to MRTA-AI-Backend using the caller's authoritative Go RBAC role.
func (a *Adapter) StreamAsk(ctx context.Context, p models.Principal, question string, emit func(event string, data any) error, msgID string) (*StreamResult, error) {
	role := roleForAgent(p)

	// 1. Create ephemeral session on ai-agent
	sReqBody, _ := json.Marshal(map[string]string{"title": "mrta-api"})
	sReq, err := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+"/v1/ai/sessions", bytes.NewReader(sReqBody))
	if err != nil {
		return nil, err
	}
	sReq.Header.Set("Content-Type", "application/json")
	sResp, err := a.httpClient.Do(sReq)
	if err != nil {
		return nil, err
	}
	defer sResp.Body.Close()
	if sResp.StatusCode >= 400 {
		return nil, fmt.Errorf("ai-agent create session status %d", sResp.StatusCode)
	}
	var sessOut struct {
		ID    string `json:"id"`
		Model string `json:"model"`
	}
	if err := json.NewDecoder(sResp.Body).Decode(&sessOut); err != nil {
		return nil, err
	}

	// 2. Stream SSE response from ai-agent
	mBody, _ := json.Marshal(map[string]string{"content": question})
	mReq, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/v1/ai/sessions/%s/messages", a.baseURL, sessOut.ID), bytes.NewReader(mBody))
	if err != nil {
		return nil, err
	}
	mReq.Header.Set("Content-Type", "application/json")
	mReq.Header.Set("Accept", "text/event-stream")
	mReq.Header.Set(constants.HeaderDemoRole, role)

	mResp, err := a.streamClient.Do(mReq)
	if err != nil {
		return nil, err
	}
	defer mResp.Body.Close()
	if mResp.StatusCode >= 400 {
		return nil, fmt.Errorf("ai-agent stream status %d", mResp.StatusCode)
	}

	res := &StreamResult{Model: sessOut.Model}
	var contentBuf strings.Builder
	var eventName string
	var dataLines []string
	var streamErr error
	metaEmitted := false
	ensureMeta := func() {
		if !metaEmitted {
			metaEmitted = true
			_ = emit("meta", models.SseMeta{MessageID: msgID, Model: res.Model})
		}
	}

	dispatch := func() {
		if len(dataLines) == 0 {
			return
		}
		raw := strings.Join(dataLines, "\n")
		dataLines = nil
		switch eventName {
		case "meta":
			var meta struct {
				Model string `json:"model"`
			}
			if json.Unmarshal([]byte(raw), &meta) == nil && meta.Model != "" {
				res.Model = meta.Model
			}
		case "status":
			// Forward status only after meta if already emitted, or keep silent until first real output
			if metaEmitted {
				var st map[string]any
				if json.Unmarshal([]byte(raw), &st) == nil {
					_ = emit("status", st)
				}
			}
		case "sources":
			var names []string
			if json.Unmarshal([]byte(raw), &names) == nil {
				ensureMeta()
				mapped := make([]models.Source, 0, len(names))
				for _, n := range names {
					mapped = append(mapped, mapAgentSource(n))
				}
				res.Sources = mapped
				if len(mapped) > 0 {
					_ = emit("sources", mapped)
				}
			}
		case "token":
			var tok models.SseToken
			if json.Unmarshal([]byte(raw), &tok) == nil && tok.Text != "" {
				ensureMeta()
				contentBuf.WriteString(tok.Text)
				_ = emit("token", tok)
			}
		case "done":
			var done struct {
				Usage models.AiUsageStats `json:"usage"`
			}
			if json.Unmarshal([]byte(raw), &done) == nil {
				res.Usage = done.Usage
			}
		case "error":
			var errObj struct {
				Detail string `json:"detail"`
				Title  string `json:"title"`
			}
			_ = json.Unmarshal([]byte(raw), &errObj)
			msg := errObj.Detail
			if msg == "" {
				msg = errObj.Title
			}
			streamErr = fmt.Errorf("ai-agent error: %s", msg)
		}
		eventName = ""
	}

	scanner := bufio.NewScanner(mResp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			res.Content = contentBuf.String()
			return res, err
		}
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			dispatch()
			if streamErr != nil {
				res.Content = contentBuf.String()
				return res, streamErr
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "event:") {
			eventName = strings.TrimSpace(line[6:])
		} else if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(line[5:]))
		}
	}
	dispatch()
	res.Content = contentBuf.String()
	if streamErr != nil {
		return res, streamErr
	}
	if err := scanner.Err(); err != nil {
		return res, err
	}
	return res, nil
}

func mapAgentSource(name string) models.Source {
	tableMeta := map[string]struct {
		dsID  string
		title string
		cls   string
	}{
		"ridership_daily":          {"ridership.blue_line_daily", "ข้อมูลผู้โดยสารรายวัน สายสีน้ำเงิน", constants.ClassPublic},
		"ridership_daily_blue":     {"ridership.blue_line_daily", "ข้อมูลผู้โดยสารรายวัน สายสีน้ำเงิน", constants.ClassPublic},
		"ridership_daily_purple":   {"ridership.purple_line_daily", "ข้อมูลผู้โดยสารรายวัน สายสีม่วง", constants.ClassPublic},
		"ridership_daily_yellow":   {"ridership.yellow_line_daily", "ข้อมูลผู้โดยสารรายวัน สายสีเหลือง", constants.ClassPublic},
		"ridership_daily_pink":     {"ridership.pink_line_daily", "ข้อมูลผู้โดยสารรายวัน สายสีชมพู", constants.ClassPublic},
		"ridership_monthly":       {"ridership.blue_line_monthly", "ข้อมูลผู้โดยสารรายเดือน สายสีน้ำเงิน", constants.ClassPublic},
		"ridership_monthly_blue":   {"ridership.blue_line_monthly", "ข้อมูลผู้โดยสารรายเดือน สายสีน้ำเงิน", constants.ClassPublic},
		"ridership_monthly_purple": {"ridership.purple_line_monthly", "ข้อมูลผู้โดยสารรายเดือน สายสีม่วง", constants.ClassPublic},
		"ridership_monthly_yellow": {"ridership.yellow_line_monthly", "ข้อมูลผู้โดยสารรายเดือน สายสีเหลือง", constants.ClassPublic},
		"ridership_monthly_pink":   {"ridership.pink_line_monthly", "ข้อมูลผู้โดยสารรายเดือน สายสีชมพู", constants.ClassPublic},
		"ridership_station_yearly": {"ridership.blue_line_station_yearly", "ข้อมูลผู้โดยสารเข้าออกแยกสถานีและปี", constants.ClassPublic},
		"revenue_monthly":          {"revenue.blue_line_monthly", "ข้อมูลรายได้ค่าโดยสารรายเดือน", constants.ClassInternal},
		"operations_monthly":       {"operations.blue_line_punctuality", "ข้อมูลสรุปผลการเดินรถรายเดือน", constants.ClassPublic},
		"fare_rates":               {"fare.blue_line_rates", "ข้อมูลอัตราค่าโดยสารระหว่างสถานี", constants.ClassPublic},
		"stations":                 {"station.stations_open", "ข้อมูลสถานีรถไฟฟ้าที่เปิดให้บริการ", constants.ClassPublic},
		"complaints":               {"service.inquiries_complaints", "ข้อมูลการสอบถามและเรื่องร้องเรียน", constants.ClassInternal},
		"project_budget":           {"plan.innovation_projects", "ข้อมูลงบประมาณโครงการตามแผนงาน", constants.ClassInternal},
		"project_progress":         {"plan.km_project_results", "ข้อมูลความก้าวหน้าโครงการรายไตรมาส", constants.ClassInternal},
		"procurement":              {"procurement.results", "ข้อมูลผลการจัดซื้อจัดจ้าง", constants.ClassPublic},
		"procurement_plans":        {"procurement.plans", "ข้อมูลแผนการจัดซื้อจัดจ้าง", constants.ClassPublic},
		"headcount":                {"hr.employees", "จำนวนบุคลากรรวมแยกตามฝ่าย (ปกปิด PII)", constants.ClassConfidential},
		"promotions":               {"customer.promotions", "ข้อมูลโปรโมชันและสิทธิประโยชน์ลูกค้า", constants.ClassPublic},
	}
	if m, ok := tableMeta[name]; ok {
		return models.Source{
			DatasetID:      m.dsID,
			Title:          m.title,
			Classification: m.cls,
			Snippet:        "SQL query จากตาราง " + name,
			DocID:          name,
		}
	}
	return models.Source{
		DatasetID:      "docs." + strings.TrimSuffix(name, ".md"),
		Title:          "เอกสารนโยบาย: " + name,
		Classification: constants.ClassPublic,
		Snippet:        "เอกสารอ้างอิง " + name,
		DocID:          "docs/" + name,
	}
}
