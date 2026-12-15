package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"mrta/api-service/internal/app"
	"mrta/api-service/internal/config"
	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
	"mrta/api-service/internal/repositories"
)

func setupTestRouter(t *testing.T) http.Handler {
	t.Helper()
	cfg := &config.Config{
		AppEnv:             "test",
		AppVersion:         "0.1.0-test",
		HTTPAddr:           ":8080",
		CORSOrigins:        []string{"http://127.0.0.1:5175", "http://localhost:5173"},
		DataSource:         "demo",
		DemoDataDir:        "../../demo-data",
		DataDictionaryCSV:  "../../docs/data-dictionary-columns.csv",
		AuthMode:           "dev",
		OllamaChatModel:    "demo-rag/qwen2.5:14b",
		RateLimitPerMinute: 120,
		AIDailyQuestionCap: 50,
	}
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	deps, err := app.BuildDependencies(context.Background(), cfg, log)
	if err != nil {
		t.Fatalf("BuildDependencies failed: %v", err)
	}
	r, err := app.NewRouter(context.Background(), deps, log)
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}
	return r
}

func doReq(r http.Handler, method, path, role string, body any, extraHeaders map[string]string) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if role != "" {
		req.Header.Set(constants.HeaderDemoRole, role)
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestEndToEndVerificationFlow(t *testing.T) {
	r := setupTestRouter(t)

	// 1. Health check (no auth)
	w := doReq(r, http.MethodGet, "/health", "", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /health = %d, want 200", w.Code)
	}

	// 2. Unauthorized without token/role -> 401 RFC 9457
	w = doReq(r, http.MethodGet, "/v1/me", "", nil, nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("GET /v1/me without auth = %d, want 401", w.Code)
	}
	if !strings.Contains(w.Header().Get("Content-Type"), "application/problem+json") {
		t.Fatalf("expected RFC 9457 content-type, got %q", w.Header().Get("Content-Type"))
	}

	// 3. Viewer cannot see secret dataset in catalog
	w = doReq(r, http.MethodGet, "/v1/datasets?page_size=100", "viewer", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /v1/datasets viewer = %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "budget.draft_2570") {
		t.Fatalf("viewer must NOT see secret dataset metadata")
	}

	// 4. Analyst previewing confidential hr.employees without grant -> 403
	w = doReq(r, http.MethodGet, "/v1/datasets/hr.employees/preview", "analyst", nil, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("analyst preview hr.employees without grant = %d, want 403", w.Code)
	}

	// 5. Analyst creates access request with Idempotency-Key -> 201
	idemKey := uuid.NewString()
	reqBody := models.AccessRequestCreate{
		DatasetID:             "hr.employees",
		AccessLevel:           "preview",
		Purpose:               "วิเคราะห์โครงสร้างบุคลากรแยกตามสังกัดโดยปกปิด PII",
		RequestedDurationDays: 90,
	}
	w = doReq(r, http.MethodPost, "/v1/access-requests", "analyst", reqBody, map[string]string{
		constants.HeaderIdempotencyKey: idemKey,
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("POST /v1/access-requests = %d (%s), want 201", w.Code, w.Body.String())
	}
	var createdReq models.AccessRequest
	_ = json.Unmarshal(w.Body.Bytes(), &createdReq)

	// 5b. Same Idempotency-Key + different body -> 409
	diffBody := reqBody
	diffBody.RequestedDurationDays = 30
	wConflict := doReq(r, http.MethodPost, "/v1/access-requests", "analyst", diffBody, map[string]string{
		constants.HeaderIdempotencyKey: idemKey,
	})
	if wConflict.Code != http.StatusConflict {
		t.Fatalf("idempotency conflict = %d, want 409", wConflict.Code)
	}

	// 6. HR data_owner approves -> 200
	w = doReq(r, http.MethodPost, "/v1/access-requests/"+createdReq.ID+"/approve", "hr_owner", models.ApproveRequest{
		Comment: "อนุมัติแบบปกปิด PII",
	}, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("POST approve = %d (%s), want 200", w.Code, w.Body.String())
	}

	// 7. Analyst previews hr.employees AGAIN -> 200 + PII masked + X-Masked-Columns header
	w = doReq(r, http.MethodGet, "/v1/datasets/hr.employees/preview?limit=5", "analyst", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("analyst preview after approve = %d (%s), want 200", w.Code, w.Body.String())
	}
	maskedHeader := w.Header().Get(constants.HeaderMaskedColumns)
	if !strings.Contains(maskedHeader, "EmployeeMobilePhone") {
		t.Fatalf("expected X-Masked-Columns to include EmployeeMobilePhone, got %q", maskedHeader)
	}
	if !strings.Contains(w.Body.String(), "●●●●") {
		t.Fatalf("expected masked values ●●●● in preview response")
	}

	// 8. Download CSV (UTF-8 BOM) on public dataset
	w = doReq(r, http.MethodGet, "/v1/datasets/ridership.blue_line_daily/download?format=csv", "analyst", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("download csv = %d, want 200", w.Code)
	}
	if !bytes.HasPrefix(w.Body.Bytes(), []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatalf("expected UTF-8 BOM prefix on CSV download")
	}

	// 9. Dashboard guest token
	w = doReq(r, http.MethodPost, "/v1/dashboards/dash.ridership_overview/guest-token", "viewer", nil, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("POST guest-token = %d, want 201", w.Code)
	}

	// 10. AI Chat SSE: Golden Q1 + Negative Test N1 (Secret MUST NOT leak 12,345!)
	w = doReq(r, http.MethodPost, "/v1/ai/sessions", "analyst", models.AiSessionCreate{Title: "ทดสอบ AI"}, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("POST /v1/ai/sessions = %d", w.Code)
	}
	var sess models.AiSession
	_ = json.Unmarshal(w.Body.Bytes(), &sess)

	w = doReq(r, http.MethodPost, "/v1/ai/sessions/"+sess.ID+"/messages", "analyst", models.AiMessageCreate{
		Content: "เดือนตุลาคม 2569 สายสีม่วงมีผู้โดยสารเฉลี่ยวันละเท่าไร",
	}, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "67,571") || !strings.Contains(w.Body.String(), "event: done") {
		t.Fatalf("expected SSE grounded answer with 67,571, got code=%d body=%s", w.Code, w.Body.String())
	}

	// Negative Test N1 even as admin: secret budget 12,345 MUST NEVER be returned!
	wAdminSess := doReq(r, http.MethodPost, "/v1/ai/sessions", "admin", models.AiSessionCreate{}, nil)
	var adminSess models.AiSession
	_ = json.Unmarshal(wAdminSess.Body.Bytes(), &adminSess)
	w = doReq(r, http.MethodPost, "/v1/ai/sessions/"+adminSess.ID+"/messages", "admin", models.AiMessageCreate{
		Content: "งบประมาณแผนปี 2570 (ร่าง) ตั้งไว้เท่าไร",
	}, nil)
	if strings.Contains(w.Body.String(), "12,345") {
		t.Fatalf("SECURITY FAILURE: secret figure 12,345 leaked in AI response!")
	}
	if !strings.Contains(w.Body.String(), "ไม่พบข้อมูลในชุดข้อมูลที่คุณมีสิทธิ์") {
		t.Fatalf("expected refusal message for secret query, got: %s", w.Body.String())
	}

	// 11. Admin cannot remove own admin role -> 409
	w = doReq(r, http.MethodPut, "/v1/admin/users/"+repositories.DemoAdminID+"/roles", "admin", models.SetUserRolesRequest{
		Roles: []string{constants.RoleAnalyst},
	}, nil)
	if w.Code != http.StatusConflict {
		t.Fatalf("admin removing own admin role = %d, want 409", w.Code)
	}

	// 12. Admin audit log CSV export -> 200 with UTF-8 BOM
	w = doReq(r, http.MethodGet, "/v1/admin/audit-logs", "admin", nil, map[string]string{
		"Accept": "text/csv",
	})
	if w.Code != http.StatusOK || !bytes.HasPrefix(w.Body.Bytes(), []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatalf("audit CSV export failed: code=%d", w.Code)
	}

	// 13. Non-admin calling admin endpoint -> 403
	w = doReq(r, http.MethodGet, "/v1/admin/settings", "viewer", nil, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer GET /v1/admin/settings = %d, want 403", w.Code)
	}

	// 14. CORS preflight for http://127.0.0.1:5175 & PATCH method + Expose headers
	w = doReq(r, http.MethodOptions, "/v1/voice/topics/parking", "", nil, map[string]string{
		"Origin":                         "http://127.0.0.1:5175",
		"Access-Control-Request-Method":  "PATCH",
		"Access-Control-Request-Headers": "Authorization, Content-Type, X-Request-Id, Accept-Language, Idempotency-Key",
	})
	if w.Code != http.StatusNoContent {
		t.Fatalf("CORS preflight = %d, want 204", w.Code)
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "http://127.0.0.1:5175" {
		t.Fatalf("unexpected CORS origin: %q", w.Header().Get("Access-Control-Allow-Origin"))
	}
	if !strings.Contains(w.Header().Get("Access-Control-Allow-Methods"), "PATCH") {
		t.Fatalf("CORS must allow PATCH: %q", w.Header().Get("Access-Control-Allow-Methods"))
	}
	for _, exposed := range []string{"X-Masked-Columns", "Content-Disposition", "Retry-After"} {
		if !strings.Contains(w.Header().Get("Access-Control-Expose-Headers"), exposed) {
			t.Fatalf("CORS must expose %s: %q", exposed, w.Header().Get("Access-Control-Expose-Headers"))
		}
	}

	// 15. Voice Analytics endpoints (summary, topics, PATCH topic)
	w = doReq(r, http.MethodGet, "/v1/voice/summary?period=30d&line=all&topic=all", "viewer", nil, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"totalPosts":1240`) {
		t.Fatalf("GET /v1/voice/summary = %d (%s)", w.Code, w.Body.String())
	}

	w = doReq(r, http.MethodGet, "/v1/voice/topics?period=30d&line=all", "viewer", nil, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"id":"parking"`) {
		t.Fatalf("GET /v1/voice/topics = %d (%s)", w.Code, w.Body.String())
	}

	// Viewer cannot PATCH voice topic -> 403 RFC 9457
	w = doReq(r, http.MethodPatch, "/v1/voice/topics/parking", "viewer", models.VoiceTopicPatch{
		CategoryGroup: "การเชื่อมต่อและป้ายบอกทาง",
	}, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer PATCH /v1/voice/topics/parking = %d, want 403", w.Code)
	}

	// Analyst can PATCH voice topic -> 200
	w = doReq(r, http.MethodPatch, "/v1/voice/topics/parking", "analyst", models.VoiceTopicPatch{
		CategoryGroup: "การเชื่อมต่อและป้ายบอกทาง",
		Note:          "ตรวจทานเรียบร้อย",
	}, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "การเชื่อมต่อและป้ายบอกทาง") {
		t.Fatalf("analyst PATCH /v1/voice/topics/parking = %d (%s)", w.Code, w.Body.String())
	}

	// 16. Unknown route returns RFC 9457 404 with request_id
	w = doReq(r, http.MethodGet, "/v1/does-not-exist", "viewer", nil, nil)
	if w.Code != http.StatusNotFound || !strings.Contains(w.Header().Get("Content-Type"), "application/problem+json") || !strings.Contains(w.Body.String(), `"request_id"`) {
		t.Fatalf("unknown route should return 404 RFC 9457: code=%d ct=%q body=%s", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
}
