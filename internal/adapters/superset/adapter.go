package superset

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"mrta/api-service/internal/adapters"
	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
)

// Adapter connects to Apache Superset REST API to list dashboards and mint short-lived RLS guest tokens.
type Adapter struct {
	baseURL      string
	publicDomain string
	username     string
	password     string
	httpClient   *http.Client
	cb           *adapters.CircuitBreaker
}

func NewAdapter(baseURL, publicDomain, username, password string) *Adapter {
	return &Adapter{
		baseURL:      strings.TrimRight(baseURL, "/"),
		publicDomain: strings.TrimRight(publicDomain, "/"),
		username:     username,
		password:     password,
		httpClient:   &http.Client{Timeout: 5 * time.Second},
		cb:           adapters.NewCircuitBreaker(5, 30*time.Second, 30*time.Second),
	}
}

func (a *Adapter) Health(ctx context.Context) string {
	if a.baseURL == "" {
		return "degraded"
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, a.baseURL+"/health", nil)
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return "down"
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return "ok"
	}
	return "degraded"
}

func (a *Adapter) login(ctx context.Context) (string, error) {
	if !a.cb.Allow() {
		return "", adapters.ErrCircuitOpen
	}
	payload, _ := json.Marshal(map[string]any{
		"username": a.username,
		"password": a.password,
		"provider": "db",
		"refresh":  true,
	})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+"/api/v1/security/login", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.httpClient.Do(req)
	if err != nil {
		a.cb.RecordFailure()
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		a.cb.RecordFailure()
		return "", fmt.Errorf("superset login status %d", resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	a.cb.RecordSuccess()
	return out.AccessToken, nil
}

func (a *Adapter) List(ctx context.Context, q string) ([]models.Dashboard, error) {
	tok, err := a.login(ctx)
	if err != nil {
		return nil, err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, a.baseURL+"/api/v1/dashboard/", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := a.httpClient.Do(req)
	if err != nil {
		a.cb.RecordFailure()
		return nil, err
	}
	defer resp.Body.Close()
	var raw struct {
		Result []struct {
			ID             int    `json:"id"`
			DashboardTitle string `json:"dashboard_title"`
			Slug           string `json:"slug"`
			UUID           string `json:"uuid"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	qLower := strings.ToLower(q)
	var out []models.Dashboard
	for _, r := range raw.Result {
		id := r.Slug
		if id == "" {
			id = fmt.Sprintf("dash.%d", r.ID)
		}
		if qLower != "" && !strings.Contains(strings.ToLower(r.DashboardTitle+" "+id), qLower) {
			continue
		}
		out = append(out, models.Dashboard{
			ID:             id,
			Title:          r.DashboardTitle,
			Classification: constants.ClassInternal,
			UpdatedAt:      time.Now().UTC(),
			SupersetUUID:   r.UUID,
		})
	}
	return out, nil
}

func (a *Adapter) Get(ctx context.Context, id string) (*models.Dashboard, error) {
	list, err := a.List(ctx, "")
	if err != nil {
		return nil, err
	}
	for _, d := range list {
		if d.ID == id {
			cp := d
			return &cp, nil
		}
	}
	return nil, nil
}

func (a *Adapter) GuestToken(ctx context.Context, dash *models.Dashboard, principal models.Principal, rls []adapters.RLSClause, ttl time.Duration) (*models.GuestToken, error) {
	tok, err := a.login(ctx)
	if err != nil {
		return nil, err
	}
	body, _ := json.Marshal(map[string]any{
		"user": map[string]any{
			"username":   principal.Username,
			"first_name": principal.DisplayName,
			"last_name":  principal.Department,
		},
		"resources": []map[string]any{
			{"type": "dashboard", "id": dash.SupersetUUID},
		},
		"rls": rls,
	})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+"/api/v1/security/guest_token/", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.httpClient.Do(req)
	if err != nil {
		a.cb.RecordFailure()
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		a.cb.RecordFailure()
		return nil, fmt.Errorf("superset guest_token status %d", resp.StatusCode)
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	a.cb.RecordSuccess()
	return &models.GuestToken{
		Token:                 out.Token,
		ExpiresAt:             time.Now().UTC().Add(ttl),
		SupersetDashboardUUID: dash.SupersetUUID,
		SupersetDomain:        a.publicDomain,
	}, nil
}
